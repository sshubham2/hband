// Bug (SL-024): the reader page /reports/<slug> does not give the report most of the
// screen, and at phone width the vote controls are not in view.
//
// Expected: loaded at scroll 0, in a real Chrome, at 1280x900 and at a 375x812
// mobile viewport, signed out and signed in, in light and dark, (A) the sandboxed
// report iframe covers at least half of the viewport, and (B) the vote controls are
// in view (a reader can vote without leaving the report): the Thumbs up and Thumbs
// down buttons when signed in, the "Sign in to vote" prompt when signed out.
//
// Actual: (A) at 1280x900 the frame is 831x660 below ~190 px of header, title and
// byline and beside a 321 px rail, which is 47.6% of the viewport, in light and
// dark. (B) at 375x812 the stage wraps the rail under the frame, so the vote
// controls start below the viewport's bottom (the hint at y ~827, the form at
// y ~937 or lower) and show 0 px at scroll 0.
//
// The test measures the page as laid out; it asserts nothing about how a redesign
// achieves it (no selector other than the frame's /raw/ source, the vote buttons'
// name=vote, and the text "Sign in to vote"). It lives in package server because
// the harness that serves the site in-process (newHarness, mintUser, mustUpload)
// is package-private.
//
// Worst case on this machine: one headless Chrome (CHROME_BIN, skipped when it is
// absent), eight page loads, a few seconds, no files left behind (the profile and
// the data dir are removed when the test ends).

package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/sshubham2/hband/internal/store"
	"github.com/sshubham2/hband/internal/testutil/headless"
)

// readerLayoutBox is one element's rectangle in viewport CSS px, and how much of it
// the viewport shows.
type readerLayoutBox struct {
	Top, Bottom, Left, Right, W, H float64
	ShownW, ShownH                 float64
}

type readerLayoutPage struct {
	VW, VH, ScrollY float64
	Frame           *readerLayoutBox
	Up, Down, Hint  *readerLayoutBox
}

// readerLayoutJS reads the page without changing it. The vote controls are found by
// what they are: the vote buttons, or, when there are none, the element holding the
// text "Sign in to vote".
const readerLayoutJS = `(() => {
  const vw = innerWidth, vh = innerHeight;
  const box = el => {
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return {top: r.top, bottom: r.bottom, left: r.left, right: r.right, w: r.width, h: r.height,
      shownW: Math.max(0, Math.min(r.right, vw) - Math.max(r.left, 0)),
      shownH: Math.max(0, Math.min(r.bottom, vh) - Math.max(r.top, 0))};
  };
  const up = document.querySelector('button[name="vote"][value="up"]');
  const down = document.querySelector('button[name="vote"][value="down"]');
  let hint = null;
  if (!up && !down) {
    const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      if (/sign in to vote/i.test(n.nodeValue)) { hint = n.parentElement; break; }
    }
  }
  return {vw: vw, vh: vh, scrollY: scrollY, frame: box(document.querySelector('iframe[src^="/raw/"]')),
    up: box(up), down: box(down), hint: box(hint)};
})()`

func TestReaderPageFrameFillsScreenAndVotesStayInView(t *testing.T) {
	h := newHarness(t, false)
	const avatar = "/static/no-such-avatar.png" // a same-origin 404, so Chrome never leaves the machine
	owner := h.mintUser(store.User{GitHubID: testOwnerID, Login: "the-owner", AvatarURL: avatar})
	reader := h.mintUser(store.User{GitHubID: 7, Login: "reader-" + strings.Repeat("x", 32), AvatarURL: avatar}) // 39 characters

	// A report much taller than any frame: 200 paragraphs, about 60 KB.
	var rep strings.Builder
	rep.WriteString("<!doctype html><title>long</title><h1>A long report</h1>")
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&rep, "<p>Paragraph %d:", i)
		for j := 0; j < 40; j++ {
			fmt.Fprintf(&rep, " w%d-%d", i, j)
		}
		rep.WriteString("</p>")
	}
	h.mustUpload(owner, "x", "Report X", "published", []byte(rep.String()))

	tab := headless.Open(t)
	if tab == nil {
		return
	}

	type screen struct {
		w, h   int
		mobile bool
	}
	viewers := []struct{ name, sid string }{{"signed-out", ""}, {"signed-in", reader}}
	for _, sc := range []screen{{1280, 900, false}, {375, 812, true}} {
		for _, scheme := range []string{"light", "dark"} {
			for _, v := range viewers {
				name := fmt.Sprintf("%dx%d/%s/%s", sc.w, sc.h, scheme, v.name)
				t.Run(name, func(t *testing.T) {
					tab.Call("Network.clearBrowserCookies", nil)
					if v.sid != "" {
						tab.Call("Network.setCookie", map[string]any{"name": h.sidName(), "value": v.sid, "url": h.srv.URL})
					}
					tab.Viewport(sc.w, sc.h, sc.mobile)
					tab.Call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-color-scheme", "value": scheme}}})
					tab.Navigate("about:blank")
					tab.Navigate(h.srv.URL + "/reports/x")

					var p readerLayoutPage
					tab.Eval(readerLayoutJS, &p)
					raw, _ := json.Marshal(p)
					t.Logf("measured at scroll %.0f: %s", p.ScrollY, raw)

					if p.Frame == nil {
						t.Fatalf("the page has no iframe whose src starts with /raw/")
					}

					// A: the report frame covers at least half of the viewport.
					share := p.Frame.ShownW * p.Frame.ShownH / (p.VW * p.VH)
					if share < 0.5 {
						t.Errorf("the report frame covers %.1f%% of the %.0fx%.0f viewport at scroll %.0f (frame %.0fx%.0f at y %.1f), want at least 50%%",
							100*share, p.VW, p.VH, p.ScrollY, p.Frame.W, p.Frame.H, p.Frame.Top)
					}

					// B: the vote controls are in view at scroll 0.
					shows := func(b *readerLayoutBox) bool { return b != nil && b.ShownW > 0 && b.ShownH > 0 }
					if v.sid != "" {
						if p.Up == nil || p.Down == nil {
							t.Errorf("a signed-in reader is offered no Thumbs up / Thumbs down buttons (button[name=vote])")
						} else if !shows(p.Up) || !shows(p.Down) {
							t.Errorf("the vote controls are out of view at scroll %.0f in the %.0fx%.0f viewport: Thumbs up starts at y %.1f and shows %.1f px, Thumbs down starts at y %.1f and shows %.1f px",
								p.ScrollY, p.VW, p.VH, p.Up.Top, p.Up.ShownH, p.Down.Top, p.Down.ShownH)
						}
					} else {
						if p.Hint == nil {
							t.Errorf("a signed-out reader is shown no \"Sign in to vote\" prompt")
						} else if !shows(p.Hint) {
							t.Errorf("the vote prompt is out of view at scroll %.0f in the %.0fx%.0f viewport: it starts at y %.1f and shows %.1f px",
								p.ScrollY, p.VW, p.VH, p.Hint.Top, p.Hint.ShownH)
						}
					}
				})
			}
		}
	}
}
