package server

// The pop-up tests of the reading screen (SL-024): the fragment opener of thread.js, the
// feedback pop-up, the guard of the closed state, where the pop-up's fixed position and
// scrolling come from, posting from inside the comments pop-up, votes and feedback as
// before, nothing spilling or overlapping (a mirror of finish line 7), and the corpus of
// the old side-by-side rules of the rail. See reader_screen_test.go for the helpers.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/sshubham2/hband/internal/store"
)

// serveFile makes the harness answer path with body, in place of the real file.
func serveFile(h *harness, path, ctype string, body []byte) {
	inner := h.current()
	h.mu.Lock()
	h.handler = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == path {
			rw.Header().Set("Content-Type", ctype)
			rw.Write(body)
			return
		}
		inner.ServeHTTP(rw, r)
	})
	h.mu.Unlock()
}

// rsLanding reads the page after a fragment landing: which pop-up is open, and where the
// target is inside it, with the errors the page's scripts raised.
const rsLanding = `(async (A) => {` + rsLib + `
  await sleep(300);
  const pop = document.querySelector("[popover]:popover-open");
  const t = A.target ? document.getElementById(A.target) : null;
  let inside = null;
  if (pop && t) { const pr = pop.getBoundingClientRect(), tr = t.getBoundingClientRect(); inside = { top: tr.top - pr.top, popH: pr.height, drawn: t.getClientRects().length > 0 }; }
  return { open: pop ? pop.id : "", errs: window.__errs || [], hash: location.hash, inside: inside, frame: !!frame(), scrollY: scrollY, open2: [...document.querySelectorAll("[popover]:popover-open")].length };
})(ARGS)`

type rsLandingReading struct {
	Open   string
	Errs   []string
	Hash   string
	Inside *struct {
		Top, PopH float64
		Drawn     bool
	}
	Frame   bool
	ScrollY float64
	Open2   int
}

// watchErrors makes every page loaded from now on record the errors its scripts raise.
func (b *lookBrowser) watchErrors() {
	b.t.Helper()
	b.tab.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.__errs = []; window.addEventListener("error", (e) => window.__errs.push(String(e.message)));`})
}

var commentIDRE = regexp.MustCompile(`id="comment-(\d+)"`)

// TestFragmentLandingsOpenTheirPopUp: the 303 landings of the write handlers (#comments,
// #comment-<id>, #feedback, #feedback-sent) name something inside a pop-up that the browser
// alone never opens. thread.js opens the pop-up that holds the target and scrolls the target
// into view inside it, on load and on a hashchange. An address that names nothing, something
// outside every pop-up (#votes) or an unknown id, or a malformed escape (#%E0%A4%A), opens
// nothing and raises no error. With thread.js missing, a landing leaves the pop-up closed and
// one click on the count opens it with the target present.
func TestFragmentLandingsOpenTheirPopUp(t *testing.T) {
	w := seedLook(t)
	b := newLookBrowser(t)
	b.watchErrors()
	first := commentIDRE.FindStringSubmatch(w.h.serve("GET", "/reports/x").Body)
	if first == nil {
		t.Fatal("the report page has no comment")
	}
	cap := strconv.FormatInt(w.capID, 10)
	cases := []struct{ name, path, target, open string }{
		{"#comments", "/reports/x#comments", "comments", "comments"},
		{"the first comment", "/reports/x#comment-" + first[1], "comment-" + first[1], "comments"},
		{"the comment at the depth cap", "/reports/x#comment-" + cap, "comment-" + cap, "comments"},
		{"#feedback", "/reports/x#feedback", "feedback", "feedback"},
		{"#feedback-sent", "/reports/x#feedback-sent", "feedback-sent", "feedback"},
		{"home #comments", "/#comments", "comments", "comments"},
		{"#votes", "/reports/x#votes", "", ""},
		{"no fragment", "/reports/x", "", ""},
		{"an unknown id", "/reports/x#no-such-id", "", ""},
		{"a malformed escape", "/reports/x#%E0%A4%A", "", ""},
	}
	var problems []string
	for _, sc := range []rsSize{{"375x844", 375, 844, true}, {"1280x900", 1280, 900, false}} {
		b.rsShow(w, sc, false, w.reader)
		for _, c := range cases {
			b.rsLoad(w, c.path)
			var g rsLandingReading
			b.rsEval(rsLanding, map[string]any{"w": sc.w, "h": sc.h, "target": c.target}, &g)
			where := sc.name + ", " + c.name
			switch {
			case g.Open != c.open:
				problems = append(problems, fmt.Sprintf("%s: %q is open, want %q", where, g.Open, c.open))
			case len(g.Errs) > 0:
				problems = append(problems, fmt.Sprintf("%s: the page raised %v", where, g.Errs))
			case !g.Frame || g.ScrollY != 0:
				problems = append(problems, fmt.Sprintf("%s: the page lost its frame or scrolled to %v", where, g.ScrollY))
			case c.target != "" && c.target != c.open && (g.Inside == nil || !g.Inside.Drawn || g.Inside.Top < -1 || g.Inside.Top >= g.Inside.PopH):
				problems = append(problems, fmt.Sprintf("%s: the target %s is not scrolled into view inside the pop-up: %+v", where, c.target, g.Inside))
			}
		}
		// The address changes without a new document: the pop-up that holds the new target opens, and
		// opening feedback closes the comments (one auto pop-up at a time).
		b.rsLoad(w, "/reports/x")
		b.tab.Eval(`location.hash = "#comments"`, nil)
		var g rsLandingReading
		b.rsEval(rsLanding, map[string]any{"w": sc.w, "h": sc.h, "target": ""}, &g)
		if g.Open != "comments" {
			problems = append(problems, fmt.Sprintf("%s: a hashchange to #comments leaves %q open", sc.name, g.Open))
		}
		b.tab.Eval(`location.hash = "#feedback"`, nil)
		b.rsEval(rsLanding, map[string]any{"w": sc.w, "h": sc.h, "target": ""}, &g)
		if g.Open != "feedback" || g.Open2 != 1 || len(g.Errs) > 0 {
			problems = append(problems, fmt.Sprintf("%s: a hashchange to #feedback leaves %q open (%d open), errors %v: want only the feedback", sc.name, g.Open, g.Open2, g.Errs))
		}
	}

	// With thread.js missing, a landing opens nothing, and one click on the count does.
	missing := seedLook(t)
	serveFile(missing.h, "/static/thread.js", "text/javascript; charset=utf-8", []byte("// nothing\n"))
	mb := newLookBrowser(t)
	mb.rsShow(missing, rsSize{"375x844", 375, 844, true}, false, missing.reader)
	mb.rsLoad(missing, "/reports/x#comment-"+strconv.FormatInt(missing.capID, 10))
	var g rsLandingReading
	mb.rsEval(rsLanding, map[string]any{"w": 375, "h": 844, "target": "comment-" + strconv.FormatInt(missing.capID, 10)}, &g)
	if g.Open != "" || !g.Frame {
		problems = append(problems, fmt.Sprintf("without thread.js a landing leaves %q open (frame %v), want none", g.Open, g.Frame))
	}
	var c rsSpot
	mb.rsEval(rsAim, map[string]any{"w": 375, "h": 844, "sel": "button.comment-count"}, &c)
	if c.Err != "" {
		problems = append(problems, "without thread.js: "+c.Err)
	} else {
		mb.rsClick(c.X, c.Y)
		mb.rsEval(rsLanding, map[string]any{"w": 375, "h": 844, "target": "comment-" + strconv.FormatInt(missing.capID, 10)}, &g)
		if g.Open != "comments" || g.Inside == nil || !g.Inside.Drawn {
			problems = append(problems, fmt.Sprintf("without thread.js one click on the count leaves %q open, target %+v", g.Open, g.Inside))
		}
	}
	if len(problems) > 0 {
		t.Errorf("%d problem(s):\n%s", len(problems), strings.Join(problems, "\n"))
	}
}

// TestFeedbackPopUpOpensAndCloses: a successful send lands on #feedback-sent and opens the
// feedback pop-up with the note revealed and in view; opening the feedback closes the comments;
// the pop-up closes with Escape, the top Close, the end Close and a click on the h1's first
// line. A signed-out landing on #feedback shows a sign-in link that returns to the page it is on
// (the report, or / on the home page).
func TestFeedbackPopUpOpensAndCloses(t *testing.T) {
	w := seedLook(t)
	b := newLookBrowser(t)
	var problems []string
	bad := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	for _, sc := range []rsSize{{"375x844", 375, 844, true}, {"1280x900", 1280, 900, false}} {
		args := map[string]any{"w": sc.w, "h": sc.h}
		b.rsShow(w, sc, false, w.reader)
		b.rsLoad(w, "/reports/x#feedback")
		b.tab.Eval(rsInput, nil)
		var before rsPlaceReading
		b.rsEval(rsPlace, args, &before)
		if before.Open != "feedback" {
			bad("%s: #feedback opens %q", sc.name, before.Open)
			continue
		}
		for _, how := range []string{"Escape", "the top Close", "the end Close", "the first line of the h1"} {
			b.rsLoad(w, "/reports/x#feedback")
			b.tab.Eval(rsInput, nil)
			switch how {
			case "Escape":
				b.rsEscape("keyDown")
			case "the first line of the h1":
				var s rsSpot
				b.rsEval(rsTitle, args, &s)
				if !s.IsH1 || s.InPop || s.InFrame {
					bad("%s: the h1's first line is covered by %s, or inside the pop-up (%v) or the frame (%v)", sc.name, s.Hit, s.InPop, s.InFrame)
					continue
				}
				b.rsClick(s.X, s.Y)
			default:
				sel := "#feedback .pop-head > button"
				if how == "the end Close" {
					sel = "#feedback > button.pop-close"
					b.tab.Eval(`document.querySelector("#feedback").scrollTop = document.querySelector("#feedback").scrollHeight; true`, nil)
				}
				var c rsSpot
				b.rsEval(rsAim, map[string]any{"w": sc.w, "h": sc.h, "sel": sel}, &c)
				if c.Err != "" {
					bad("%s: %s: %s", sc.name, how, c.Err)
					continue
				}
				b.rsClick(c.X, c.Y)
			}
			var after rsPlaceReading
			b.rsEval(rsPlace, args, &after)
			if after.Open != "" || after.Href != before.Href || moved(after.Frame, before.Frame, 0.5) {
				bad("%s: %s leaves %q open, at %s, frame %v (was %v)", sc.name, how, after.Open, after.Href, after.Frame, before.Frame)
			}
		}

		// A send lands on #feedback-sent: the pop-up opens, the note shows, the new letter is listed.
		b.rsShow(w, sc, false, w.reader)
		b.rsLoad(w, "/reports/x#feedback")
		b.tab.Eval(`document.querySelector("#feedback form textarea").value = "A second note, sent from the pop-up in a test."; true`, nil)
		b.tab.Submit(`document.querySelector("#feedback form").submit()`)
		var sent struct {
			Hash, Open, Note, Letters string
			NoteDrawn, NoteInside     bool
		}
		b.tab.Eval(`(async () => { await new Promise((r) => setTimeout(r, 300)); const p = document.querySelector("[popover]:popover-open"), n = document.getElementById("feedback-sent");
		  const pr = p ? p.getBoundingClientRect() : null, nr = n.getBoundingClientRect();
		  return { hash: location.hash, open: p ? p.id : "", note: n.textContent.trim(), letters: [...document.querySelectorAll(".own-feedback .body")].map((e) => e.textContent).join("|"),
		    noteDrawn: n.getClientRects().length > 0, noteInside: !!pr && nr.top >= pr.top - 1 && nr.bottom <= pr.bottom + 1 }; })()`, &sent)
		if sent.Hash != "#feedback-sent" || sent.Open != "feedback" || sent.Note != "Sent to the author." || !sent.NoteDrawn || !sent.NoteInside || !strings.Contains(sent.Letters, "A second note, sent from the pop-up in a test.") {
			bad("%s: after a send: %+v", sc.name, sent)
		}

		// Opening the feedback closes the comments, and a signed-out landing offers a link back.
		b.rsLoad(w, "/reports/x#comments")
		b.tab.Eval(`location.hash = "#feedback"; true`, nil)
		var g rsLandingReading
		b.rsEval(rsLanding, map[string]any{"w": sc.w, "h": sc.h, "target": ""}, &g)
		if g.Open != "feedback" || g.Open2 != 1 {
			bad("%s: opening the feedback with the comments open leaves %q open (%d)", sc.name, g.Open, g.Open2)
		}
		for _, p := range []struct{ path, next string }{{"/reports/x#feedback", "/reports/x"}, {"/#feedback", "/"}} {
			b.rsShow(w, sc, false, "")
			b.rsLoad(w, p.path)
			var link struct {
				Open, Next string
				In         bool
			}
			b.tab.Eval(`(async () => { await new Promise((r) => setTimeout(r, 200)); const a = document.querySelector("#feedback .feedback-hint a"), pop = document.querySelector("[popover]:popover-open");
			  const r = a ? a.getBoundingClientRect() : null;
			  return { open: pop ? pop.id : "", next: a ? new URL(a.href).searchParams.get("next") : "", in: !!r && r.top >= 0 && r.bottom <= innerHeight }; })()`, &link)
			if link.Open != "feedback" || link.Next != p.next || !link.In {
				bad("%s: a signed-out landing on %s: open %q, the link returns to %q (want %q), in view %v", sc.name, p.path, link.Open, link.Next, p.next, link.In)
			}
		}
	}
	if len(problems) > 0 {
		t.Errorf("%d problem(s):\n%s", len(problems), strings.Join(problems, "\n"))
	}
}

// TestClosedPopUpStaysUndrawn: the guard [popover]:not(:popover-open) { display: none !important }
// keeps a closed pop-up out of the page's flow whatever display a later rule gives it. The
// stylesheet with a later author rule `#comments, #feedback { display: block }` still draws
// neither; the same stylesheet with the guard taken out draws both, all the time, over the report, so the
// check can fail.
func TestClosedPopUpStaysUndrawn(t *testing.T) {
	css, err := staticFS.ReadFile("static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	const guard = "[popover]:not(:popover-open) { display: none !important; }"
	if strings.Count(string(css), guard) != 1 {
		t.Fatalf("site.css has no single `%s`", guard)
	}
	const extra = "\n#comments, #feedback { display: block; }\n"
	for _, c := range []struct {
		name  string
		css   string
		drawn bool
	}{
		{"with the guard", string(css) + extra, false},
		{"without the guard", strings.Replace(string(css), guard, "", 1) + extra, true},
	} {
		w := seedLook(t)
		serveFile(w.h, "/static/site.css", "text/css; charset=utf-8", []byte(c.css))
		b := newLookBrowser(t)
		b.rsShow(w, rsSize{"1280x900", 1280, 900, false}, false, w.reader)
		b.rsLoad(w, "/reports/x")
		var g struct {
			Pops []struct {
				ID, Display string
				Rects       int
			}
			ScrollH float64
			InnerH  float64
		}
		b.tab.Eval(`({pops: [...document.querySelectorAll("[popover]")].map((e) => ({id: e.id, display: getComputedStyle(e).display, rects: e.getClientRects().length})),
		  scrollH: document.documentElement.scrollHeight, innerH: innerHeight})`, &g)
		for _, p := range g.Pops {
			if drawn := p.Rects > 0; drawn != c.drawn {
				t.Errorf("%s: #%s has display %q and %d boxes, drawn %v, want %v", c.name, p.ID, p.Display, p.Rects, drawn, c.drawn)
			}
		}
		// Without the guard the closed pop-ups are drawn all the time, fixed over the report (the browser's own
		// rule keeps them out of the flow); with it the page is exactly one window tall and has nothing over it.
		if g.ScrollH > g.InnerH+1 {
			t.Errorf("%s: the page is %.0f px in a %.0f px window", c.name, g.ScrollH, g.InnerH)
		}
		if len(g.Pops) != 2 {
			t.Errorf("%s: %d pop-ups on the page, want 2", c.name, len(g.Pops))
		}
	}
}

// styleReading is the part of CSS.getMatchedStylesForNode this test reads.
type styleReading struct {
	InlineStyle *struct {
		CSSProperties []struct{ Name string } `json:"cssProperties"`
	} `json:"inlineStyle"`
	AttributesStyle *struct {
		CSSProperties []struct{ Name string } `json:"cssProperties"`
	} `json:"attributesStyle"`
	MatchedCSSRules []struct {
		Rule struct {
			Origin       string `json:"origin"`
			SelectorList struct {
				Text string `json:"text"`
			} `json:"selectorList"`
			Style struct {
				CSSProperties []struct{ Name string } `json:"cssProperties"`
			} `json:"style"`
		} `json:"rule"`
	} `json:"matchedCSSRules"`
}

var popGeometryRE = regexp.MustCompile(`^(position|inset(-.*)?|top|right|bottom|left|overflow(-.*)?)$`)

// TestPopUpPositionComesFromTheBrowser: an open pop-up is position fixed and overflow auto, and
// every one of those declarations comes from the browser's own [popover] rule (origin
// user-agent): no author rule (origin regular), no inline style and no style attribute that
// matches it declares a position, an inset, top, right, bottom, left or any overflow. The
// fitness rules refuse to spell fixed or auto in site.css, so the browser has to be the only
// source. Each [popover] of the page is IDL popover auto.
func TestPopUpPositionComesFromTheBrowser(t *testing.T) {
	w := seedLook(t)
	b := newLookBrowser(t)
	var problems []string
	for _, sc := range []rsSize{{"1280x900", 1280, 900, false}, {"375x844", 375, 844, true}} {
		for _, pop := range []string{"comments", "feedback"} {
			b.rsShow(w, sc, false, w.reader)
			b.rsLoad(w, "/reports/x#"+pop)
			where := sc.name + ", #" + pop
			var comp struct{ Open, Position, OX, OY, Mode string }
			b.tab.Eval(`(() => { const p = document.getElementById("`+pop+`"), s = getComputedStyle(p); return {open: p.matches(":popover-open") ? "open" : "closed", position: s.position, ox: s.overflowX, oy: s.overflowY, mode: p.popover}; })()`, &comp)
			if comp.Open != "open" || comp.Position != "fixed" || comp.OX != "auto" || comp.OY != "auto" || comp.Mode != "auto" {
				problems = append(problems, fmt.Sprintf("%s: %+v, want an open pop-up, fixed, overflow auto, popover auto", where, comp))
			}
			var doc struct {
				Root struct {
					NodeID int `json:"nodeId"`
				}
			}
			if err := json.Unmarshal(b.tab.Call("DOM.getDocument", map[string]any{"depth": 0}), &doc); err != nil {
				t.Fatal(err)
			}
			var q struct {
				NodeID int `json:"nodeId"`
			}
			if err := json.Unmarshal(b.tab.Call("DOM.querySelector", map[string]any{"nodeId": doc.Root.NodeID, "selector": "#" + pop}), &q); err != nil || q.NodeID == 0 {
				t.Fatalf("%s: no node: %v", where, err)
			}
			var m styleReading
			if err := json.Unmarshal(b.tab.Call("CSS.getMatchedStylesForNode", map[string]any{"nodeId": q.NodeID}), &m); err != nil {
				t.Fatal(err)
			}
			uaPosition, regular := false, 0
			for _, r := range m.MatchedCSSRules {
				for _, p := range r.Rule.Style.CSSProperties {
					switch {
					case r.Rule.Origin == "user-agent" && p.Name == "position":
						uaPosition = true
					case r.Rule.Origin == "regular" && popGeometryRE.MatchString(p.Name):
						problems = append(problems, fmt.Sprintf("%s: the author rule %q declares %s: the pop-up's position and scrolling must come from the browser", where, r.Rule.SelectorList.Text, p.Name))
					}
				}
				if r.Rule.Origin == "regular" {
					regular++
				}
			}
			for _, s := range []*struct {
				CSSProperties []struct{ Name string } `json:"cssProperties"`
			}{m.InlineStyle, m.AttributesStyle} {
				if s == nil {
					continue
				}
				for _, p := range s.CSSProperties {
					if popGeometryRE.MatchString(p.Name) {
						problems = append(problems, fmt.Sprintf("%s: an inline or attribute style declares %s", where, p.Name))
					}
				}
			}
			if !uaPosition || regular == 0 {
				problems = append(problems, fmt.Sprintf("%s: the reading found %d author rules and the browser's position: %v: it did not read the cascade", where, regular, uaPosition))
			}
		}
	}
	if len(problems) > 0 {
		t.Errorf("%d problem(s):\n%s", len(problems), strings.Join(problems, "\n"))
	}
}

// TestCommentsArePostedFromThePopUp mirrors finish line 4's writing steps at 375x844: a signed-in
// reader writes a top-level comment in the open comments pop-up, and a reply through the Reply
// summary of that comment. Each POST's 303 lands on #comment-<id> in a new document, and thread.js
// opens the pop-up with the new comment in view inside it; the reply is drawn beneath its parent.
func TestCommentsArePostedFromThePopUp(t *testing.T) {
	h := newHarness(t, false)
	const avatar = "/static/no-such-avatar.png"
	owner := h.mintUser(store.User{GitHubID: testOwnerID, Login: "the-owner", AvatarURL: avatar})
	reader := h.mintUser(store.User{GitHubID: 7, Login: "reader-" + strings.Repeat("x", 32), AvatarURL: avatar})
	h.mustUpload(owner, "x", "Report X", "published", reportHTML(300, "x"))
	w := &lookWorld{h: h, slug: "x"}
	b := newLookBrowser(t)
	sc := rsSize{"375x844", 375, 844, true}
	b.rsShow(w, sc, false, reader)
	args := map[string]any{"w": sc.w, "h": sc.h}
	var problems []string

	b.rsLoad(w, "/reports/x#comments")
	var g rsLandingReading
	b.rsEval(rsLanding, map[string]any{"w": sc.w, "h": sc.h, "target": "comments"}, &g)
	if g.Open != "comments" {
		t.Fatalf("#comments opens %q", g.Open)
	}
	b.tab.Eval(`document.querySelector("#comments > form textarea").value = "A top-level comment, written inside the pop-up."; true`, nil)
	b.tab.Submit(`document.querySelector("#comments > form").submit()`)
	landed := func(want string) (id string) {
		var l struct {
			Hash, Open string
			Text       string
			Top, PopH  float64
			Drawn      bool
		}
		b.tab.Eval(`(async () => { await new Promise((r) => setTimeout(r, 300)); const p = document.querySelector("[popover]:popover-open"), id = location.hash.slice(1), c = document.getElementById(id);
		  const pr = p ? p.getBoundingClientRect() : {top: 0, height: 0}, cr = c ? c.getBoundingClientRect() : {top: -9999};
		  return { hash: location.hash, open: p ? p.id : "", text: c ? c.textContent : "", top: cr.top - pr.top, popH: pr.height, drawn: !!c && c.getClientRects().length > 0 }; })()`, &l)
		m := regexp.MustCompile(`^#comment-(\d+)$`).FindStringSubmatch(l.Hash)
		if m == nil || l.Open != "comments" || !l.Drawn || l.Top < -1 || l.Top >= l.PopH || !strings.Contains(l.Text, want) {
			problems = append(problems, fmt.Sprintf("after posting %q: %+v", want, l))
			return ""
		}
		return m[1]
	}
	top := landed("A top-level comment, written inside the pop-up.")
	if top != "" {
		var c rsSpot
		b.rsEval(rsAim, map[string]any{"w": sc.w, "h": sc.h, "sel": "#comment-" + top + " > details.reply > summary"}, &c)
		if c.Err != "" {
			problems = append(problems, "the Reply summary: "+c.Err)
		} else {
			b.rsClick(c.X, c.Y)
			var open bool
			b.tab.Eval(`document.querySelector("#comment-`+top+` > details.reply").open`, &open)
			if !open {
				problems = append(problems, "a click on the Reply summary does not open the reply form")
			}
			b.tab.Eval(`document.querySelector("#comment-`+top+` > details.reply textarea").value = "A reply, written inside the pop-up."; true`, nil)
			b.tab.Submit(`document.querySelector("#comment-` + top + ` > details.reply form").submit()`)
			reply := landed("A reply, written inside the pop-up.")
			var nested bool
			b.tab.Eval(`!!document.querySelector("#comment-`+top+` .replies > #comment-`+reply+`")`, &nested)
			if reply != "" && (!nested || reply == top) {
				problems = append(problems, fmt.Sprintf("the reply %s is not drawn beneath its parent %s", reply, top))
			}
		}
	}
	var p rsPlaceReading
	b.rsEval(rsPlace, args, &p)
	if len(problems) > 0 {
		t.Errorf("%d problem(s):\n%s", len(problems), strings.Join(problems, "\n"))
	}
}

// TestVotesAndFeedbackFromTheReadingScreen mirrors finish line 5 at 1280x900: a signed-in reader
// votes up, changes to down and withdraws the vote by pressing the band's buttons (each lands on
// #votes with the new state), opens the feedback pop-up with a click on its opener, sends a
// message, and sees the message with the author's reply; the owner opens it and finds the link to
// the report's admin page, with no form.
func TestVotesAndFeedbackFromTheReadingScreen(t *testing.T) {
	w := seedLook(t)
	b := newLookBrowser(t)
	sc := rsSize{"1280x900", 1280, 900, false}
	var problems []string
	b.rsShow(w, sc, false, w.reader)
	b.rsLoad(w, "/reports/x")
	state := func() (string, bool) {
		var s struct {
			Your string
			Back bool
			Hash string
		}
		b.tab.Eval(`({your: (document.querySelector(".your-vote") || {textContent: ""}).textContent, back: !!document.querySelector("button[name=vote][value=none]"), hash: location.hash})`, &s)
		return s.Your, s.Back
	}
	if your, back := state(); your != "Your vote: thumbs up." || !back {
		problems = append(problems, fmt.Sprintf("the seeded reader's page says %q (take back %v)", your, back))
	}
	for _, step := range []struct{ value, want string }{{"down", "Your vote: thumbs down."}, {"none", ""}, {"up", "Your vote: thumbs up."}} {
		var c rsSpot
		b.rsEval(rsAim, map[string]any{"w": sc.w, "h": sc.h, "sel": `button[name=vote][value="` + step.value + `"]`}, &c)
		if c.Err != "" {
			problems = append(problems, "vote "+step.value+": "+c.Err)
			continue
		}
		b.tab.Submit(`document.querySelector('button[name=vote][value="` + step.value + `"]').click()`)
		var hash string
		b.tab.Eval(`location.hash`, &hash)
		if your, _ := state(); your != step.want || hash != "#votes" {
			problems = append(problems, fmt.Sprintf("after vote=%s the page says %q at %s, want %q at #votes", step.value, your, hash, step.want))
		}
	}
	// The feedback pop-up, opened by a click on its opener.
	var c rsSpot
	b.rsEval(rsAim, map[string]any{"w": sc.w, "h": sc.h, "sel": "button.feedback-opener"}, &c)
	if c.Err != "" {
		problems = append(problems, "the feedback opener: "+c.Err)
	} else {
		b.rsClick(c.X, c.Y)
		var f struct {
			Open, Text string
			Replies    int
			Form       bool
		}
		b.tab.Eval(`(async () => { await new Promise((r) => setTimeout(r, 200)); const p = document.querySelector("[popover]:popover-open");
		  return { open: p ? p.id : "", text: p ? p.textContent : "", replies: document.querySelectorAll("#feedback .feedback-reply").length, form: !!document.querySelector("#feedback form textarea") }; })()`, &f)
		if f.Open != "feedback" || !f.Form || f.Replies != 1 || !strings.Contains(f.Text, "A private note to the author.") || !strings.Contains(f.Text, "The author's answer to the private note.") {
			problems = append(problems, fmt.Sprintf("after a click on the feedback opener: open %q, form %v, %d replies, the letter and its answer in the text: %v", f.Open, f.Form, f.Replies, strings.Contains(f.Text, "The author's answer")))
		}
		b.tab.Eval(`document.querySelector("#feedback form textarea").value = "One more note from the reading screen."; true`, nil)
		b.tab.Submit(`document.querySelector("#feedback form").submit()`)
		var sent struct {
			Hash, Open, Text string
			Note             bool
		}
		b.tab.Eval(`(async () => { await new Promise((r) => setTimeout(r, 300)); const p = document.querySelector("[popover]:popover-open"), n = document.getElementById("feedback-sent");
		  return { hash: location.hash, open: p ? p.id : "", text: p ? p.textContent : "", note: n.getClientRects().length > 0 }; })()`, &sent)
		if sent.Hash != "#feedback-sent" || sent.Open != "feedback" || !sent.Note || !strings.Contains(sent.Text, "One more note from the reading screen.") || !strings.Contains(sent.Text, "The author's answer to the private note.") {
			problems = append(problems, fmt.Sprintf("after sending: %+v", sent))
		}
	}
	// The owner: the link to the admin page, no form.
	b.rsShow(w, sc, false, w.owner)
	b.rsLoad(w, "/reports/x#feedback")
	var own struct {
		Open string
		Link string
		Form bool
	}
	b.tab.Eval(`(async () => { await new Promise((r) => setTimeout(r, 200)); const a = document.querySelector("#feedback .feedback-hint a"), p = document.querySelector("[popover]:popover-open");
	  return { open: p ? p.id : "", link: a ? a.getAttribute("href") : "", form: !!document.querySelector("#feedback form") }; })()`, &own)
	if own.Open != "feedback" || own.Link != "/admin/reports/x#feedback" || own.Form {
		problems = append(problems, fmt.Sprintf("the owner's feedback pop-up: %+v", own))
	}
	if len(problems) > 0 {
		t.Errorf("%d problem(s):\n%s", len(problems), strings.Join(problems, "\n"))
	}
}

// rsOpenThenProbe opens one pop-up with a click on its opener (the finish test's way) and
// reads that it is open.
const rsOpened = `(async (A) => {` + rsLib + `
  await sleep(250);
  const pop = document.querySelector("[popover]:popover-open");
  return { id: pop ? pop.id : "", position: pop ? getComputedStyle(pop).position : "" };
})(ARGS)`

// rsSpill is finish line 7's reading, with the pop-up the open popover of the page: the page
// is no wider than the viewport, no box scrolls or clips sideways, the pop-up lies inside the
// viewport and nothing sticks out of it, nothing is cut off, and every element can be scrolled
// to the middle of the viewport and is the one the browser finds there. It also reads the
// width of a comment at the depth cap.
const rsSpill = `(async (A) => {` + rsLib + `
  const out = [];
  const bad = (code, e, msg) => out.push(code + ": " + name(e) + " " + msg);
  const de = document.documentElement;
  if (A.mobile) {
    if (de.scrollWidth > A.w) bad("sideways", de, "is " + de.scrollWidth + " px wide on a " + A.w + " px phone");
    if (innerWidth !== A.w) bad("sideways", de, "widened the phone's layout viewport to " + innerWidth + " px");
  } else if (de.scrollWidth > de.clientWidth) bad("sideways", de, "is " + de.scrollWidth + " px wide in a " + de.clientWidth + " px window");
  const pop = document.querySelector("[popover]:popover-open");
  if (!drawn(pop)) return { problems: ["the pop-up is not open"], probed: 0, cap: -1 };
  const pr0 = pop.getBoundingClientRect();
  if (pr0.left < -1 || pr0.right > A.w + 1) bad("sideways", pop, "reaches from " + Math.round(pr0.left) + " to " + Math.round(pr0.right) + " px, wider than the " + A.w + " px viewport");
  if (pr0.top < -1 || pr0.bottom > A.h + 1) bad("cut-off", pop, "runs from " + Math.round(pr0.top) + " to " + Math.round(pr0.bottom) + " px, past the " + A.h + " px viewport it is fixed to");
  if (pop.scrollWidth > pop.clientWidth + 1) bad("sideways", pop, "scrolls sideways: " + pop.scrollWidth + " px of content in " + pop.clientWidth + " px");
  const own = new Set(["IFRAME", "TEXTAREA", "INPUT", "SELECT", "IMG", "OPTION"]);
  for (const e of [pop, ...pop.querySelectorAll("*")]) {
    if (own.has(e.tagName) || !drawn(e) || e.clientWidth <= 2 || e.clientHeight <= 2) continue;
    const s = getComputedStyle(e);
    if (e !== pop && (s.overflowX === "auto" || s.overflowX === "scroll") && e.scrollWidth > e.clientWidth + 1) bad("sideways", e, "scrolls sideways inside itself: " + e.scrollWidth + " px of content in " + e.clientWidth + " px");
    if ((s.overflowX === "hidden" || s.overflowX === "clip") && e.scrollWidth > e.clientWidth + 1) bad("cut-off", e, "cuts off " + (e.scrollWidth - e.clientWidth) + " px of its content at the side");
    if ((s.overflowY === "hidden" || s.overflowY === "clip") && e.scrollHeight > e.clientHeight + 1) bad("cut-off", e, "cuts off " + (e.scrollHeight - e.clientHeight) + " px of its content at the bottom");
  }
  const sel = "a[href], button, input:not([type=hidden]), select, textarea, summary, label, h1, h2, h3, h4, p, li, time, img, span, dt, dd, th, td";
  let probed = 0;
  for (const e of pop.querySelectorAll(sel)) {
    if (!drawn(e)) continue;
    const shut = e.closest("details:not([open])");
    if (shut) { const sm = shut.querySelector(":scope > summary"); if (!(sm && sm.contains(e))) continue; }
    if (e.tagName === "SPAN" && ![...e.childNodes].some((k) => k.nodeType === 3 && k.data.trim())) continue;
    const r0 = e.getBoundingClientRect();
    if (r0.width < 4 || r0.height < 4) continue;
    e.scrollIntoView({ block: "center", inline: "nearest", behavior: "instant" });
    probed++;
    const r = e.getBoundingClientRect();
    if (r.left < -1 || r.right > A.w + 1) { bad("cut-off", e, "reaches from " + Math.round(r.left) + " to " + Math.round(r.right) + " px, past the side of the " + A.w + " px viewport"); continue; }
    const b = pop.getBoundingClientRect();
    if (r.left < b.left - 1 || r.right > b.right + 1) { bad("sideways", e, "sticks out of the side of the pop-up's box"); continue; }
    const x = (r.left + r.right) / 2, y = (r.top + r.bottom) / 2;
    if (x < 0 || y < 0 || x >= A.w || y >= A.h) { bad("cut-off", e, "cannot be brought into view: its middle stays at " + Math.round(x) + "," + Math.round(y)); continue; }
    const h = document.elementFromPoint(x, y);
    if (!h || (h !== e && !e.contains(h) && !h.contains(e))) bad("overlap", e, "is covered by " + name(h) + " at " + Math.round(x) + "," + Math.round(y));
  }
  let cap = -1;
  for (const e of pop.querySelectorAll(".comment .body")) {
    let depth = 1;
    for (let n = e.parentElement; n; n = n.parentElement) if (n.classList.contains("replies")) depth++;
    if (depth === A.cap) { const w = e.getBoundingClientRect().width; if (cap < 0 || w < cap) cap = w; }
  }
  pop.scrollTop = 0;
  return { problems: out, probed, cap };
})(ARGS)`

// TestNothingSpillsFromTheReadingScreen mirrors finish line 7: at 375x844 and 1280x900, light
// and dark, signed out and signed in, with each pop-up opened by one click on its opener and
// every <details> opened, nothing on the page or in the open pop-up overflows sideways, overlaps
// or is cut off. The phone is run in mobile emulation (the mode of the finish test) and again as
// the non-mobile 390-wide picture the engine photographs, where the pop-up's own scrollbar
// takes 15 px; a comment at the depth cap keeps at least 240 px inside the comments pop-up.
func TestNothingSpillsFromTheReadingScreen(t *testing.T) {
	w := seedLook(t)
	b := newLookBrowser(t)
	var problems []string
	probes := 0
	sizes := []rsSize{{"375x844", 375, 844, true}, {"1280x900", 1280, 900, false}, {"375x844 non-mobile", 375, 844, false}}
	for _, who := range []struct{ name, sid string }{{"signed out", ""}, {"signed in", w.reader}} {
		for _, sc := range sizes {
			for _, dark := range []bool{false, true} {
				if sc.name == "375x844 non-mobile" && !dark {
					continue
				}
				b.rsShow(w, sc, dark, who.sid)
				for _, pop := range []struct{ id, opener string }{{"comments", "button.comment-count"}, {"feedback", "button.feedback-opener"}} {
					where := fmt.Sprintf("%s, dark %v, %s, the %s pop-up", sc.name, dark, who.name, pop.id)
					b.rsLoad(w, "/reports/x")
					var c rsSpot
					b.rsEval(rsAim, map[string]any{"w": sc.w, "h": sc.h, "sel": pop.opener}, &c)
					if c.Err != "" {
						problems = append(problems, where+": "+c.Err)
						continue
					}
					b.rsClick(c.X, c.Y)
					var o struct{ ID, Position string }
					b.rsEval(rsOpened, map[string]any{"w": sc.w, "h": sc.h}, &o)
					if o.ID != pop.id || o.Position != "fixed" {
						problems = append(problems, fmt.Sprintf("%s: one click on the opener leaves %q open (position %q)", where, o.ID, o.Position))
						continue
					}
					for _, state := range []string{"closed details", "details open"} {
						if state == "details open" {
							b.tab.Eval(`document.querySelectorAll("[popover]:popover-open details").forEach((d) => { d.open = true; }); true`, nil)
						}
						var r struct {
							Problems []string
							Probed   int
							Cap      float64
						}
						b.rsEval(rsSpill, map[string]any{"w": sc.w, "h": sc.h, "mobile": sc.mobile, "cap": threadDepthCap}, &r)
						probes++
						t.Logf("%s, %s: %d elements probed, %d problem(s), comment at the cap %.0f px", where, state, r.Probed, len(r.Problems), r.Cap)
						for _, p := range r.Problems {
							problems = append(problems, where+", "+state+": "+p)
						}
						if pop.id == "comments" && who.sid != "" && sc.w == 375 && r.Cap < 240 {
							problems = append(problems, fmt.Sprintf("%s, %s: a comment at the depth cap keeps %.0f px, want at least 240", where, state, r.Cap))
						}
					}
				}
			}
		}
	}
	if len(problems) > 0 {
		shown := problems
		if len(shown) > 60 {
			shown = shown[:60]
		}
		t.Errorf("%d problem(s) in %d readings:\n%s", len(problems), probes, strings.Join(shown, "\n"))
	}
}

// readingRow is one row of testdata/reading_screen_corpus.json: a rule appended to the
// stylesheet, and whether the reading screen must then be reported as broken.
type readingRow struct {
	ID     string `json:"id"`
	Class  string `json:"class"`
	CSS    string `json:"css"`
	Breaks bool   `json:"breaks"`
	Why    string `json:"why"`
}

// readingScreenProblems measures the reading screen at 1280x900 and 375x844 for a reader who
// has not voted, and returns what is wrong with it: the same readings as finish line 1 and the
// budgets of the first-screen contract.
func readingScreenProblems(b *lookBrowser, w *lookWorld, sid string) []string {
	b.t.Helper()
	var out []string
	for _, sc := range []rsSize{{"1280x900", 1280, 900, false}, {"375x844", 375, 844, true}} {
		b.rsShow(w, sc, false, sid)
		b.rsLoad(w, "/reports/x")
		var g rsCoverReading
		b.rsEval(rsCover, map[string]any{"w": sc.w, "h": sc.h}, &g)
		out = append(out, rsProblems(sc.name, g, sc.w, sc.h, 0.60, 2)...)
	}
	return out
}

// TestReadingScreenSurvivesTheRulesOfTheSideBySideRail closes the class "a rule written for the
// rail that stood beside the frame, read again in the stacked one-screen layout": a wrapping
// stage that aligns its boxes at the start, a sheet that grows beside the rail with a
// minimum of 62%, a rail with a length basis, a frame with its own fixed height, the vote form
// that took a row of its own, a band drawn as a panel with a border and padding, and main's
// 4rem bottom padding. testdata/reading_screen_corpus.json plants each one at the end of the
// stylesheet and says whether the reading screen is then broken; the stylesheet as shipped is
// measured first and must be clean. A row that breaks nothing is a rule the design has
// overridden for good; a quiet row is a look-alike that must not be reported.
func TestReadingScreenSurvivesTheRulesOfTheSideBySideRail(t *testing.T) {
	raw, err := os.ReadFile("testdata/reading_screen_corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []readingRow
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rows); err != nil {
		t.Fatalf("testdata/reading_screen_corpus.json: %v", err)
	}
	css, err := staticFS.ReadFile("static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	ids, fire, quiet := map[string]bool{}, 0, 0
	for _, r := range rows {
		if r.ID == "" || r.Class == "" || strings.TrimSpace(r.CSS) == "" || r.Why == "" || ids[r.ID] {
			t.Fatalf("a corpus row has no id, class, css or why, or repeats an id: %+v", r)
		}
		ids[r.ID] = true
		if r.Breaks {
			fire++
		} else {
			quiet++
		}
	}
	if fire < 6 || quiet < 3 {
		t.Fatalf("the corpus has %d rows that break the screen and %d that do not, want at least 6 and 3", fire, quiet)
	}
	w := seedLook(t)
	unvoted := w.h.mintUser(store.User{GitHubID: 71, Login: strings.Repeat("u", 39), AvatarURL: "/static/no-such-avatar.png"})
	b := newLookBrowser(t)
	if got := readingScreenProblems(b, w, unvoted); len(got) > 0 {
		t.Fatalf("the stylesheet as shipped is reported broken:\n%s", strings.Join(got, "\n"))
	}
	for _, r := range rows {
		serveFile(w.h, "/static/site.css", "text/css; charset=utf-8", append(append([]byte(nil), css...), []byte("\n"+r.CSS+"\n")...))
		got := readingScreenProblems(b, w, unvoted)
		t.Logf("%s (%s): %d problem(s) %v", r.ID, r.Class, len(got), got[:min(len(got), 2)])
		if r.Breaks != (len(got) > 0) {
			t.Errorf("row %s (%s): %q\n  the reading screen is reported with %d problem(s) %v, want breaks=%v (%s)", r.ID, r.Class, r.CSS, len(got), got, r.Breaks, r.Why)
		}
	}
}

// TestSignInPromptsReturnToThePage: the prompts of a signed-out visitor ('Sign in to vote.', 'Sign in
// to comment.', the feedback hint, and the header's link) are links to GitHub sign-in whose next is
// the page they are on: /reports/<slug> on the report and / on the home page. An anonymous page
// holds no form and no text field, and a signed-in page holds no sign-in link at all.
func TestSignInPromptsReturnToThePage(t *testing.T) {
	w := seedLook(t)
	anchorRE := regexp.MustCompile(`<a [^>]*href="(/auth/github/login\?next=[^"]*)"[^>]*>([^<]*)</a>`)
	for _, c := range []struct{ path, next string }{{"/reports/x", "%2freports%2fx"}, {"/", "%2f"}} {
		anon := w.h.serve("GET", c.path)
		got := map[string]string{}
		for _, m := range anchorRE.FindAllStringSubmatch(anon.Body, -1) {
			if m[1] != "/auth/github/login?next="+c.next {
				t.Errorf("GET %s: the link %q returns to %q, want ?next=%s", c.path, m[2], m[1], c.next)
			}
			got[m[2]] = m[1]
		}
		for _, text := range []string{"Sign in to vote.", "Sign in to comment.", "Sign in to send the author private feedback.", "Sign in with GitHub"} {
			if got[text] == "" {
				t.Errorf("GET %s: no sign-in link says %q (links: %v)", c.path, text, got)
			}
		}
		if strings.Contains(anon.Body, "<form") || strings.Contains(anon.Body, "<textarea") {
			t.Errorf("GET %s: an anonymous page holds a form or a text field", c.path)
		}
		for who, sid := range map[string]string{"reader": w.reader, "owner": w.owner} {
			if body := w.h.serve("GET", c.path, w.h.withSID(sid)).Body; strings.Contains(body, "/auth/github/login") {
				t.Errorf("GET %s as the %s: the page holds a sign-in link", c.path, who)
			}
		}
	}
}
