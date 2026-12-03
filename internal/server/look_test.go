package server

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/sshubham2/hband/internal/store"
	"github.com/sshubham2/hband/internal/testutil/headless"
)

//go:embed testdata/look/bare.html testdata/look/probe.js testdata/look/site.before.css
var lookFS embed.FS

// This file holds the look of every screen to what the design says, in a real
// Chrome (CHROME_BIN, through headless.Open), as measured computed styles and
// layout, never as a picture somebody judges. A screen is measured at 1280 px and
// at a true 375 CSS px mobile viewport, under prefers-color-scheme light and dark,
// signed out, as a reader and as the owner, closed and with every details opened.
// The page-side measurements are testdata/look/probe.js; the browser's own
// default look is read from testdata/look/bare.html, which has no stylesheet.

// lookWorld is a seeded site: an owner, a reader with a 39-character login, a
// second reader who is blocked, a published report with a thread deeper than twice
// the depth cap, a removed comment with a visible reply, the author's own comment,
// a vote, the reader's feedback with the author's reply, and a draft.
type lookWorld struct {
	h        *harness
	owner    string // the owner's session
	reader   string // a signed-in reader, who is not the owner
	slug     string
	branch   string // the branch page the report page's own "continue this thread" points at
	readerID int64
	capID    int64 // the comment at the depth cap: the one the report page cuts with "continue this thread"
}

func seedLook(t *testing.T) *lookWorld {
	t.Helper()
	h := newHarness(t, false)
	// A same-origin path that answers 404: the avatar is a broken image, and Chrome
	// never leaves the machine.
	const avatar = "/static/no-such-avatar.png"
	w := &lookWorld{h: h, slug: "x", readerID: 7}
	w.owner = h.mintUser(store.User{GitHubID: testOwnerID, Login: "the-owner", AvatarURL: avatar})
	w.reader = h.mintUser(store.User{GitHubID: w.readerID, Login: "reader-" + strings.Repeat("x", 32), AvatarURL: avatar}) // 39 characters
	troll := h.mintUser(store.User{GitHubID: 9, Login: "troll", AvatarURL: avatar})
	h.mustUpload(w.owner, "x", "Report X", "published", reportHTML(2000, "x"))
	h.mustUpload(w.owner, "draft", "A draft", "draft", reportHTML(400, "draft"))

	// A chain of 2*cap+2 levels, with an unbroken 300-character body at the cap.
	rep, _, _, _ := h.reportRow("x")
	book := h.book()
	var chain []int64
	parent := int64(0)
	for i := 1; i <= 2*threadDepthCap+2; i++ {
		body := "chain-" + strconv.Itoa(i) + "-end"
		if i == threadDepthCap {
			body = strings.Repeat("W", 300)
		}
		id, err := book.Post(bg, rep, w.readerID, parent, body)
		if err != nil {
			t.Fatalf("seed chain level %d: %v", i, err)
		}
		chain = append(chain, id)
		parent = id
	}
	w.capID = chain[threadDepthCap-1]
	h.say(w.owner, "x", "The author answers the first comment.", chain[0])
	gone := h.say(w.reader, "x", "This one is removed.", 0)
	h.say(w.reader, "x", "A reply under the removed comment.", gone)
	res := h.serve("POST", "/admin/comments/"+strconv.FormatInt(gone, 10)+"/remove", h.withSID(w.owner), withBody(formType, []byte("from=admin")))
	if res.Status != http.StatusSeeOther {
		t.Fatalf("seed: remove a comment: %d %q", res.Status, res.Body)
	}
	h.say(troll, "x", "A comment from an account that is then blocked.", 0)
	h.sendFeedback(troll, "x", "A message from an account that is then blocked.")
	h.mustBlock(w.owner, 9)

	if r := h.postVote(w.reader, "x", "vote=up"); r.Status != http.StatusSeeOther {
		t.Fatalf("seed: vote: %d", r.Status)
	}
	h.sendFeedback(w.reader, "x", "A private note to the author.")
	var fid int64
	if err := h.store.DB().QueryRow(`SELECT id FROM feedback WHERE github_id = ?`, w.readerID).Scan(&fid); err != nil {
		t.Fatalf("seed: the reader's feedback id: %v", err)
	}
	h.mustReply(w.owner, fid, "x", "The author's answer to the private note.")

	page := h.serve("GET", "/reports/x", h.withSID(w.reader))
	m := regexp.MustCompile(`href="(/reports/x/comments/\d+)"`).FindStringSubmatch(page.Body)
	if m == nil {
		t.Fatalf("the report page has no continue-this-thread link after a chain of %d levels", len(chain))
	}
	w.branch = m[1]
	return w
}

type lookState struct {
	name     string
	w        *lookWorld
	sid      string
	path     string
	refuse   bool // POST an invalid upload from the /admin form in the browser and measure the answer
	scripts  int  // <script> tags the page owes: 1 where a thread is drawn, else 0
	capped   bool // the page draws a comment at the depth cap
	shots    bool // owner screens, held to the signal-colour assay
	forced   bool // re-measured with hover and focus forced on every control
	adminNav bool // the page is an admin page, so it draws the tab strip, and no other page does
	avatars  bool // the page draws avatars whose image is missing, which are judged by their pixels
}

const refuseUpload = `(() => { const f = document.querySelector('form[action="/admin/reports"]'); f.noValidate = true;
  f.querySelector('[name=title]').value = 'T'; f.querySelector('[name=slug]').value = 'Bad Slug!'; f.submit(); })()`

// roleSeen lists every role the probe judges. A role that no pass of the run met is
// a role nothing measured.
var roleSeen = []string{"danger confirm in .remove", "danger confirm in .block", "danger delete", "accent sign in",
	"accent post comment", "accent post reply", "accent send feedback", "accent send reply", "accent upload",
	"danger summary of .remove", "danger summary of .block", "danger summary of .delete",
	"accent page-head action", "neutral page-head action", "current admin nav item",
	"sign-in prompt in the band", "sign-in prompt in the comments", "sign-in prompt in the feedback sheet"}

// captureTop is the page-top, in CSS px, under which every control kind must first be
// drawn on every screen as it loads (every details closed), at 375 and 1280 px. The
// engine's screen check photographs 4000 px of the page from the top, so a control
// first drawn lower is never judged; the margin below 4000 is for its 390 px phones,
// which lay out as wide as 375 but measure vw units at 390.
const captureTop = 3900

// coverageKinds are the kinds of control the screen check has to be able to see, by
// the selector that finds the first drawn one of each on a page.
var coverageKinds = map[string]string{
	"report frame":             "iframe.report-frame",
	"preview frame":            "main[data-hband-admin] > iframe",
	"vote form":                ".votes > form button", // the form itself is display: contents, so it has no box of its own
	"feedback composer":        ".feedback form textarea",
	"comment composer":         ".comments > form textarea",
	"reply summary":            "details.reply > summary",
	"remove summary":           "details.remove > summary",
	"block summary":            "details.block > summary",
	"delete summary":           "details.delete > summary",
	"unblock button":           "form[action$='/unblock'] button",
	"page-head primary action": ".page-head .primary",
	"admin tab strip":          "nav.admin-nav",
	"report table":             ".ledger table",
	"upload form":              "form[action='/admin/reports']",
}

// coverageExempt are the (state, kind) pairs that may be first drawn below captureTop:
// the owner's admin report of the seeded report holds a thread of fourteen comments
// to moderate, and the Preview frame and the Replace form come after it. The same
// upload form is judged on /admin, and a report frame on the reader's pages.
var coverageExempt = map[string]bool{
	"owner admin report | preview frame": true,
	"owner admin report | upload form":   true,
}

type probeResult struct {
	Violations []string       `json:"violations"`
	Seen       map[string]int `json:"seen"`
	Stats      map[string]any `json:"stats"`
}

type lookBrowser struct {
	t    *testing.T
	tab  *headless.Tab
	js   string
	bare map[string]map[string]map[string]string // scheme: kind: property: value
	tok  map[string][2]string
}

func (b *lookBrowser) eval(call string, args any, out any) {
	b.t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		b.t.Fatal(err)
	}
	b.tab.Eval(b.js+"."+call+"("+string(raw)+")", out)
}

func (b *lookBrowser) setScheme(dark bool) {
	v := "light"
	if dark {
		v = "dark"
	}
	b.tab.Call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-color-scheme", "value": v}}})
}

func (b *lookBrowser) setViewer(h *harness, sid string) {
	b.tab.Call("Network.clearBrowserCookies", nil)
	if sid != "" {
		b.tab.Call("Network.setCookie", map[string]any{"name": h.sidName(), "value": sid, "url": h.srv.URL})
	}
}

// visit opens a state as a new document: through about:blank, so that a fragment
// like #feedback-sent is a navigation that fires a load event and not a jump.
func (b *lookBrowser) visit(st lookState) {
	b.t.Helper()
	b.setViewer(st.w.h, st.sid)
	b.tab.Navigate("about:blank")
	if st.refuse {
		b.tab.Navigate(st.w.h.srv.URL + "/admin")
		b.tab.Submit(refuseUpload)
		var got bool
		b.tab.Eval(`document.querySelector('p.error[role=alert]') !== null`, &got)
		if !got {
			b.t.Fatalf("%s: the refused upload was not answered with the page's p.error", st.name)
		}
		return
	}
	b.tab.Navigate(st.w.h.srv.URL + st.path)
}

func (b *lookBrowser) tokens(dark bool) map[string]string {
	i := 0
	if dark {
		i = 1
	}
	rgb := func(name string) string {
		r, g, bl := hexRGB(b.tok[name][i])
		return fmt.Sprintf("rgb(%d, %d, %d)", r, g, bl)
	}
	return map[string]string{"danger": rgb("critical"), "onDanger": rgb("on-critical"), "accent": rgb("action"), "onAccent": rgb("on-action"),
		"surface2": rgb("sunken"), "text": rgb("ink"), "anchor": rgb("anchor")}
}

func (b *lookBrowser) args(st lookState, dark bool, width int, mobile bool) map[string]any {
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	return map[string]any{"scripts": st.scripts, "width": width, "mobile": mobile, "bare": b.bare[scheme], "tokens": b.tokens(dark),
		"cap": threadDepthCap, "minBody": 240, "adminNav": st.adminNav, "kinds": coverageKinds}
}

func (b *lookBrowser) measure(st lookState, dark bool, width int, mobile bool) probeResult {
	b.t.Helper()
	var res probeResult
	b.eval("look", b.args(st, dark, width, mobile), &res)
	return res
}

// forcedPass re-measures contrast with :hover, then :focus-visible, forced on every
// control, which no seeded page ever draws on its own.
func (b *lookBrowser) forcedPass(st lookState, dark bool, width int, mobile bool) (violations []string) {
	b.t.Helper()
	var doc struct {
		Root struct {
			NodeID int `json:"nodeId"`
		} `json:"root"`
	}
	if err := json.Unmarshal(b.tab.Call("DOM.getDocument", map[string]any{"depth": 0}), &doc); err != nil {
		b.t.Fatal(err)
	}
	var q struct {
		NodeIDs []int `json:"nodeIds"`
	}
	raw := b.tab.Call("DOM.querySelectorAll", map[string]any{"nodeId": doc.Root.NodeID, "selector": "a[href], button, summary, input, select, textarea, tbody tr"})
	if err := json.Unmarshal(raw, &q); err != nil {
		b.t.Fatal(err)
	}
	if len(q.NodeIDs) == 0 {
		b.t.Fatalf("%s: no controls to force a state on", st.name)
	}
	for _, state := range []string{"hover", "focus-visible"} {
		for _, id := range q.NodeIDs {
			b.tab.Call("CSS.forcePseudoState", map[string]any{"nodeId": id, "forcedPseudoClasses": []string{state}})
		}
		args := b.args(st, dark, width, mobile)
		args["only"], args["focus"] = "contrast", state == "focus-visible"
		var res probeResult
		b.eval("look", args, &res)
		for _, v := range res.Violations {
			violations = append(violations, "forced "+state+": "+v)
		}
		for _, id := range q.NodeIDs {
			b.tab.Call("CSS.forcePseudoState", map[string]any{"nodeId": id, "forcedPseudoClasses": []string{}})
		}
	}
	return violations
}

// dump writes the page as a PNG under dir/look, for a person to look at, cut off
// at 6000 px tall. Its caller calls it only when HBAND_TEST_ARTIFACTS is set (the
// one test setting the headless package already reads for its screenshots). The
// test judges nothing from it.
func (b *lookBrowser) dump(dir, state, viewport, scheme string, width int) {
	b.t.Helper()
	var h float64
	b.tab.Eval(`Math.min(document.documentElement.scrollHeight, 6000)`, &h)
	raw := b.tab.Call("Page.captureScreenshot", map[string]any{"format": "png", "captureBeyondViewport": true,
		"clip": map[string]any{"x": 0, "y": 0, "width": width, "height": h, "scale": 1}})
	var res struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		b.t.Fatal(err)
	}
	png, err := base64.StdEncoding.DecodeString(res.Data)
	if err != nil {
		b.t.Fatal(err)
	}
	name := regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(state+" "+viewport+" "+scheme), "-")
	if err := os.MkdirAll(filepath.Join(dir, "look"), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "look", name+".png"), png, 0o644); err != nil {
		b.t.Fatal(err)
	}
}

// avatarSample is what one drawn avatar's circle holds: how many of the pixels well
// inside it are not the colour wanted there, out of how many were looked at.
type avatarSample struct {
	Kind          string
	Broken        bool
	Pending       bool
	X, Y          float64
	Off, Total    int
	FirstOffColor string
}

// avatarsPerKind is how many avatars of each kind (header, byline, meta, heading) are
// looked at on a page: each is scrolled into view and photographed on its own.
const avatarsPerKind = 2

// avatarSamples counts, for the first few avatars of each kind on the page, the
// pixels inside the circle (2.5 CSS px in from the edge, so the ring and the
// anti-aliased rim are left out) that are not want, within 2 per channel. Each one
// is scrolled to the middle of the viewport and photographed there, so its box and
// the picture come from the same layout: a whole-page capture drops the scrollbar
// and moves a centred column under the box that was measured.
func (b *lookBrowser) avatarSamples(want [3]int) []avatarSample {
	b.t.Helper()
	var found struct {
		List []struct {
			I       int
			Kind    string
			Broken  bool
			Pending bool
		} `json:"list"`
	}
	b.tab.Eval(b.js+".avatars("+strconv.Itoa(avatarsPerKind)+")", &found)
	var out []avatarSample
	for _, a := range found.List {
		var box struct{ X, Y, W, H, IW float64 }
		b.tab.Eval(b.js+".avatarBox("+strconv.Itoa(a.I)+")", &box)
		img := shoot(b.t, b.tab)
		// The picture is in device pixels: a mobile viewport has a device scale of its own.
		scale := float64(img.Bounds().Dx()) / box.IW
		s := avatarSample{Kind: a.Kind, Broken: a.Broken, Pending: a.Pending, X: box.X, Y: box.Y}
		cx, cy, rad := (box.X+box.W/2)*scale, (box.Y+box.H/2)*scale, (math.Min(box.W, box.H)/2-2.5)*scale
		for py := int(math.Floor(cy - rad)); py <= int(math.Ceil(cy+rad)); py++ {
			for px := int(math.Floor(cx - rad)); px <= int(math.Ceil(cx+rad)); px++ {
				dx, dy := float64(px)+0.5-cx, float64(py)+0.5-cy
				if dx*dx+dy*dy > rad*rad {
					continue
				}
				r, g, bl, _ := img.At(px, py).RGBA()
				got := [3]int{int(r >> 8), int(g >> 8), int(bl >> 8)}
				s.Total++
				if !within(got, want, 2) {
					if s.Off == 0 {
						s.FirstOffColor = hexOf(got)
					}
					s.Off++
				}
			}
		}
		out = append(out, s)
	}
	b.tab.Eval(`window.scrollTo(0, 0)`, nil)
	return out
}

// avatarPass judges the avatars of the page in front of it. A missing or refused
// image is a plain --sunken circle with its ring (the look's Avatar component):
// no pixel inside the circle may be anything else, which is what a broken-image
// glyph would be. It returns what is wrong, and how many avatars of each kind it
// looked at.
func (b *lookBrowser) avatarPass(dark bool) (problems []string, kinds map[string]int) {
	b.t.Helper()
	i := 0
	if dark {
		i = 1
	}
	r, g, bl := hexRGB(b.tok["sunken"][i])
	kinds = map[string]int{}
	samples := b.avatarSamples([3]int{r, g, bl})
	if len(samples) == 0 {
		return []string{"avatars: no avatar was drawn on a page that should draw some, so nothing was measured"}, kinds
	}
	for _, s := range samples {
		switch {
		case s.Pending:
			problems = append(problems, fmt.Sprintf("avatars: the %s avatar at %.0f,%.0f is still loading: its state is not settled", s.Kind, s.X, s.Y))
		case !s.Broken:
			problems = append(problems, fmt.Sprintf("avatars: the %s avatar at %.0f,%.0f loaded, but the seed points every avatar at a 404", s.Kind, s.X, s.Y))
		case s.Off > 0:
			problems = append(problems, fmt.Sprintf("avatars: %d of %d pixels inside the %s avatar at %.0f,%.0f are not the %s fill (first %s): a broken-image glyph shows", s.Off, s.Total, s.Kind, s.X, s.Y, hexOf([3]int{r, g, bl}), s.FirstOffColor))
		}
		kinds[s.Kind]++
	}
	return problems, kinds
}

// shoot is a screenshot of the viewport.
func shoot(t *testing.T, tab *headless.Tab) image.Image {
	t.Helper()
	var res struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(tab.Call("Page.captureScreenshot", map[string]any{"format": "png"}), &res); err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(res.Data)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	return img
}

func newLookBrowser(t *testing.T) *lookBrowser {
	t.Helper()
	tab := headless.Open(t)
	src, err := lookFS.ReadFile("testdata/look/probe.js")
	if err != nil {
		t.Fatal(err)
	}
	css, err := staticFS.ReadFile("static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	b := &lookBrowser{t: t, tab: tab, js: strings.TrimSpace(string(src)), tok: tokenTable(string(css)), bare: map[string]map[string]map[string]string{}}
	tab.Call("DOM.enable", nil)
	tab.Call("CSS.enable", nil)

	// The browser's own look, read once per scheme from a page with no stylesheet.
	html, _ := lookFS.ReadFile("testdata/look/bare.html")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(html)
	}))
	t.Cleanup(srv.Close)
	for _, dark := range []bool{false, true} {
		b.setScheme(dark)
		tab.Navigate("about:blank")
		tab.Navigate(srv.URL)
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		var bare map[string]map[string]string
		tab.Eval(b.js+".bare()", &bare)
		if len(bare) < 11 {
			t.Fatalf("read the bare look of %d kinds of element, want 11", len(bare))
		}
		b.bare[scheme] = bare
	}
	return b
}

func TestEveryScreenIsDesigned(t *testing.T) {
	w := seedLook(t)
	empty := newHarness(t, false)
	emptyOwner := empty.mint(testOwnerID, "the-owner")
	we := &lookWorld{h: empty, owner: emptyOwner}

	// The store closed: / and /reports answer 503 'Reports cannot be shown right now',
	// the panel the redraw restyles and no other state draws (the technique of
	// TestReaderStoreDown).
	down := newHarness(t, false)
	down.mustUpload(down.mint(testOwnerID, "the-owner"), "up", "Up", "published", reportHTML(300, "up"))
	if res := down.serve("GET", "/"); res.Status != 200 {
		t.Fatalf("control: GET / = %d before the store is closed", res.Status)
	}
	down.store.Close()
	wd := &lookWorld{h: down}

	// One report whose title is a single 60-character word and whose slug is the longest
	// upload accepts, 80 lower-case letters with no hyphen (a hyphen would give the
	// browser a place to break and hide an overflow), seen by the owner.
	long := newHarness(t, false)
	wl := &lookWorld{h: long, owner: long.mint(testOwnerID, "the-owner"), slug: strings.Repeat("abcdefghij", 8)}
	long.mustUpload(wl.owner, wl.slug, strings.Repeat("abcdefghij", 6), "published", reportHTML(300, "long"))
	b := newLookBrowser(t)
	tab := b.tab

	states := []lookState{
		// The reading screen draws no thread as it loads: the comments and the feedback are
		// pop-ups, so each is measured open, reached by the fragment that names it (thread.js
		// opens the pop-up that holds it), for each viewer. The loaded states draw none, so
		// they are not capped; the states that open the comments are.
		{name: "anonymous home", w: w, path: "/", scripts: 1},
		{name: "anonymous report", w: w, path: "/reports/x", scripts: 1},
		{name: "anonymous report comments", w: w, path: "/reports/x#comments", scripts: 1, capped: true},
		{name: "anonymous report feedback", w: w, path: "/reports/x#feedback", scripts: 1},
		{name: "anonymous all reports", w: w, path: "/reports"},
		{name: "anonymous branch", w: w, path: w.branch, scripts: 1, capped: true},
		{name: "reader home", w: w, sid: w.reader, path: "/", scripts: 1},
		{name: "reader home comments", w: w, sid: w.reader, path: "/#comments", scripts: 1, capped: true},
		{name: "reader report", w: w, sid: w.reader, path: "/reports/x", scripts: 1, forced: true, avatars: true},
		{name: "reader report comments", w: w, sid: w.reader, path: "/reports/x#comments", scripts: 1, capped: true, forced: true},
		{name: "reader report at the depth cap", w: w, sid: w.reader, path: "/reports/x#comment-" + strconv.FormatInt(w.capID, 10), scripts: 1, capped: true},
		{name: "reader report feedback", w: w, sid: w.reader, path: "/reports/x#feedback", scripts: 1},
		{name: "reader report after sending feedback", w: w, sid: w.reader, path: "/reports/x#feedback-sent", scripts: 1},
		{name: "reader all reports", w: w, sid: w.reader, path: "/reports"},
		{name: "reader branch", w: w, sid: w.reader, path: w.branch, scripts: 1, capped: true, forced: true},
		{name: "reader at the admin door", w: w, sid: w.reader, path: "/admin"},
		{name: "owner report", w: w, sid: w.owner, path: "/reports/x", scripts: 1, shots: true, forced: true},
		{name: "owner report comments", w: w, sid: w.owner, path: "/reports/x#comments", scripts: 1, capped: true, shots: true, forced: true},
		{name: "owner report feedback", w: w, sid: w.owner, path: "/reports/x#feedback", scripts: 1},
		{name: "owner admin", w: w, sid: w.owner, path: "/admin", shots: true, forced: true, adminNav: true},
		{name: "owner admin after a refused upload", w: w, sid: w.owner, refuse: true, shots: true, adminNav: true},
		{name: "owner admin report", w: w, sid: w.owner, path: "/admin/reports/x", shots: true, forced: true, adminNav: true, avatars: true},
		{name: "owner admin report of a draft", w: w, sid: w.owner, path: "/admin/reports/draft", shots: true, adminNav: true},
		{name: "owner blocked users", w: w, sid: w.owner, path: "/admin/blocked", shots: true, forced: true, adminNav: true, avatars: true},
		{name: "owner empty home", w: we, sid: we.owner, path: "/"},
		{name: "owner empty all reports", w: we, sid: we.owner, path: "/reports"},
		{name: "owner empty admin", w: we, sid: we.owner, path: "/admin", adminNav: true},
		{name: "owner empty blocked users", w: we, sid: we.owner, path: "/admin/blocked", adminNav: true},
		{name: "owner branch", w: w, sid: w.owner, path: w.branch, scripts: 1, capped: true},
		{name: "reports unavailable: home", w: wd, path: "/"},
		{name: "reports unavailable: all reports", w: wd, path: "/reports"},
		{name: "long title: report", w: wl, sid: wl.owner, path: "/reports/" + wl.slug, scripts: 1},		{name: "long title: all reports", w: wl, sid: wl.owner, path: "/reports"},
		{name: "long title: admin", w: wl, sid: wl.owner, path: "/admin", adminNav: true},
		{name: "long title: admin report", w: wl, sid: wl.owner, path: "/admin/reports/" + wl.slug, adminNav: true},
	}
	type vp struct {
		name   string
		w, h   int
		mobile bool
	}
	viewports := []vp{{"desktop 1280", 1280, 900, false}, {"phone 375", 375, 812, true}}

	seen := map[string]int{}
	avatarSeen := map[string]int{}
	minText, texts, controls := 99.0, 0, 0
	htmlBg := map[string][2]string{}
	kindSeen := map[string]int{}
	heights := map[string]float64{}
	var problems []string
	note := func(st lookState, v vp, scheme, pass string, lines []string) {
		for _, l := range lines {
			problems = append(problems, fmt.Sprintf("%s | %s | %s | %s: %s", st.name, v.name, scheme, pass, l))
		}
	}
	record := func(st lookState, v vp, scheme string, dark bool, pass string, res probeResult) {
		note(st, v, scheme, pass, res.Violations)
		for role, n := range res.Seen {
			seen[role] += n
		}
		if m, ok := res.Stats["minText"].(float64); ok && m < minText {
			minText = m
		}
		if n, ok := res.Stats["texts"].(float64); ok {
			texts += int(n)
		}
		if n, ok := res.Stats["controls"].(float64); ok {
			controls += int(n)
		}
		if tops, ok := res.Stats["tops"].(map[string]any); ok && pass == "closed" && (v.w == 375 || v.w == 1280) {
			// What the engine's screen check can see as the page loads: every kind of
			// control first drawn above captureTop, on every state that draws it.
			for kind, raw := range tops {
				top, _ := raw.(float64)
				kindSeen[kind]++
				if top > captureTop && !coverageExempt[st.name+" | "+kind] {
					note(st, v, scheme, pass, []string{fmt.Sprintf("coverage: the first %s is drawn at %.0f px, below the %d px the screen check photographs", kind, top, captureTop)})
				}
			}
			if h, _ := res.Stats["height"].(float64); h > heights[st.name+" | "+v.name] {
				heights[st.name+" | "+v.name] = h
			}
		}
		if pass == "closed" {
			key := st.name + " | " + v.name
			bgs := htmlBg[key]
			i := 0
			if dark {
				i = 1
			}
			bgs[i], _ = res.Stats["htmlBg"].(string)
			htmlBg[key] = bgs
			if st.capped && v.mobile {
				if n, _ := res.Stats["atCap"].(float64); n < 1 {
					note(st, v, scheme, pass, []string{"thread-width: no comment body at depth " + strconv.Itoa(threadDepthCap) + " on the page, so the width check measured nothing"})
				}
			}
		}
	}

	for _, v := range viewports {
		tab.Viewport(v.w, v.h, v.mobile)
		for _, dark := range []bool{false, true} {
			b.setScheme(dark)
			scheme := "light"
			if dark {
				scheme = "dark"
			}
			for _, st := range states {
				b.visit(st)
				record(st, v, scheme, dark, "closed", b.measure(st, dark, v.w, v.mobile))
				if st.avatars {
					lines, kinds := b.avatarPass(dark)
					note(st, v, scheme, "avatars", lines)
					for kind, n := range kinds {
						avatarSeen[kind] += n
					}
				}
				var details float64
				tab.Eval(`document.querySelectorAll('details').length`, &details)
				if details > 0 {
					tab.Eval(`document.querySelectorAll('details').forEach((d) => { d.open = true; })`, nil)
					record(st, v, scheme, dark, "details open", b.measure(st, dark, v.w, v.mobile))
				}
				if dir := os.Getenv("HBAND_TEST_ARTIFACTS"); dir != "" {
					b.dump(dir, st.name, v.name, scheme, v.w)
				}
				if !v.mobile && st.forced {
					note(st, v, scheme, "forced", b.forcedPass(st, dark, v.w, v.mobile))
				}
				if !v.mobile && st.shots {
					img := shoot(t, tab)
					for _, sig := range []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}} {
						if n := headless.Count(img, sig, 8); n != 0 {
							note(st, v, scheme, "screenshot", []string{fmt.Sprintf("signal-colour: %d pixels within 8 of %v", n, sig)})
						}
					}
				}
			}
		}
	}

	// The thread at the depth cap on the narrowest phone the design names: 360 px.
	tab.Viewport(360, 800, true)
	b.setScheme(false)
	for _, dark := range []bool{false, true} {
		b.setScheme(dark)
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		for _, st := range states {
			// The two admin states whose slug is 80 unbroken characters are judged at 360 as well.
			admin360 := strings.HasPrefix(st.name, "long title: admin")
			if admin360 || st.capped && st.sid != w.owner && (strings.Contains(st.name, "branch") || st.name == "reader report comments" || st.name == "reader report at the depth cap") {
				b.visit(st)
				v := vp{"phone 360", 360, 800, true}
				record(st, v, scheme, dark, "closed", b.measure(st, dark, 360, true))
				tab.Eval(`document.querySelectorAll('details').forEach((d) => { d.open = true; })`, nil)
				record(st, v, scheme, dark, "details open", b.measure(st, dark, 360, true))
			}
		}
	}

	// (e) the scheme switch took effect: the page background differs between schemes.
	for key, bgs := range htmlBg {
		if bgs[0] == "" || bgs[1] == "" || bgs[0] == bgs[1] {
			problems = append(problems, fmt.Sprintf("%s: html background is %q in light and %q in dark: the scheme did not switch", key, bgs[0], bgs[1]))
		}
	}
	for kind := range coverageKinds {
		if kindSeen[kind] == 0 {
			problems = append(problems, "coverage: no state draws a "+kind+", so nothing proves it is within the screen check's picture")
		}
	}
	// The reader's pages hold their bottom, thread and all, inside the same picture: no
	// section gap of the phone layout may push them past it.
	for _, name := range []string{"anonymous home", "anonymous report", "reader home", "reader report", "reader report after sending feedback", "owner report"} {
		h := heights[name+" | phone 375"]
		if h == 0 {
			problems = append(problems, "coverage: "+name+" was not measured at 375, so its height is not held")
		} else if h > captureTop {
			problems = append(problems, fmt.Sprintf("coverage: %s is %.0f px tall at 375 as it loads, past the %d px the screen check photographs", name, h, captureTop))
		}
	}
	var tall []string
	for key, h := range heights {
		if strings.HasSuffix(key, "phone 375") && h > 3000 {
			tall = append(tall, fmt.Sprintf("%s %.0f", key, h))
		}
	}
	sort.Strings(tall)
	t.Logf("page heights over 3000 px as loaded: %v", tall)
	for _, role := range roleSeen {
		if seen[role] == 0 {
			problems = append(problems, "role never measured on any screen: "+role)
		}
	}
	// An avatar in the header, in a comment byline, in the author byline under the
	// title and in a Blocked users heading was each looked at, or the pixel check
	// judged nothing of that kind.
	for _, kind := range []string{"header", "byline", "meta", "heading"} {
		if avatarSeen[kind] == 0 {
			problems = append(problems, "avatar never measured in the "+kind+" of any screen")
		}
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		shown := problems
		if len(shown) > 60 {
			shown = shown[:60]
		}
		t.Errorf("%d problems with the look of the screens:\n%s", len(problems), strings.Join(shown, "\n"))
	}
	t.Logf("%d states x 2 widths x 2 schemes measured; %d texts (lowest %.2f:1) and %d controls judged; roles seen %v", len(states), texts, minText, controls, seen)
}

// The measurement has to be able to fail. The stylesheet before this slice drew
// every control and link as the browser does and scrolled /admin/reports/<slug>
// sideways at 375 px; run the same probe on it and it must say so.
func TestLookProbeSeesTheStylesheetBeforeTheDesign(t *testing.T) {
	old, err := lookFS.ReadFile("testdata/look/site.before.css")
	if err != nil {
		t.Fatal(err)
	}
	w := seedLook(t)
	h := w.h
	inner := h.current()
	h.mu.Lock()
	h.handler = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/static/site.css" {
			rw.Header().Set("Content-Type", "text/css; charset=utf-8")
			rw.Write(old)
			return
		}
		inner.ServeHTTP(rw, r)
	})
	h.mu.Unlock()
	b := newLookBrowser(t)

	codes := func(res probeResult) map[string]bool {
		m := map[string]bool{}
		for _, v := range res.Violations {
			m[strings.SplitN(v, ":", 2)[0]] = true
		}
		return m
	}
	b.tab.Viewport(1280, 900, false)
	b.setScheme(false)
	got := map[string]bool{}
	for _, st := range []lookState{
		{name: "reader report comments", w: w, sid: w.reader, path: "/reports/x#comments", scripts: 1},
		{name: "owner admin", w: w, sid: w.owner, path: "/admin", adminNav: true},
	} {
		b.visit(st)
		var details float64
		b.tab.Eval(`document.querySelectorAll('details').forEach((d) => { d.open = true; }); document.querySelectorAll('details').length`, &details)
		for c := range codes(b.measure(st, false, 1280, false)) {
			got[c] = true
		}
	}
	for _, want := range []string{"default-link", "default-button", "default-textarea", "default-th", "default-td", "default-text", "default-select"} {
		if !got[want] {
			t.Errorf("the stylesheet before the design is not flagged %q: the default-look check cannot fail (flagged: %v)", want, got)
		}
	}

	// At 375 px the old /admin/reports/<slug> overflows, and the measurement says so
	// against the width asked for, not against the widened layout viewport.
	b.tab.Viewport(375, 812, true)
	st := lookState{name: "owner admin report", w: w, sid: w.owner, path: "/admin/reports/x"}
	b.visit(st)
	res := b.measure(st, false, 375, true)
	sw, _ := res.Stats["scrollWidth"].(float64)
	iw, _ := res.Stats["innerWidth"].(float64)
	t.Logf("the stylesheet before the design at 375 px: scrollWidth %v, innerWidth %v", sw, iw)
	if sw <= 375 || !codes(res)["fit"] {
		t.Errorf("the old /admin/reports/x at 375 px reads scrollWidth %v and flags %v: the fit check cannot fail", sw, codes(res))
	}
}

// serveStylesheet makes the harness answer /static/site.css with css, in place of the
// real file, so a probe can be run on a stylesheet with a rule taken out.
func serveStylesheet(h *harness, css []byte) {
	inner := h.current()
	h.mu.Lock()
	h.handler = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/static/site.css" {
			rw.Header().Set("Content-Type", "text/css; charset=utf-8")
			rw.Write(css)
			return
		}
		inner.ServeHTTP(rw, r)
	})
	h.mu.Unlock()
}

// The measurements this slice added have to be able to fail. Each case serves the
// stylesheet with one rule the design forbids put on the end and the probe has to name
// it: a header drawn over the heading below it, a rail drawn over the report frame, a
// comment body drawn over the Reply summary below it, the list of own letters drawn
// over the note that was sent, a box that clips or scrolls what does not fit (a
// clipped cell, a scrolling rail, overflow: overlay), and a band that sticks or is
// fixed to the top.
func TestLookProbeSeesWhatTheDesignForbids(t *testing.T) {
	css, err := staticFS.ReadFile("static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	w := seedLook(t)
	b := newLookBrowser(t)
	b.tab.Call("Network.enable", nil)
	b.tab.Call("Network.setCacheDisabled", map[string]any{"cacheDisabled": true})
	adminReport := lookState{name: "owner admin report", w: w, sid: w.owner, path: "/admin/reports/x", adminNav: true}
	report := lookState{name: "reader report", w: w, sid: w.reader, path: "/reports/x", scripts: 1}
	comments := lookState{name: "reader report comments", w: w, sid: w.reader, path: "/reports/x#comments", scripts: 1}
	sent := lookState{name: "reader report after sending feedback", w: w, sid: w.reader, path: "/reports/x#feedback-sent", scripts: 1}
	admin := lookState{name: "owner admin", w: w, sid: w.owner, path: "/admin", adminNav: true}
	cases := []struct {
		name, extra, want, contains string
		st                          lookState
	}{
		{"a header over the heading below it", ".site-header { position: relative; z-index: 1; margin-bottom: -3rem; }", "overlap", "", adminReport},
		// The band under the frame pulled up over its bottom edge: only the check of the
		// frame against the rail's boxes sees it, because the buttons it covers are at the
		// frame's edge, away from its centre and corners.
		{"the band pulled up over the report frame", ".rail { position: relative; margin-top: -6rem; }", "overlap", "is covered by the rail", report},
		{"a body over the Reply summary below it (a closed details, inside the open comments pop-up)", ".comment > .body { position: relative; margin-bottom: -2rem; }", "overlap", "summary \"Reply\"", comments},
		{"the list of own letters over the note that was sent (a hidden-attribute element the fragment shows, inside the open feedback pop-up)", ".own-feedback { position: relative; margin-top: -4rem; }", "overlap", "p#feedback-sent", sent},
		{"a box that clips", ".ledger td { overflow: hidden; white-space: nowrap; }", "overflow", "", admin},
		{"a box that scrolls through its height", ".rail { overflow-y: auto; max-height: 20rem; }", "overflow", "", report},
		{"overflow: overlay", ".ledger td { overflow: overlay; }", "overflow", "", admin},
		{"a sticky band", ".site-header { position: sticky; top: 0; }", "position", "", report},
		{"a fixed band", ".admin-nav { position: fixed; top: 0; }", "position", "", admin},
		// The exemption is for the open pop-up itself and nothing inside it.
		{"a fixed heading inside the open comments pop-up", ".comments .pop-head > h2 { position: fixed; }", "position", "", comments},
		{"a box that scrolls sideways inside the open comments pop-up", ".comments .pop-head { overflow-x: auto; }", "overflow", "", comments},
	}
	b.tab.Viewport(1280, 900, false)
	b.setScheme(false)
	for _, c := range cases {
		serveStylesheet(w.h, append(append([]byte(nil), css...), []byte("\n"+c.extra+"\n")...))
		b.visit(c.st)
		res := b.measure(c.st, false, 1280, false)
		var codes []string
		hit := false
		for _, v := range res.Violations {
			code, _, _ := strings.Cut(v, ":")
			codes = append(codes, code)
			hit = hit || code == c.want && strings.Contains(v, c.contains)
		}
		t.Logf("%s: the probe says %v", c.name, codes)
		if !hit {
			t.Errorf("%s (%s): the probe does not say %q about %q: the check cannot fail", c.name, c.extra, c.want, c.contains)
		}
	}

	// The stylesheet as shipped says none of it, and a clipped .body is not one of them.
	serveStylesheet(w.h, css)
	for _, st := range []lookState{adminReport, report, comments, sent, admin} {
		b.visit(st)
		for _, v := range b.measure(st, false, 1280, false).Violations {
			if code, _, _ := strings.Cut(v, ":"); code == "overlap" || code == "overflow" || code == "position" {
				t.Errorf("%s: the shipped stylesheet is flagged: %s", st.name, v)
			}
		}
	}
}

// The avatar check has to be able to fail. A missing avatar image is drawn by Chrome
// as a broken-image glyph, and the stylesheet covers it with the plain --sunken
// circle of the look (.avatar::after). Take that rule out and the pixel check must
// find the glyph in a header avatar, a byline avatar and a Blocked users heading.
func TestAvatarProbeSeesABrokenImageGlyph(t *testing.T) {
	css, err := staticFS.ReadFile("static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	rule := regexp.MustCompile(`(?m)^\.avatar::after \{[^}]*\}\r?\n`)
	if !rule.Match(css) {
		t.Fatal("site.css has no .avatar::after rule to take out: the cover of a missing avatar image is not where this test looks")
	}
	w := seedLook(t)
	serveStylesheet(w.h, rule.ReplaceAll(css, nil))
	b := newLookBrowser(t)
	b.tab.Viewport(1280, 900, false)
	for _, dark := range []bool{false, true} {
		b.setScheme(dark)
		for _, st := range []lookState{
			{name: "reader report", w: w, sid: w.reader, path: "/reports/x"},
			{name: "owner blocked users", w: w, sid: w.owner, path: "/admin/blocked"},
		} {
			b.visit(st)
			problems, kinds := b.avatarPass(dark)
			t.Logf("without .avatar::after, dark=%v, %s: avatars looked at %v, %d problems", dark, st.name, kinds, len(problems))
			if len(problems) == 0 {
				t.Errorf("%s (dark %v): the stylesheet without the avatar cover is not flagged: the avatar check cannot fail", st.name, dark)
			}
			for _, p := range problems {
				if !strings.Contains(p, "glyph shows") {
					t.Errorf("%s (dark %v): flagged for something other than the glyph: %s", st.name, dark, p)
				}
			}
		}
	}
}

// The cover over a missing avatar image must not hide an image that loaded: Chrome
// draws ::after on an img only while its image is broken. A real photo, served from
// the site's own origin, is the one thing in the header's circle.
func TestALoadedAvatarIsLeftAlone(t *testing.T) {
	h := newHarness(t, false)
	const photo = "/static/test-avatar-photo.png"
	want := color.RGBA{200, 60, 140, 255}
	im := image.NewRGBA(image.Rect(0, 0, 48, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 48; x++ {
			im.Set(x, y, want)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	sid := h.mintUser(store.User{GitHubID: 5, Login: "viewer", AvatarURL: photo})
	inner := h.current()
	h.mu.Lock()
	h.handler = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == photo {
			rw.Header().Set("Content-Type", "image/png")
			rw.Write(buf.Bytes())
			return
		}
		inner.ServeHTTP(rw, r)
	})
	h.mu.Unlock()
	b := newLookBrowser(t)
	b.tab.Viewport(1280, 900, false)
	for _, dark := range []bool{false, true} {
		b.setScheme(dark)
		b.visit(lookState{name: "all reports with a photo", w: &lookWorld{h: h}, sid: sid, path: "/reports"})
		samples := b.avatarSamples([3]int{int(want.R), int(want.G), int(want.B)})
		if len(samples) == 0 {
			t.Fatalf("dark %v: no avatar was drawn in the header", dark)
		}
		for _, s := range samples {
			if s.Broken || s.Pending || s.Off != 0 || s.Total == 0 {
				t.Errorf("dark %v: the %s avatar is broken %v, pending %v, and %d of %d pixels are not the photo (first %s): the cover hides a loaded image", dark, s.Kind, s.Broken, s.Pending, s.Off, s.Total, s.FirstOffColor)
			}
		}
	}
}
