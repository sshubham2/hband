package server

import (
	"bytes"
	"fmt"
	"image"
	"strings"
	"testing"
)

// patch is the mean colour of the 5x5 block of pixels centred on (x, y).
func patch(img image.Image, x, y int) [3]int {
	var sum [3]int
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			r, g, b, _ := img.At(x+dx, y+dy).RGBA()
			sum[0] += int(r >> 8)
			sum[1] += int(g >> 8)
			sum[2] += int(b >> 8)
		}
	}
	return [3]int{sum[0] / 25, sum[1] / 25, sum[2] / 25}
}

func within(a, b [3]int, tol int) bool {
	for i := range a {
		if d := a[i] - b[i]; d > tol || d < -tol {
			return false
		}
	}
	return true
}

func hexOf(c [3]int) string { return fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2]) }

// frameCases are the three reports the frame is held to: what each paints, and so what
// the site's styling could change.
var frameCases = []struct{ slug, why, html string }{
	{"frame-a", "sets neither a background nor a colour scheme",
		"<!doctype html><title>A</title><p>A sets neither a background nor a colour scheme, so it is drawn on the canvas of a plain page.</p>"},
	{"frame-b", "has its own dark-scheme media query that paints the background",
		"<!doctype html><title>B</title><style>@media (prefers-color-scheme: dark) { html { background: #204060; } }</style><p>B paints its own background when the visitor asks for dark.</p>"},
	{"frame-c", "opts into both schemes and paints no background",
		"<!doctype html><title>C</title><style>:root { color-scheme: light dark; }</style><p>C opts into light and dark and paints nothing, so the browser's canvas shows.</p>"},
}

func uploadFrameCases(h *harness) {
	owner := h.mint(testOwnerID, "the-owner")
	for _, r := range frameCases {
		h.mustUpload(owner, r.slug, "Report "+r.slug, "published", []byte(r.html))
	}
}

// frameVerdict is what the oracle found, by scheme. lost holds the places where the
// frame shows something other than the report's own canvas (the site's styling
// reaches into the report). blind holds the places where the oracle could not tell:
// the palette puts the site's paper within 8 of the canvas, or the frame is too near
// the page's edge for the patch beside it to be on the page.
type frameVerdict struct {
	lost, blind map[string][]string
	logs        []string
}

// frameCanvas holds the site to its isolation promise on the paint, against whatever
// stylesheet h serves: a report in the reader's frame has to look as it looks opened
// alone, under each scheme, whatever the report says about its own background and
// colour scheme. The frame is judged on a patch in its empty right edge, against the
// same offset in /raw/<slug> opened on its own, so it needs no knowledge of what
// Chrome's canvas colours are. It also judges itself: for the report that paints
// nothing the site's paper beside the frame must differ from its canvas by more than
// 8, or a frame that lost its canvas would pass.
func frameCanvas(t *testing.T, b *lookBrowser, h *harness) frameVerdict {
	t.Helper()
	tab := b.tab
	tab.Viewport(1280, 1000, false)
	v := frameVerdict{lost: map[string][]string{}, blind: map[string][]string{}}
	for _, dark := range []bool{false, true} {
		b.setScheme(dark)
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		for _, r := range frameCases {
			tab.Navigate("about:blank")
			tab.Navigate(h.srv.URL + "/reports/" + r.slug)
			var rect [4]float64
			tab.Eval(`(() => { const r = document.querySelector('iframe.report-frame').getBoundingClientRect(); return [r.left, r.top, r.right, r.bottom]; })()`, &rect)
			// The patch beside the frame is 20 px left of it, and a patch off the left of
			// the image reads as black, which differs from every canvas.
			if rect[0] < 24 {
				v.blind[scheme] = append(v.blind[scheme], fmt.Sprintf("%s under %s: the frame starts at x=%.0f, under 24 px, so the patch 20 px beside it is not on the page", r.slug, scheme, rect[0]))
				continue
			}
			img := shoot(t, tab)
			// The frame's inner edge is 1 px inside its border; the patch sits 12 px from
			// the right inner edge and 120 px below the top inner edge, where no report here
			// has any content.
			innerW := int(rect[2]-rect[0]) - 2
			dx, dy := innerW-12, 120
			inside := patch(img, int(rect[0])+1+dx, int(rect[1])+1+dy)
			outside := patch(img, int(rect[0])-20, int(rect[1])+1+dy)

			tab.Navigate("about:blank")
			tab.Navigate(h.srv.URL + "/raw/" + r.slug)
			alone := patch(shoot(t, tab), dx, dy)

			v.logs = append(v.logs, fmt.Sprintf("%s %s (%s): in the frame %s, alone %s, site around the frame %s", r.slug, scheme, r.why, hexOf(inside), hexOf(alone), hexOf(outside)))
			if !within(inside, alone, 8) {
				v.lost[scheme] = append(v.lost[scheme], fmt.Sprintf("%s under %s: the frame shows %s where the report opened alone shows %s: the site's styling reaches into the report", r.slug, scheme, hexOf(inside), hexOf(alone)))
			}
			if r.slug == "frame-c" && within(outside, alone, 8) {
				v.blind[scheme] = append(v.blind[scheme], fmt.Sprintf("%s under %s: the site around the frame is %s and the canvas of a report that paints nothing is %s, within 8 of each other: this palette blinds the canvas check", r.slug, scheme, hexOf(outside), hexOf(alone)))
			}
			// The control: report A sits in a page of the site's colour, so a patch of the
			// site around the frame must differ from one inside it. Without that the test
			// could not tell a canvas of the report's own from the site's surface showing
			// through.
			if r.slug == "frame-a" && within(outside, inside, 8) {
				v.blind[scheme] = append(v.blind[scheme], fmt.Sprintf("under %s, the site around the frame is %s and report A inside it is %s: the patches cannot tell the report's canvas from the site's surface", scheme, hexOf(outside), hexOf(inside)))
			}
		}
	}
	return v
}

func TestReportFrameKeepsItsOwnCanvas(t *testing.T) {
	h := newHarness(t, false)
	uploadFrameCases(h)
	v := frameCanvas(t, newLookBrowser(t), h)
	for _, l := range v.logs {
		t.Log(l)
	}
	for _, scheme := range []string{"light", "dark"} {
		for _, p := range v.lost[scheme] {
			t.Error(p)
		}
		for _, p := range v.blind[scheme] {
			t.Error(p)
		}
	}
}

// The oracle has to be able to fail, in each scheme. The frame's canvas is the one
// declaration of site.css that keeps the site's paper out of a report that paints
// nothing; serve the stylesheet without it and the oracle must report the site's
// styling reaching into the report under light and under dark. A palette whose paper
// is near Chrome's dark canvas fails the first test for blindness; this one fails
// when the oracle itself stops seeing.
func TestFrameOracleSeesADroppedCanvas(t *testing.T) {
	css, err := staticFS.ReadFile("static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	const decl = "background-color: Canvas;"
	if n := bytes.Count(css, []byte(decl)); n != 1 {
		t.Fatalf("site.css holds %q %d times, want exactly once (in the iframe rule): this test takes that one declaration out", decl, n)
	}
	h := newHarness(t, false)
	uploadFrameCases(h)
	serveStylesheet(h, bytes.Replace(css, []byte(decl), nil, 1))
	v := frameCanvas(t, newLookBrowser(t), h)
	for _, l := range v.logs {
		t.Log(l)
	}
	for _, scheme := range []string{"light", "dark"} {
		if len(v.lost[scheme]) == 0 {
			t.Errorf("with the frame's Canvas declaration taken out, the oracle reports nothing under %s: it cannot see a dropped canvas (blind: %s)", scheme, strings.Join(v.blind[scheme], "; "))
		}
	}
}

// The oracle judges itself against a patch 20 px left of the frame, and a frame nearer
// the page's edge than that puts the patch off the image, where it reads as black and
// differs from every canvas. Serve the stylesheet with main uncentred (the frame then
// starts at x=16) and the oracle must say it cannot judge, under both schemes.
func TestFrameOracleSeesAFrameTooNearTheEdge(t *testing.T) {
	css, err := staticFS.ReadFile("static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	const centred = "max-width: var(--page); margin: 0 auto;"
	if n := bytes.Count(css, []byte(centred)); n != 1 {
		t.Fatalf("site.css holds %q %d times, want exactly once (the rule that centres main)", centred, n)
	}
	h := newHarness(t, false)
	uploadFrameCases(h)
	serveStylesheet(h, bytes.Replace(css, []byte(centred), []byte("max-width: var(--page); margin: 0;"), 1))
	v := frameCanvas(t, newLookBrowser(t), h)
	for _, scheme := range []string{"light", "dark"} {
		found := false
		for _, p := range v.blind[scheme] {
			found = found || strings.Contains(p, "under 24 px")
		}
		if !found {
			t.Errorf("with main uncentred, the oracle does not say the frame is too near the page's edge under %s (blind: %v): it would read the off-image patch as black and pass", scheme, v.blind[scheme])
		}
	}
}