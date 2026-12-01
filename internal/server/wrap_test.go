package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The class this file closes: an intrinsic two-column wrapper with no explicit wrap
// trigger. The design has no at-rule, so a row of boxes wraps only because their
// sizes do not fit, and a box that grows from a zero basis (flex: 999 1 0) fits down to
// its own minimum: beside a 320 px rail, a report frame is left beside the rail at
// 960 px, where the design says the stage stacks, and no overflow is ever reported.
// (Chrome gives an iframe a minimum of its 300 px default width, so at a phone width
// the row stacks by accident.) Such a box needs a minimum (min-inline-size as a
// percentage of its row) that says where the row gives up and stacks, or a length
// basis. lintWrapTriggers reads that off the
// stylesheet, testdata/wrap_trigger_corpus.json plants each way to write it, and
// TestWrappersStackWhereTheyShould measures the real pages at the widths where each
// has to stack and where it has to hold two columns.

var (
	numberRE = regexp.MustCompile(`^[0-9]*\.?[0-9]+$`)
	// lengthRE splits a length into its number and its unit: any unit, or %, or none.
	// A value it does not match (a keyword, var(), calc()) is not read as a length.
	lengthRE    = regexp.MustCompile(`^([+-]?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)(?:e[+-]?[0-9]+)?)([a-z]+|%)?$`)
	importantRE = regexp.MustCompile(`\s*!\s*important$`)
)

// resetKeywords are the CSS-wide keywords. The lint reads each as auto for a minimum
// (so it is no trigger), and as no zero for a basis.
var resetKeywords = setOf(strings.Fields("initial unset revert revert-layer inherit"))

// cssValue is a declaration's value as the lint reads it: lowercase, trimmed, with no
// !important.
func cssValue(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	return strings.TrimSpace(importantRE.ReplaceAllString(v, ""))
}

// zeroLength reports whether v is a length whose number is zero, whatever its spelling
// or unit: 0, 0.0, .0, +0px, 0vw, 0.0%.
func zeroLength(v string) bool {
	m := lengthRE.FindStringSubmatch(v)
	if m == nil {
		return false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	return err == nil && n == 0
}

// lintWrapTriggers returns one "flex-no-trigger: ..." line for each rule of css that
// makes a box grow from a zero basis (flex with a grow factor above zero and a basis
// that is zero in any unit, a basis left out, or flex-grow with a zero or missing basis)
// and sets no minimum that is not zero (min-inline-size or min-width as a percentage or
// a length). A minimum left at auto or min-content, or reset by a CSS-wide keyword
// (read as auto), is not a trigger; the last minimum a rule sets is the one that
// counts. A basis or minimum the lint cannot read as a number is not a zero basis, and
// an unreadable minimum (var(), calc()) is a trigger.
func lintWrapTriggers(css string) []string {
	var out []string
	for _, r := range parseCSS(css) {
		grows, zero := false, false
		trigger := false
		var basisSet bool
		var grow string
		for _, d := range r.decls {
			value := cssValue(d.value)
			v := strings.Fields(value)
			switch d.prop {
			case "flex":
				if len(v) == 0 {
					continue
				}
				if v[0] == "none" || v[0] == "auto" || resetKeywords[v[0]] {
					continue
				}
				g, basis := 1.0, "0%"
				i := 0
				if numberRE.MatchString(v[0]) {
					g, _ = strconv.ParseFloat(v[0], 64)
					i = 1
					if len(v) > 1 && numberRE.MatchString(v[1]) {
						i = 2
					}
					if len(v) > i {
						basis = v[i]
					}
				} else {
					basis = v[0] // flex: <basis> is 1 1 <basis>
				}
				if g > 0 {
					grows, grow = true, d.value
					zero = zeroLength(basis)
					basisSet = true
				}
			case "flex-grow":
				if g, err := strconv.ParseFloat(value, 64); err == nil && g > 0 {
					grows, grow = true, "flex-grow: "+d.value
					if !basisSet {
						zero = true
					}
				}
			case "flex-basis":
				basisSet = true
				zero = zeroLength(value)
			case "min-inline-size", "min-width":
				trigger = value != "" && value != "auto" && value != "min-content" &&
					!resetKeywords[value] && !zeroLength(value)
			}
		}
		if grows && zero && !trigger {
			out = append(out, fmt.Sprintf("flex-no-trigger: %s { flex %s } grows from a zero basis with no min-inline-size, so the row never wraps: the box is squeezed beside its neighbour instead of stacking", r.sel, grow))
		}
	}
	return out
}

type wrapRow struct {
	ID    string `json:"id"`
	Class string `json:"class"`
	CSS   string `json:"css"`
	Fires bool   `json:"fires"`
}

func TestWrapTriggerCorpus(t *testing.T) {
	data, err := os.ReadFile("testdata/wrap_trigger_corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []wrapRow
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rows); err != nil {
		t.Fatalf("testdata/wrap_trigger_corpus.json: %v", err)
	}
	ids := map[string]bool{}
	classes := map[string][2]int{}
	for _, r := range rows {
		if r.ID == "" || r.Class == "" || strings.TrimSpace(r.CSS) == "" {
			t.Fatalf("a corpus row has no id, class or css: %+v", r)
		}
		if ids[r.ID] {
			t.Fatalf("corpus id %q is used twice", r.ID)
		}
		ids[r.ID] = true
		c := classes[r.Class]
		if r.Fires {
			c[0]++
		} else {
			c[1]++
		}
		classes[r.Class] = c
		got := lintWrapTriggers(r.CSS)
		if r.Fires != (len(got) > 0) {
			t.Errorf("row %s (%s): %q\n  lint says %v, want fires=%v", r.ID, r.Class, r.CSS, got, r.Fires)
		}
	}
	for _, class := range []string{"zero-basis grow", "trigger", "length basis", "no grow"} {
		if c := classes[class]; c[0]+c[1] < 3 {
			t.Errorf("corpus class %s has %d rows, want at least 3", class, c[0]+c[1])
		}
	}
	if c := classes["zero-basis grow"]; c[0] < 5 {
		t.Errorf("corpus class zero-basis grow has %d fire rows, want at least 5", c[0])
	}
	if c := classes["trigger"]; c[1] < 3 {
		t.Errorf("corpus class trigger has %d quiet rows, want at least 3", c[1])
	}
}

// The spellings of a zero and of a length, the units that can follow a number, and the
// CSS-wide keywords: what ordinary input produces for a basis and for a minimum. The
// corpus plants a few by hand; this sweeps them across all four carriers: the flex
// shorthand's basis, flex-basis, min-inline-size and min-width.
var (
	sweepUnits = []string{"%", "px", "em", "rem", "ex", "ch", "lh", "rlh", "cap", "ic", "vw", "vh", "vi", "vb",
		"vmin", "vmax", "svw", "lvw", "dvw", "svh", "lvh", "dvh", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax",
		"cm", "mm", "q", "in", "pt", "pc"}
	sweepZeros    = []string{"0", "0.0", ".0", "00", "0.00", "+0", "-0", "0e0", "0.0e5"}
	sweepNonZeros = []string{"1", "0.5", ".5", "0.001", "62", "1e1", "100"}
	sweepResets   = []string{"initial", "unset", "revert", "revert-layer", "inherit"}
)

func TestWrapTriggerLintSweepsZeroSpellings(t *testing.T) {
	check := func(css string, fires bool) {
		t.Helper()
		if got := len(lintWrapTriggers(css)) > 0; got != fires {
			t.Errorf("%s: lint fires=%v, want %v", css, got, fires)
		}
	}
	carriers := []struct {
		name string
		css  string // %s is the value under test
	}{
		{"flex basis", ".sheet { flex: 999 1 %s; }"},
		{"flex-basis", ".sheet { flex-grow: 1; flex-basis: %s; }"},
		{"min-inline-size", ".sheet { flex: 999 1 0; min-inline-size: %s; }"},
		{"min-width", ".sheet { flex: 999 1 0; min-width: %s; }"},
	}
	for _, c := range carriers {
		// A zero basis fires; a zero minimum is no trigger, so it fires; nothing else does.
		zeroFires := true
		for _, z := range sweepZeros {
			check(fmt.Sprintf(c.css, z), zeroFires)
			for _, u := range sweepUnits {
				check(fmt.Sprintf(c.css, z+u), zeroFires)
				check(fmt.Sprintf(c.css, strings.ToUpper(z+u)), zeroFires)
			}
		}
		for _, n := range sweepNonZeros {
			for _, u := range sweepUnits {
				check(fmt.Sprintf(c.css, n+u), false)
			}
		}
	}
	// A reset keyword is what auto is: not a trigger as a minimum, not a zero as a basis.
	for _, k := range append([]string{"auto"}, sweepResets...) {
		check(fmt.Sprintf(".sheet { flex: 999 1 0; min-inline-size: %s; }", k), true)
		check(fmt.Sprintf(".sheet { flex: 999 1 0; min-width: %s; }", strings.ToUpper(k)), true)
		check(fmt.Sprintf(".sheet { flex-grow: 1; flex-basis: %s; }", k), false)
	}
	// A shorthand reset grows nothing.
	for _, k := range sweepResets {
		check(fmt.Sprintf(".sheet { flex: %s; }", k), false)
	}
}

// The census: every declaration in site.css that carries a basis, a grow factor or a
// minimum, by property. The lint reads each value as a number, a length, a keyword or a
// var()/calc() function (a minimum written that way counts as a trigger); one it cannot
// read is a shape the lint would pass in silence.
func TestSiteCSSWrapCarriersAreReadable(t *testing.T) {
	raw, err := staticFS.ReadFile("static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	carried := map[string]int{}
	term := func(s string) bool {
		s = cssValue(s)
		return numberRE.MatchString(s) || lengthRE.MatchString(s) || resetKeywords[s] ||
			s == "auto" || s == "none" || s == "content" || s == "min-content" || s == "max-content" ||
			strings.HasPrefix(s, "var(") || strings.HasPrefix(s, "calc(")
	}
	for _, r := range parseCSS(string(raw)) {
		for _, d := range r.decls {
			switch d.prop {
			case "flex", "flex-basis", "flex-grow", "min-inline-size", "min-width":
				carried[d.prop]++
				for _, f := range strings.Fields(cssValue(d.value)) {
					if !term(f) {
						t.Errorf("%s { %s: %s }: %q is not a number, a length, a keyword or a var()/calc() the lint reads", r.sel, d.prop, d.value, f)
					}
				}
			}
		}
	}
	for _, p := range []string{"flex", "flex-basis", "min-inline-size", "min-width"} {
		if carried[p] == 0 {
			t.Errorf("site.css carries no %s: the census reads nothing, so it would pass an empty file", p)
		}
	}
}

func TestSiteCSSHasAWrapTriggerOnEveryGrowingBox(t *testing.T) {
	raw, err := staticFS.ReadFile("static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(raw)
	if findings := lintWrapTriggers(css); len(findings) > 0 {
		t.Errorf("site.css has a box that grows from a zero basis with no way to wrap:\n%s", strings.Join(findings, "\n"))
	}
	// The census: the rows of boxes the design wraps, each with the box that grows.
	// A lint that read none of them would pass an empty file.
	grew := 0
	for _, r := range parseCSS(css) {
		for _, d := range r.decls {
			if d.prop == "flex" && strings.HasPrefix(strings.TrimSpace(d.value), "999 ") {
				grew++
				if !strings.Contains(strings.Join(declStrings(r), ";"), "min-inline-size: ") {
					t.Errorf("%s { flex: %s } has no min-inline-size", r.sel, d.value)
				}
			}
		}
	}
	if grew < 2 {
		t.Errorf("site.css has %d growing boxes of a wrapped row, want .sheet and .ledger", grew)
	}
	// Taking the trigger out of the report sheet puts the finding back.
	without := strings.Replace(css, "min-inline-size: 62%;", "", 1)
	if without == css {
		t.Fatal("site.css has no `min-inline-size: 62%;` to take out of .sheet")
	}
	if len(lintWrapTriggers(without)) == 0 {
		t.Error("the stylesheet without .sheet's min-inline-size is not flagged: the lint cannot fail")
	}
}

func declStrings(r cssRule) []string {
	var out []string
	for _, d := range r.decls {
		out = append(out, d.prop+": "+d.value)
	}
	return out
}

type box struct{ L, T, R, B float64 }

func (b *lookBrowser) boxes(sel string) []box {
	b.t.Helper()
	var out []box
	b.tab.Eval(`[...document.querySelectorAll(`+strconv.Quote(sel)+`)].map((e) => { const r = e.getBoundingClientRect(); return { l: r.left, t: r.top, r: r.right, b: r.bottom }; })`, &out)
	return out
}

// content is the width of main's content box: what a stacked box fills.
func (b *lookBrowser) content() float64 {
	b.t.Helper()
	var w float64
	b.tab.Eval(`(() => { const m = document.querySelector('main'); const s = getComputedStyle(m); return m.clientWidth - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight); })()`, &w)
	return w
}

type wrapView struct {
	name   string
	w, h   int
	mobile bool
}

// stackProblems measures one row of boxes on the page in front of it: stacked means
// every box fills main's content and each sits below the one before; side by side
// means the boxes share a row, one after the other, none below another.
func (b *lookBrowser) stackProblems(label, sel string, want int, stacked bool) []string {
	b.t.Helper()
	items := b.boxes(sel)
	if len(items) != want {
		return []string{fmt.Sprintf("%s: %d boxes match %s, want %d", label, len(items), sel, want)}
	}
	content := b.content()
	var out []string
	for i, it := range items {
		if stacked {
			if it.R-it.L < content-2 {
				out = append(out, fmt.Sprintf("%s: box %d of %s is %.0f px wide in a %.0f px column: the row did not stack, it squeezed the box", label, i, sel, it.R-it.L, content))
			}
			if i > 0 && it.T < items[i-1].B-1 {
				out = append(out, fmt.Sprintf("%s: box %d of %s starts at %.0f, above where box %d ends (%.0f): not stacked", label, i, sel, it.T, i-1, items[i-1].B))
			}
		} else if i > 0 && (it.L < items[i-1].R-1 || it.T > items[i-1].B-1) {
			out = append(out, fmt.Sprintf("%s: box %d of %s sits at (%.0f, %.0f), not beside box %d (right edge %.0f): the row stacked where it should hold columns", label, i, sel, it.L, it.T, i-1, items[i-1].R))
		}
	}
	return out
}

// wrapProblems visits each page at each width and judges its rows of boxes against
// the width where the design says each stacks (below about 930 px of content for the
// reader's stage, 880 for the reports ledger and its upload panel, 800 for the pair
// and the overview) and where it holds two columns (1280).
func wrapProblems(t *testing.T, b *lookBrowser, w *lookWorld) []string {
	t.Helper()
	b.setScheme(false)
	var out []string
	phone := []wrapView{{"phone 360", 360, 800, true}, {"phone 375", 375, 812, true}}
	narrow := wrapView{"desktop 960", 960, 900, false}
	small := wrapView{"desktop 800", 800, 900, false}
	wide := wrapView{"desktop 1280", 1280, 900, false}
	look := func(v wrapView, st lookState) {
		b.tab.Viewport(v.w, v.h, v.mobile)
		b.visit(st)
	}
	report := lookState{name: "reader report", w: w, sid: w.reader, path: "/reports/x", scripts: 1}
	admin := lookState{name: "owner admin", w: w, sid: w.owner, path: "/admin", adminNav: true}
	adminReport := lookState{name: "owner admin report", w: w, sid: w.owner, path: "/admin/reports/x", adminNav: true}

	for _, v := range append(append([]wrapView{}, phone...), narrow) {
		look(v, report)
		out = append(out, b.stackProblems("reader report | "+v.name, ".stage > .sheet, .stage > .rail", 2, true)...)
		// The frame itself is the whole width of the column once the stage has stacked.
		if fr := b.boxes("iframe.report-frame"); len(fr) != 1 || fr[0].R-fr[0].L < b.content()-2 {
			out = append(out, fmt.Sprintf("reader report | %s: the report frame is %v, want the %.0f px of main's content", v.name, fr, b.content()))
		}
	}
	look(wide, report)
	out = append(out, b.stackProblems("reader report | "+wide.name, ".stage > .sheet, .stage > .rail", 2, false)...)

	for _, v := range append(append([]wrapView{}, phone...), small) {
		look(v, admin)
		out = append(out, b.stackProblems("owner admin | "+v.name, ".split > .ledger, .split > .upload", 2, true)...)
	}
	look(wide, admin)
	out = append(out, b.stackProblems("owner admin | "+wide.name, ".split > .ledger, .split > .upload", 2, false)...)

	for _, v := range phone {
		look(v, adminReport)
		out = append(out, b.stackProblems("owner admin report | "+v.name, ".overview > *", 3, true)...)
		out = append(out, b.stackProblems("owner admin report | "+v.name, ".pair > *", 2, true)...)
	}
	look(small, adminReport)
	out = append(out, b.stackProblems("owner admin report | "+small.name, ".pair > *", 2, true)...)
	look(wide, adminReport)
	out = append(out, b.stackProblems("owner admin report | "+wide.name, ".overview > *", 3, false)...)
	out = append(out, b.stackProblems("owner admin report | "+wide.name, ".pair > *", 2, false)...)
	return out
}

func TestWrappersStackWhereTheyShould(t *testing.T) {
	w := seedLook(t)
	problems := wrapProblems(t, newLookBrowser(t), w)
	if len(problems) > 0 {
		t.Errorf("%d problems:\n%s", len(problems), strings.Join(problems, "\n"))
	}
}

// The measurement has to be able to fail: the stylesheet with the report sheet's
// minimum taken out keeps the frame beside the rail at 960 px, where the design says it
// stacks, and the measurement says so. (Chrome gives an iframe a minimum of its 300 px
// default width, so at a phone width the stage stacks by accident; the stack point is
// what the trigger decides, and 960 is just under it.)
func TestWrapMeasurementSeesASqueezedFrame(t *testing.T) {
	css, err := staticFS.ReadFile("static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	without := bytes.Replace(css, []byte("min-inline-size: 62%;"), nil, 1)
	if bytes.Equal(without, css) {
		t.Fatal("site.css has no `min-inline-size: 62%;` to take out")
	}
	w := seedLook(t)
	serveStylesheet(w.h, without)
	problems := wrapProblems(t, newLookBrowser(t), w)
	squeezed := false
	for _, p := range problems {
		squeezed = squeezed || strings.Contains(p, "reader report | desktop 960") && strings.Contains(p, "did not stack")
	}
	t.Logf("%d problems without the sheet's minimum, among them %v", len(problems), problems[:min(len(problems), 3)])
	if !squeezed {
		t.Errorf("without min-inline-size on .sheet the stage is not reported beside the rail at 960 px (%d other problems): the measurement cannot fail", len(problems))
	}
}
