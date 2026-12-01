# Runs one E-014 finish-line body. The bodies are Go tests that live in the engine's ledger and
# are committed nowhere in the repository (nothing under tests/acceptance is added: Q-039). This
# script SELECTs the body in place (one read-only connection, SELECT only), checks its sha256 against
# the one this slice was designed against, copies the worktree to a scratch folder, writes the body
# at the path the ledger gives, runs `go test -count=1 -v -run '^<Name>$'` there and exits 0 only
# when `--- PASS: <Name>` is in the output. A run that matches no test, or fails, exits 1.
#
#   pwsh -NoProfile -File .taad/slices/SL-022/checks/run-e014-line.ps1 -Line 2
#
# Line 2 also prints how many of the served stylesheet's rules are 7ba860e's, and says whether the
# design's rename trigger (35% or more) applies. Needs CHROME_BIN for the browser lines (1-4, 6).
param(
    [Parameter(Mandatory = $true)][ValidateRange(1, 7)][int]$Line,
    [switch]$KeepScratch
)
$ErrorActionPreference = 'Stop'

$lines = @{
    1 = @{ sha = '0dd1c4a3816c991075c1e01f7791327f146dbb8ed3a49338314e9a7893752388'; test = 'TestE014Line1EveryPageKeepsTheShellAndTheOneStylesheet'; tags = '' }
    2 = @{ sha = '44f93d82991803b6490e47f67e729ebfd30ca322a58d1124068784bc19ef6529'; test = 'TestE014Line2TheLookIsNew'; tags = 'e014line2' }
    3 = @{ sha = '529d7fdfb460e728d1847aa22e4df24c3e344c14f7f6e399510967000249bc8d'; test = 'TestE014Line3EveryScreenIsDesignedAtBothWidths'; tags = '' }
    4 = @{ sha = '971adb6ea0d25c0182385e9e2028a38470ee4eb85920cfea72caa55a17f48e26'; test = 'TestE014Line4TextAndControlsMeetAAAtBothWidths'; tags = '' }
    5 = @{ sha = '74bd88e3f23096a36c9670761db6028df96df11476516b38fa964d59edbd1b8a'; test = 'TestE014Line5NothingAScreenDoesHasChanged'; tags = 'e014line5' }
    6 = @{ sha = 'bc6bb84515ef6e418640df9b268d28baf11c1edea429bbf3798dff86a203a319'; test = 'TestE014Line6TheReportStaysInItsSandbox'; tags = '' }
    7 = @{ sha = '203651882bafe595e7a4e2855029ada34ccc2813a3519d19fd7ccbf286b5439e'; test = 'TestE014Line7TheStylesheetKeepsTheDecidedRules'; tags = '' }
}
$want = $lines[$Line]
$root = (Resolve-Path (Join-Path $PSScriptRoot '../../../..')).Path
$ledger = Join-Path $env:APPDATA 'taad3/engine.db'
if (-not (Test-Path $ledger)) { Write-Error "the ledger is not at $ledger"; exit 1 }

$scratch = Join-Path $env:TEMP ("sl022-e014-$Line-" + [guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory -Force $scratch | Out-Null
$exit = 1
try {
    # 1. The body, read in place.
    $bodyFile = Join-Path $scratch 'body.go.txt'
    $meta = Join-Path $scratch 'meta.txt'
    $py = @'
import sqlite3, json, hashlib, sys
ledger, idx, bodyfile, meta = sys.argv[1], int(sys.argv[2]), sys.argv[3], sys.argv[4]
uri = "file:" + ledger.replace("\\", "/") + "?mode=ro"
c = sqlite3.connect(uri, uri=True)
try:
    row = c.execute("select finish from epics where key = 'E-014' and title like 'Redraw every hband screen%' order by id desc limit 1").fetchone()
finally:
    c.close()
fin = json.loads(row[0])[idx - 1]
body = fin["body"]
open(bodyfile, "w", encoding="utf-8", newline="").write(body)
open(meta, "w", encoding="utf-8").write(fin["path"] + "\n" + hashlib.sha256(body.encode("utf-8")).hexdigest() + "\n")
'@
    & python -I -c $py $ledger $Line $bodyFile $meta
    if ($LASTEXITCODE -ne 0) { throw "reading the ledger failed" }
    $m = Get-Content $meta
    $path = $m[0]; $sha = $m[1]
    if ($sha -ne $want.sha) { throw "the ledger's body of line $Line has sha256 $sha, this slice was designed against $($want.sha): stop and re-map" }
    Write-Host "line ${Line}: $path sha256 $sha"

    # 2. A scratch copy of the worktree, with the body put where the ledger says.
    $copy = Join-Path $scratch 'tree'
    & robocopy $root $copy /E /XD .git node_modules /NFL /NDL /NJH /NJS /NP | Out-Null
    if ($LASTEXITCODE -ge 8) { throw "robocopy failed with $LASTEXITCODE" }
    $dest = Join-Path $copy $path
    New-Item -ItemType Directory -Force (Split-Path $dest) | Out-Null
    [IO.File]::WriteAllBytes($dest, [IO.File]::ReadAllBytes($bodyFile))

    # 3. Run only that test, with a scratch TAAD3_HOME so no project code touches the engine's home.
    $env:TAAD3_HOME = Join-Path $scratch 'taadhome'
    New-Item -ItemType Directory -Force $env:TAAD3_HOME | Out-Null
    $pkg = './' + (Split-Path $path).Replace('\', '/')
    $goArgs = @('test', '-count=1', '-v', '-timeout', '30m')
    if ($want.tags) { $goArgs += @('-tags', $want.tags) }
    $goArgs += @('-run', ('^' + $want.test + '$'), $pkg)
    Push-Location $copy
    try { $out = & go @goArgs 2>&1 | Out-String } finally { Pop-Location }
    $tail = $out.Trim()
    if ($tail.Length -gt 6000) { $tail = '...' + $tail.Substring($tail.Length - 6000) }
    Write-Host $tail
    if ($out -match ('--- PASS: ' + [regex]::Escape($want.test) + ' ')) {
        $exit = 0
        if ($Line -eq 2 -and $out -match 'has (\d+) rules, (\d+) of them') {
            $total = [int]$Matches[1]; $kept = [int]$Matches[2]
            $pct = [math]::Round(100.0 * $kept / $total, 1)
            Write-Host "line 2: $kept of $total served rules are 7ba860e's ($pct%); the design's rename trigger is 35%"
            if ($pct -ge 35) { Write-Host 'RENAME TRIGGER: 35% or more of the rules are 7ba860e''s' }
        }
    } else {
        Write-Host "no '--- PASS: $($want.test)' in the output: the test did not run or did not pass"
    }
} finally {
    if (-not $KeepScratch) { Remove-Item -Recurse -Force $scratch -ErrorAction SilentlyContinue }
}
exit $exit
