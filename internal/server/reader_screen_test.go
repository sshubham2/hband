package server

// The reading screen (SL-024): a found report page is one window tall, the report
// frame takes every pixel the header, the title line and the reaction band leave, and
// the comments and the private feedback are pop-ups that a click, or a page address
// that names something inside one, opens over the page. These tests drive a real
// Chrome (CHROME_BIN, through headless.Open) against the in-process site, with the
// same input the finish lines of E-016 use (DevTools mouse and key events, and the
// same elementFromPoint readings), and repeat their literal steps: finish lines 1, 2,
// 3 and 7 are read from the ledger and mirrored here because the finish tests are only
// planted at the epic check, so a slice that only ran its own tests could not see a
// finish-line failure before then. The sibling file reader_screen_popup_test.go holds
// the pop-up tests that read the shipped markup and stylesheet.

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/sshubham2/hband/internal/store"
)

type rsSize struct {
	name   string
	w, h   int
	mobile bool
}

// rsShow puts the browser at a size, a colour scheme and a viewer.
func (b *lookBrowser) rsShow(w *lookWorld, sc rsSize, dark bool, sid string) {
	b.t.Helper()
	b.tab.Viewport(sc.w, sc.h, sc.mobile)
	b.setScheme(dark)
	b.setViewer(w.h, sid)
}

// rsLoad opens a path as a new document, through about:blank, so a fragment is a
// navigation that fires a load and not a jump.
func (b *lookBrowser) rsLoad(w *lookWorld, path string) {
	b.t.Helper()
	b.tab.Navigate("about:blank")
	b.tab.Navigate(w.h.srv.URL + path)
}

// rsEval runs an async reading with its arguments (the word ARGS in js).
func (b *lookBrowser) rsEval(js string, args map[string]any, out any) {
	b.t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		b.t.Fatal(err)
	}
	b.tab.Eval(strings.Replace(js, "ARGS", string(raw), 1), out)
}

// rsClick is one press and release of the left mouse button at x, y (the recipe of the
// finish tests: a move, a press, a release).
func (b *lookBrowser) rsClick(x, y float64) {
	b.t.Helper()
	b.tab.Call("Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": x, "y": y})
	b.tab.Call("Input.dispatchMouseEvent", map[string]any{"type": "mousePressed", "x": x, "y": y, "button": "left", "buttons": 1, "clickCount": 1})
	b.tab.Call("Input.dispatchMouseEvent", map[string]any{"type": "mouseReleased", "x": x, "y": y, "button": "left", "buttons": 0, "clickCount": 1})
}

// rsEscape is one press and release of the Escape key. down is the type of the press:
// keyDown is finish line 3's recipe, rawKeyDown the one spike 214 measured.
func (b *lookBrowser) rsEscape(down string) {
	b.t.Helper()
	for _, typ := range []string{down, "keyUp"} {
		b.tab.Call("Input.dispatchKeyEvent", map[string]any{"type": typ, "key": "Escape", "code": "Escape", "windowsVirtualKeyCode": 27, "nativeVirtualKeyCode": 27})
	}
}

// rsLib is the start of every reading below; A is its arguments.
const rsLib = `
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const drawn = (e) => !!e && e.getClientRects().length > 0 && e.checkVisibility({ visibilityProperty: true, opacityProperty: true });
  const name = (e) => {
    if (!e) return "nothing";
    let s = e.tagName.toLowerCase();
    if (e.id) s += "#" + e.id;
    if (typeof e.className === "string" && e.className.trim()) s += "." + e.className.trim().split(/\s+/).join(".");
    const t = (e.textContent || "").trim().replace(/\s+/g, " ").slice(0, 32);
    return s + (t ? " \"" + t + "\"" : "");
  };
  const hits = (e) => {
    if (!drawn(e)) return null;
    for (const r of e.getClientRects()) {
      const l = Math.max(r.left, 0), t = Math.max(r.top, 0), rr = Math.min(r.right, A.w), b = Math.min(r.bottom, A.h);
      if (rr - l < 2 || b - t < 2) continue;
      const x = (l + rr) / 2, y = (t + b) / 2, h = document.elementFromPoint(x, y);
      if (h && (h === e || e.contains(h))) return [x, y];
    }
    return null;
  };
  const box = (e) => { const r = e.getBoundingClientRect(); return [r.left, r.top, r.width, r.height]; };
  const frame = () => document.querySelector("iframe.report-frame");
  const openPop = () => { const p = document.querySelector("[popover]:popover-open"); return p ? p.id : ""; };
`

// rsCover is finish line 1's reading (a 64x64 grid of elementFromPoint over the viewport), with
// the page's own height, the frame's width against main's content, the header's height and the
// rows the band's controls make.
const rsCover = `(async (A) => {` + rsLib + `
  await sleep(300);
  const frames = document.querySelectorAll("iframe.report-frame");
  if (frames.length !== 1) return { frames: frames.length };
  const f = frames[0], n = 64;
  let on = 0;
  for (let i = 0; i < n; i++) for (let j = 0; j < n; j++) {
    if (document.elementFromPoint((i + 0.5) * A.w / n, (j + 0.5) * A.h / n) === f) on++;
  }
  const m = document.querySelector("main"), ms = getComputedStyle(m), de = document.documentElement;
  // The band's rows are read from every item of it (the likes, the vote buttons or the sign-in link, the Your-vote line, Take back, the two openers), by the middle of each: items on one row share it.
  const items = [...document.querySelectorAll(".votes > :not(form), .votes > form > *")].filter(drawn);
  const rows = new Set(items.map((e) => { const r = e.getBoundingClientRect(); return Math.round((r.top + r.bottom) / 2); }));
  const rail = document.querySelector(".rail").getBoundingClientRect(), fr = f.getBoundingClientRect();
  const shows = (sel) => { const e = document.querySelector(sel); if (!e) return "missing"; const r = e.getBoundingClientRect(); return r.left >= -1 && r.top >= -1 && r.right <= A.w + 1 && r.bottom <= A.h + 1 ? "" : "outside at " + box(e).map(Math.round).join(","); };
  return { frames: 1, share: on / (n * n), box: box(f), content: m.clientWidth - parseFloat(ms.paddingLeft) - parseFloat(ms.paddingRight),
    header: document.querySelector(".site-header").getBoundingClientRect().height, rows: rows.size, bandH: rail.height, below: innerHeight - rail.bottom, gapBelowFrame: rail.top - fr.bottom, scrollH: de.scrollHeight, innerH: innerHeight, scrollY: scrollY,
    up: shows('button[name=vote][value=up]'), down: shows('button[name=vote][value=down]'), takeBack: !!document.querySelector('button[name=vote][value=none]'),
    hint: shows("a.vote-hint"), openers: shows(".comment-count") + shows(".feedback-opener") };
})(ARGS)`

type rsCoverReading struct {
	Frames        int       `json:"frames"`
	Share         float64   `json:"share"`
	Box           []float64 `json:"box"`
	Content       float64   `json:"content"`
	Header        float64   `json:"header"`
	Rows          int       `json:"rows"`
	BandH         float64   `json:"bandH"`
	Below         float64   `json:"below"`
	GapBelowFrame float64   `json:"gapBelowFrame"`
	ScrollH       float64   `json:"scrollH"`
	InnerH        float64   `json:"innerH"`
	ScrollY       float64   `json:"scrollY"`
	Up, Down      string
	TakeBack      bool   `json:"takeBack"`
	Hint          string `json:"hint"`
	Openers       string `json:"openers"`
}

// rsProblems judges one reading of the reading screen: the share of the frame, a page that is
// no taller than the window, a frame as wide as main's content, a one-row header and a band of
// at most maxRows rows.
func rsProblems(where string, g rsCoverReading, w, h int, minShare float64, maxRows int) []string {
	var out []string
	add := func(format string, a ...any) { out = append(out, where+": "+fmt.Sprintf(format, a...)) }
	if g.Frames != 1 {
		return []string{fmt.Sprintf("%s: the page has %d iframe.report-frame, want exactly 1", where, g.Frames)}
	}
	if g.Share < minShare {
		add("iframe.report-frame covers %.1f%% of the viewport as the page loads, want at least %.0f%% (frame box %v)", 100*g.Share, 100*minShare, g.Box)
	}
	if g.ScrollH > g.InnerH+1 {
		add("the page is %.0f px tall in a %.0f px window: wheel input over the frame could move the votes out of view", g.ScrollH, g.InnerH)
	}
	if g.ScrollY != 0 {
		add("the page loaded scrolled to %.0f px", g.ScrollY)
	}
	if math.Abs(g.Box[2]-g.Content) > 1 {
		add("the frame is %.0f px wide in a main whose content is %.0f px: the column did not give it its width", g.Box[2], g.Content)
	}
	if w >= 1280 && math.Abs(g.Box[0]-48) > 1 {
		add("the frame's left edge is at %.0f px, want 48 (frame_test pins it)", g.Box[0])
	}
	if g.Header > 57 {
		add("the site header is %.0f px tall, want one row of 56", g.Header)
	}
	if g.Rows > maxRows {
		add("the band's items sit on %d rows, want at most %d", g.Rows, maxRows)
	}
	// A band is rows of 36 px with 8 px between them: a padding, a border or a basis adds height that is not a row.
	if max := float64(g.Rows)*36 + float64(g.Rows-1)*8 + 2; g.BandH > max {
		add("the band is %.0f px tall for %d rows of 36 px, at most %.0f: a padding, a border or a length basis is spending the frame's height", g.BandH, g.Rows, max)
	}
	// The frame takes every pixel between the title and the band, and the band is the last thing on the screen.
	if g.GapBelowFrame > 10 {
		add("%.0f px lie between the frame and the band, want the 8 px gap: the frame does not take the leftover height", g.GapBelowFrame)
	}
	if g.Below > 14 {
		add("%.0f px lie below the band, want at most main's 12 px of padding", g.Below)
	}
	return out
}

// TestReaderScreenFillsTheViewport mirrors finish line 1 and holds the contract's budgets: the
// frame covers at least 60% of 1280x900, 1536x640, 375x844 (mobile) and 390x844 (the engine's
// non-mobile phone picture), light and dark, signed out and signed in as a reader who has not
// voted, on /reports/<slug> and on /; and at least 50% for a reader who has voted, with a
// 39-character login, at 375x812 and 375x844 (three band rows). The page is never taller than
// the window, the frame is as wide as main's content, and the header is one row.
func TestReaderScreenFillsTheViewport(t *testing.T) {
	w := seedLook(t)
	b := newLookBrowser(t)
	const avatar = "/static/no-such-avatar.png"
	// A reader who has not voted: the shape of E-016 line 1's signed-in viewer.
	unvoted := w.h.mintUser(store.User{GitHubID: 71, Login: strings.Repeat("u", 39), AvatarURL: avatar})
	var problems []string
	measured := 0
	sizes := []rsSize{{"1280x900", 1280, 900, false}, {"1536x640", 1536, 640, false}, {"375x844", 375, 844, true}, {"390x844 non-mobile", 390, 844, false}}
	for _, who := range []struct{ name, sid string }{{"signed out", ""}, {"signed in, not voted", unvoted}} {
		for _, sc := range sizes {
			for _, dark := range []bool{false, true} {
				b.rsShow(w, sc, dark, who.sid)
				for _, path := range []string{"/reports/x", "/"} {
					b.rsLoad(w, path)
					var g rsCoverReading
					b.rsEval(rsCover, map[string]any{"w": sc.w, "h": sc.h}, &g)
					measured++
					where := fmt.Sprintf("%s, dark %v, %s, %s", sc.name, dark, who.name, path)
					t.Logf("%s: the frame covers %.1f%% (box %v), %d band rows, header %.0f px", where, 100*g.Share, g.Box, g.Rows, g.Header)
					problems = append(problems, rsProblems(where, g, sc.w, sc.h, 0.60, 2)...)
				}
			}
		}
	}
	// The voted reader: the tallest band (the Your-vote line and Take back my vote), with the longest login.
	for _, sc := range []rsSize{{"375x812", 375, 812, true}, {"375x844", 375, 844, true}, {"1280x900", 1280, 900, false}} {
		for _, dark := range []bool{false, true} {
			b.rsShow(w, sc, dark, w.reader)
			b.rsLoad(w, "/reports/x")
			var g rsCoverReading
			b.rsEval(rsCover, map[string]any{"w": sc.w, "h": sc.h}, &g)
			measured++
			where := fmt.Sprintf("%s, dark %v, voted reader with a 39-character login", sc.name, dark)
			t.Logf("%s: the frame covers %.1f%% (box %v), %d band rows, header %.0f px", where, 100*g.Share, g.Box, g.Rows, g.Header)
			problems = append(problems, rsProblems(where, g, sc.w, sc.h, 0.50, 3)...)
			if g.Up != "" || g.Down != "" || !g.TakeBack {
				problems = append(problems, fmt.Sprintf("%s: the vote controls are not all in view: up %q, down %q, take back present %v", where, g.Up, g.Down, g.TakeBack))
			}
		}
	}
	if len(problems) > 0 {
		t.Errorf("%d problem(s) in %d loads:\n%s", len(problems), measured, strings.Join(problems, "\n"))
	}
}

// rsReach is finish line 2's reading: optionally the frame scrolled into view (block start),
// 300 ms, then each vote control (the vote form's name=vote up and down buttons, or a link to
// /auth/github/login whose next is /reports/<slug>) wholly inside the viewport (+-1) and hit at
// a fifth of the way in from each side and at its middle.
const rsReach = `(async (A) => {` + rsLib + `
  const f = frame();
  if (!f) return { problems: ["the page has no iframe.report-frame"] };
  if (A.scrolled) f.scrollIntoView({ block: "start", inline: "nearest", behavior: "instant" });
  await sleep(300);
  const at = (href) => { try { return new URL(href, location.href); } catch (x) { return null; } };
  const votes = [...document.forms].filter((x) => { const u = at(x.getAttribute("action") || ""); return u && u.pathname === "/reports/" + A.slug + "/vote"; });
  const list = (k) => k === "sign-in prompt"
    ? [...document.querySelectorAll("a[href]")].filter((a) => { const u = at(a.getAttribute("href")); return u && u.pathname === "/auth/github/login" && u.searchParams.get("next") === "/reports/" + A.slug; })
    : votes.flatMap((x) => [...x.elements].filter((e) => e.name === "vote" && e.value === (k === "Thumbs up button" ? "up" : "down")));
  const reachable = (e) => {
    if (!drawn(e)) return "is not drawn";
    const r = e.getBoundingClientRect();
    if (r.left < -1 || r.top < -1 || r.right > A.w + 1 || r.bottom > A.h + 1) return "lies outside the viewport, at " + [r.left, r.top, r.right, r.bottom].map(Math.round).join(", ");
    const y = (r.top + r.bottom) / 2;
    for (const x of [r.left + r.width / 5, (r.left + r.right) / 2, r.right - r.width / 5]) {
      const h = document.elementFromPoint(x, y);
      if (!h || (h !== e && !e.contains(h) && !h.contains(e))) return "is covered by " + name(h);
    }
    return "";
  };
  const want = A.signed ? ["Thumbs up button", "Thumbs down button"] : ["sign-in prompt"];
  const out = { frameTop: Math.round(f.getBoundingClientRect().top), scroll: scrollY, problems: [] };
  for (const k of want) {
    const all = list(k);
    if (!all.length) { out.problems.push("the page has no " + k); continue; }
    const why = all.map(reachable);
    if (!why.includes("")) out.problems.push("no " + k + " is in view and uncovered: " + all.map((e, i) => name(e) + " " + why[i]).join("; "));
  }
  return out;
})(ARGS)`

// rsWheel reads the page and the votes after one wheel tick over the frame: the page's scroll,
// the vote control wholly in the viewport, and the frame's visible height.
const rsWheelRead = `(async (A) => {` + rsLib + `
  await sleep(120);
  const f = frame(), r = f.getBoundingClientRect();
  const ctl = document.querySelector(A.signed ? "button[name=vote][value=up]" : "a.vote-hint");
  const c = ctl.getBoundingClientRect();
  return { scroll: scrollY, scrollH: document.documentElement.scrollHeight, innerH: innerHeight, frameShown: Math.max(0, Math.min(r.bottom, A.h) - Math.max(r.top, 0)),
    voteIn: c.top >= -1 && c.bottom <= A.h + 1, voteHit: !!hits(ctl) };
})(ARGS)`

// TestReaderScreenVotesStayInReach mirrors finish line 2 and the two readings that made the
// bug: (C) a report taller than the frame is read by wheel over the frame, and the votes never
// leave the window, because the page has no scroll range for the wheel to move; (D) a vote
// (Thumbs down) lands on /reports/<slug>#votes with the frame still in view. A report whose title
// is 60 characters wraps the title line and is read as loaded and scrolled to the frame's top.
func TestReaderScreenVotesStayInReach(t *testing.T) {
	w := seedLook(t)
	b := newLookBrowser(t)
	var long strings.Builder
	long.WriteString("<!doctype html><title>long</title><h1>A long report</h1>")
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&long, "<p>Paragraph %d:", i)
		for j := 0; j < 40; j++ {
			fmt.Fprintf(&long, " w%d-%d", i, j)
		}
		long.WriteString("</p>")
	}
	w.h.mustUpload(w.owner, "long", "A long report", "published", []byte(long.String()))
	title60 := strings.Repeat("Sixty ", 10)[:59] + "X" // 60 characters, with spaces to wrap at
	w.h.mustUpload(w.owner, "title60", title60, "published", reportHTML(300, "title60"))
	const avatar = "/static/no-such-avatar.png"
	// A reader who has not voted on the long report, so the Thumbs down below is the first vote.
	fresh := w.h.mintUser(store.User{GitHubID: 72, Login: "fresh-reader", AvatarURL: avatar})

	var problems []string
	for _, who := range []struct {
		name, sid string
		signed    bool
	}{{"signed out", "", false}, {"signed in", w.reader, true}} {
		for _, sc := range []rsSize{{"375x844", 375, 844, true}, {"1280x900", 1280, 900, false}} {
			for _, scrolled := range []bool{false, true} {
				b.rsShow(w, sc, false, who.sid)
				b.rsLoad(w, "/reports/title60")
				var got struct {
					FrameTop float64  `json:"frameTop"`
					Scroll   float64  `json:"scroll"`
					Problems []string `json:"problems"`
				}
				b.rsEval(rsReach, map[string]any{"w": sc.w, "h": sc.h, "slug": "title60", "signed": who.signed, "scrolled": scrolled}, &got)
				where := fmt.Sprintf("a 60-character title, %s, %s, scrolled %v", sc.name, who.name, scrolled)
				t.Logf("%s: frame top at %v px, page scrolled %v px, %d problem(s)", where, got.FrameTop, got.Scroll, len(got.Problems))
				for _, p := range got.Problems {
					problems = append(problems, where+": "+p)
				}
			}
		}
	}

	// (C) the long report, read by wheel over the frame, at 375x844 (and 1280x900), signed in and out.
	for _, who := range []struct {
		name, sid string
		signed    bool
	}{{"signed out", "", false}, {"signed in", fresh, true}} {
		for _, sc := range []rsSize{{"375x844", 375, 844, true}, {"1280x900", 1280, 900, false}} {
			b.rsShow(w, sc, false, who.sid)
			b.rsLoad(w, "/reports/long")
			var f2 struct{ X, Y float64 }
			b.tab.Eval(`(() => { const r = document.querySelector("iframe.report-frame").getBoundingClientRect(); return {x: r.left + r.width / 2, y: r.top + Math.min(r.height / 2, 300)}; })()`, &f2)
			for tick := 0; tick < 12; tick++ {
				b.tab.Call("Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": f2.X, "y": f2.Y})
				b.tab.Call("Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": f2.X, "y": f2.Y, "deltaX": 0, "deltaY": 120})
				var r struct {
					Scroll, ScrollH, InnerH, FrameShown float64
					VoteIn, VoteHit                     bool
				}
				b.rsEval(rsWheelRead, map[string]any{"w": sc.w, "h": sc.h, "signed": who.signed}, &r)
				if r.Scroll != 0 || r.ScrollH > r.InnerH+1 || r.FrameShown <= 0 || !r.VoteIn || !r.VoteHit {
					problems = append(problems, fmt.Sprintf("the long report at %s, %s, wheel tick %d: page scrolled %.0f of %.0f px, frame shown %.0f px, vote controls in view %v and uncovered %v",
						sc.name, who.name, tick+1, r.Scroll, r.ScrollH, r.FrameShown, r.VoteIn, r.VoteHit))
					break
				}
			}
		}
	}

	// (D) a signed-in Thumbs down lands on #votes with the frame still in view, and then the
	// vote is taken back from there.
	b.rsShow(w, rsSize{"375x844", 375, 844, true}, false, fresh)
	for _, vote := range []string{"down", "none"} {
		if vote == "down" {
			b.rsLoad(w, "/reports/long")
		}
		b.tab.Submit(`document.querySelector('button[name=vote][value="` + vote + `"]').click()`)
		var landed struct {
			Hash, Path           string
			Scroll, FrameShown   float64
			Your                 string
			VoteIn               bool
			ScrollH, InnerHeight float64
		}
		b.tab.Eval(`(() => { const r = document.querySelector("iframe.report-frame").getBoundingClientRect(), c = document.querySelector("button[name=vote]").getBoundingClientRect();
		  const y = document.querySelector(".your-vote");
		  return {hash: location.hash, path: location.pathname, scroll: scrollY, frameShown: Math.max(0, Math.min(r.bottom, innerHeight) - Math.max(r.top, 0)), your: y ? y.textContent : "",
		    voteIn: c.top >= -1 && c.bottom <= innerHeight + 1, scrollH: document.documentElement.scrollHeight, innerHeight: innerHeight}; })()`, &landed)
		t.Logf("after vote=%s: %+v", vote, landed)
		if landed.Path != "/reports/long" || landed.Hash != "#votes" || landed.Scroll != 0 || landed.FrameShown <= 0 || !landed.VoteIn || landed.ScrollH > landed.InnerHeight+1 {
			problems = append(problems, fmt.Sprintf("after vote=%s the landing is %s%s, scrolled %.0f px, with %.0f px of the frame and the votes in view %v", vote, landed.Path, landed.Hash, landed.Scroll, landed.FrameShown, landed.VoteIn))
		}
		if (vote == "down") != (landed.Your == "Your vote: thumbs down.") {
			problems = append(problems, fmt.Sprintf("after vote=%s the page says %q", vote, landed.Your))
		}
	}
	if len(problems) > 0 {
		t.Errorf("%d problem(s):\n%s", len(problems), strings.Join(problems, "\n"))
	}
}

// rsInput starts the positive control of the trusted-input checks: capture listeners on the
// document that record whether each key and pointer event the page saw was trusted.
const rsInput = `(() => { window.__input = []; for (const t of ["keydown", "pointerdown"]) document.addEventListener(t, (e) => window.__input.push({ type: t, trusted: e.isTrusted, key: e.key, code: e.keyCode }), true); return true; })()`

// rsPlace reads where the page and the frame are, and what is open.
const rsPlace = `(async (A) => {` + rsLib + `
  await sleep(150);
  const y = document.querySelector(".your-vote");
  return { href: location.href, scrollX: scrollX, scrollY: scrollY, frame: box(frame()), open: openPop(), your: y ? y.textContent : "", input: window.__input || [] };
})(ARGS)`

type rsPlaceReading struct {
	Href    string
	ScrollX float64
	ScrollY float64
	Frame   []float64
	Open    string
	Your    string
	Input   []struct {
		Type    string
		Trusted bool
		Key     string
		Code    int
	}
}

// rsAim finds one control by selector, scrolls it to the nearest edge and returns where to
// click it (hit-tested), or an error saying why it cannot be clicked.
const rsAim = `(async (A) => {` + rsLib + `
  const e = document.querySelector(A.sel);
  if (!e) return { err: "nothing matches " + A.sel };
  e.scrollIntoView({ block: "nearest", inline: "nearest", behavior: "instant" });
  await sleep(100);
  const at = hits(e);
  return at ? { x: at[0], y: at[1] } : { err: name(e) + " is covered or out of view" };
})(ARGS)`

// rsTitle is the centre of the first text line of the h1, with what is there and whether the
// point lies outside the open pop-up and the report frame: the pinned place where a click
// on the page outside a pop-up closes it.
const rsTitle = `(async (A) => {` + rsLib + `
  const h1 = document.querySelector("main.reader > h1");
  const range = document.createRange(); range.selectNodeContents(h1);
  const first = range.getClientRects()[0];
  const x = first.left + first.width / 2, y = first.top + first.height / 2;
  const hit = document.elementFromPoint(x, y);
  const rectOf = (e) => e.getBoundingClientRect();
  const pop = document.querySelector("[popover]:popover-open");
  const inside = (r) => x >= r.left && x <= r.right && y >= r.top && y <= r.bottom;
  return { x: x, y: y, hit: name(hit), isH1: hit === h1, inPop: pop ? inside(rectOf(pop)) : false, inFrame: inside(rectOf(frame())), popTop: pop ? rectOf(pop).top : -1 };
})(ARGS)`

type rsSpot struct {
	Err     string
	X, Y    float64
	Hit     string
	IsH1    bool
	InPop   bool
	InFrame bool
	PopTop  float64
}

// TestCommentsPopUpOpensAndCloses mirrors finish line 3 and spike 214's readings (a) to (h) on
// the shipped page: at 1280x900 and 375x844, signed out and signed in (the reader who has
// voted), the pop-up is closed at load (display none, IDL popover auto), one trusted click on
// the button that shows the count opens it without scrolling the page or moving the frame, and
// it closes with Escape (finish line 3's keyDown and the spike's rawKeyDown), the top Close,
// the end Close and a click on the first line of the h1, each time leaving the scroll, the
// frame's box and the address as they were. The point of the h1 click is outside the pop-up and
// off the frame, and the click changes no vote. A click over the frame is recorded: it does not
// close the pop-up. The positive control logs whether each event the page saw was trusted.
func TestCommentsPopUpOpensAndCloses(t *testing.T) {
	w := seedLook(t)
	b := newLookBrowser(t)
	var problems []string
	bad := func(where, format string, a ...any) {
		problems = append(problems, where+": "+fmt.Sprintf(format, a...))
	}
	for _, who := range []struct{ name, sid string }{{"signed out", ""}, {"signed in", w.reader}} {
		for _, sc := range []rsSize{{"375x844", 375, 844, true}, {"1280x900", 1280, 900, false}} {
			b.rsShow(w, sc, false, who.sid)
			where := sc.name + ", " + who.name
			args := map[string]any{"w": sc.w, "h": sc.h}
			b.rsLoad(w, "/reports/x")
			b.tab.Eval(rsInput, nil)

			// (a) closed at load: not drawn, IDL popover auto, on both pop-ups.
			var closed struct {
				Pops []struct {
					ID, Popover, Display string
					Open                 bool
				}
			}
			b.tab.Eval(`({pops: [...document.querySelectorAll("[popover]")].map((e) => ({id: e.id, popover: e.popover, display: getComputedStyle(e).display, open: e.matches(":popover-open")}))})`, &closed)
			if len(closed.Pops) != 2 {
				bad(where, "%d [popover] elements, want the comments and the feedback", len(closed.Pops))
			}
			for _, p := range closed.Pops {
				if p.Popover != "auto" || p.Display != "none" || p.Open {
					bad(where, "#%s as loaded: popover %q, display %q, open %v, want auto, none, closed", p.ID, p.Popover, p.Display, p.Open)
				}
			}
			var before rsPlaceReading
			b.rsEval(rsPlace, args, &before)

			// open: one click on the button that shows the count.
			openIt := func(step string) bool {
				var c rsSpot
				b.rsEval(rsAim, map[string]any{"w": sc.w, "h": sc.h, "sel": "button.comment-count"}, &c)
				if c.Err != "" {
					bad(where, "%s: %s", step, c.Err)
					return false
				}
				b.rsClick(c.X, c.Y)
				var after rsPlaceReading
				b.rsEval(rsPlace, args, &after)
				switch {
				case after.Open != "comments":
					bad(where, "%s: after one click on the count, %q is open, want comments", step, after.Open)
				case math.Abs(after.ScrollY-before.ScrollY) > 1 || after.Href != before.Href:
					bad(where, "%s: the click scrolled the page from %v to %v or left %s", step, before.ScrollY, after.ScrollY, before.Href)
				case moved(after.Frame, before.Frame, 0.5):
					bad(where, "%s: opening moved the frame from %v to %v", step, before.Frame, after.Frame)
				default:
					return true
				}
				return false
			}
			settled := func(how string) {
				var after rsPlaceReading
				b.rsEval(rsPlace, args, &after)
				switch {
				case after.Open != "":
					bad(where, "%s does not close the comments: %q is still open", how, after.Open)
				case after.Href != before.Href:
					bad(where, "%s left %s for %s", how, before.Href, after.Href)
				case math.Abs(after.ScrollY-before.ScrollY) > 1 || moved(after.Frame, before.Frame, 0.5):
					bad(where, "%s moved the report: frame %v at scroll %v, was %v at scroll %v", how, after.Frame, after.ScrollY, before.Frame, before.ScrollY)
				case after.Your != before.Your:
					bad(where, "%s changed the vote: %q, was %q", how, after.Your, before.Your)
				}
			}
			trusted := func(typ string, code int) bool {
				var p rsPlaceReading
				b.rsEval(rsPlace, args, &p)
				for _, in := range p.Input {
					if in.Type == typ && in.Trusted && (code == 0 || in.Code == code) {
						return true
					}
				}
				return false
			}

			// (d) Escape, with both recipes.
			for _, down := range []string{"keyDown", "rawKeyDown"} {
				if !openIt("opening for " + down) {
					continue
				}
				b.rsEscape(down)
				settled("Escape sent as " + down)
				if !trusted("keydown", 27) {
					bad(where, "the control logged no trusted keydown with keyCode 27 after Escape sent as %s: the input never arrived, so nothing is said about the pop-up", down)
				}
			}
			// (f) the top Close, then the end Close (the pop-up scrolled to its bottom).
			for _, which := range []struct{ name, sel, scroll string }{
				{"the top Close", "#comments .pop-head > button", ""},
				{"the end Close", "#comments > button.pop-close", `document.querySelector("#comments").scrollTop = document.querySelector("#comments").scrollHeight; true`},
			} {
				if !openIt("opening for " + which.name) {
					continue
				}
				if which.scroll != "" {
					b.tab.Eval(which.scroll, nil)
				}
				var c rsSpot
				b.rsEval(rsAim, map[string]any{"w": sc.w, "h": sc.h, "sel": which.sel}, &c)
				if c.Err != "" {
					bad(where, "%s: %s", which.name, c.Err)
					continue
				}
				b.rsClick(c.X, c.Y)
				settled("a click on " + which.name)
			}
			// (g) a click on the first text line of the h1: uncovered, outside the pop-up, off the frame.
			if openIt("opening for the h1") {
				var s rsSpot
				b.rsEval(rsTitle, args, &s)
				switch {
				case !s.IsH1:
					bad(where, "the first line of the h1 is covered by %s while the pop-up is open", s.Hit)
				case s.InPop || s.InFrame:
					bad(where, "the first line of the h1 lies inside the pop-up (%v) or the frame (%v)", s.InPop, s.InFrame)
				case s.PopTop < 112-1:
					bad(where, "the pop-up reaches up to %.0f px, past the 112 px that keep the header and the h1 uncovered", s.PopTop)
				default:
					b.rsClick(s.X, s.Y)
					settled("a click on the first line of the h1")
				}
			}
			// Recorded, not deciding: a click over the sandboxed frame, outside the pop-up.
			if openIt("opening to click the frame") {
				var pt struct{ X, Y float64 }
				b.tab.Eval(`(() => { const r = document.querySelector("iframe.report-frame").getBoundingClientRect(), p = document.querySelector("[popover]:popover-open").getBoundingClientRect();
				  const x = r.left + 20, y = Math.min(Math.max(r.top + 20, 0), innerHeight - 1); return p.left > x + 5 || p.top > y + 5 ? {x, y} : {x: -1, y: -1}; })()`, &pt)
				if pt.X >= 0 {
					b.rsClick(pt.X, pt.Y)
					var after rsPlaceReading
					b.rsEval(rsPlace, args, &after)
					t.Logf("%s: a click on the frame outside the pop-up leaves %q open (the measured behaviour: no pointerdown reaches the page)", where, after.Open)
				}
				// The click put the focus inside the sandboxed frame, where Escape does not reach the page: the way out
				// from here is the Close button.
				var c rsSpot
				b.rsEval(rsAim, map[string]any{"w": sc.w, "h": sc.h, "sel": "#comments .pop-head > button"}, &c)
				if c.Err != "" {
					bad(where, "after the frame click: %s", c.Err)
				} else {
					b.rsClick(c.X, c.Y)
					settled("the top Close after the frame click")
				}
			}
		}
	}
	// Every [popover] of the reading pages reflects the state the browser computed: auto.
	for _, sid := range []string{"", w.reader, w.owner} {
		for _, path := range []string{"/reports/x", "/"} {
			b.rsShow(w, rsSize{"1280x900", 1280, 900, false}, false, sid)
			b.rsLoad(w, path)
			var states []string
			b.tab.Eval(`[...document.querySelectorAll("[popover]")].map((e) => e.popover)`, &states)
			if len(states) != 2 || states[0] != "auto" || states[1] != "auto" {
				bad("every [popover]", "%s as viewer %q: popover states %v, want [auto auto]", path, sid, states)
			}
		}
	}
	if len(problems) > 0 {
		t.Errorf("%d problem(s):\n%s", len(problems), strings.Join(problems, "\n"))
	}
}

// moved reports whether two boxes differ by more than tol px in any component.
func moved(a, b []float64, tol float64) bool {
	if len(a) != len(b) {
		return true
	}
	for i := range a {
		if math.Abs(a[i]-b[i]) > tol {
			return true
		}
	}
	return false
}
