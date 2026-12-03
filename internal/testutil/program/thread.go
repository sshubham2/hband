package program

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/sshubham2/hband/internal/testutil/fakegithub"
)

// Thread is the look's nine-level thread (the signed-in look of the E-004 line 2
// check, which the retired run_finish_e004_2.py seeded first), posted through the real
// handlers. internal/testutil/seeded serves it for a look.
type Thread struct {
	Slug     string
	IDs      [9]string // the id of the comment at each level, level 1 first
	Branch   string    // /reports/<slug>/comments/<id of level 5>
	Landings [9]string // the URL each post landed on
	Owner    *Visitor
	Who      *Visitor // the account whose login is 39 characters long
	Reader   *Visitor
}

var landedRE = regexp.MustCompile(`#comment-(\d+)$`)

// DeepThread publishes the report 'e004-look' and posts a chain of nine
// comments: the owner at level 5 (the Author badge), a 39-character login with
// an unbroken 120-character body at levels 4 and 9, and a plain reader
// elsewhere. Level 9 is the cut comment of the branch page rooted at level 5.
func DeepThread(t T, p *Program) Thread {
	t.Helper()
	th := Thread{Slug: "e004-look"}
	th.Owner = p.Owner(t)
	th.Owner.Publish(t, th.Slug, "Look Notes", lookNotesHTML())
	longLogin := strings.Repeat("w", 39) // the most GitHub allows, with no hyphen to break at and the widest letter
	// ported:RE-108
	if len(longLogin) != 39 {
		t.Fatalf("the long login is %d characters, not 39", len(longLogin))
	}
	th.Who = p.SignIn(t, fakegithub.User{ID: 8801, Login: longLogin})
	th.Reader = p.SignIn(t, fakegithub.User{ID: 8802, Login: "plain-reader"})
	parent := ""
	for level := 1; level <= 9; level++ {
		poster := th.Reader
		switch {
		case level == 5:
			poster = th.Owner
		case level == 4 || level == 9:
			poster = th.Who
		}
		text := "level " + string(rune('0'+level)) + " text"
		if level == 4 || level == 9 {
			text = strings.Repeat("UNBROKEN", 15)
		}
		from := "/reports/" + th.Slug
		if level > 5 {
			from = th.Branch
		}
		poster.GetFollow(t, from)
		form := url.Values{"body": {text}}
		if parent != "" {
			form.Set("parent", parent)
		}
		got := poster.PostFollow(t, "/reports/"+th.Slug+"/comments", form)
		m := landedRE.FindStringSubmatch(got.URL)
		// ported:RE-121
		if m == nil {
			t.Fatalf("level %d: landed on %s", level, got.URL)
			return th
		}
		parent = m[1]
		th.IDs[level-1], th.Landings[level-1] = parent, got.URL
		if level == 5 {
			th.Branch = "/reports/" + th.Slug + "/comments/" + parent
		}
		// ported:RE-127
		if level > 5 && !strings.HasSuffix(strings.SplitN(got.URL, "#", 2)[0], th.Branch) {
			t.Fatalf("level %d landed on %s, not on %s", level, got.URL, th.Branch)
			return th
		}
	}
	return th
}

// lookNotesSections are the sections of the report the look is photographed on: plain
// academic prose, a list and a table, as long as a real report, so the frame holds a
// page that fills it and scrolls inside it at every size the look takes.
var lookNotesSections = []struct {
	heading string
	paras   []string
}{
	{"1. Why a thread is read on a phone", []string{
		"Most readers of a report open it from a message on a phone, read the first screen, and come back to the discussion later. A thread that is only comfortable on a wide screen is therefore read by the fewest people at the moment they have the most to say. This note records what the thread looks like when it is read in a narrow window, which parts of it were measured, and which were only looked at.",
		"The measurements below were taken on one stand-in site with a fixed set of comments, so they say how the page behaves, not how many people reach it. Where a figure is a count of pixels it is a count at one window width, and the width is always given.",
	}},
	{"2. Method", []string{
		"Each page was opened in a browser window of a fixed size, with and without a signed-in reader, in the light and in the dark scheme. For every size the page was scrolled to the top and photographed once, then every disclosure on it was opened and the page was photographed again. Nothing was measured on a real phone: the narrow window is an emulation of one, and its toolbar does not collapse.",
		"A comment counts as readable when its text keeps at least 240 pixels of width. That is about thirty characters of the body face, which is the narrowest line in which a sentence can still be followed without losing its beginning. The figure is a floor, not a target.",
		"Replies are indented by eighteen pixels a level. Five levels are drawn on the page, and a branch that goes deeper continues on a page of its own, so the deepest comment on the page is four indents in.",
	}},
	{"3. What the numbers say", []string{
		"At 375 pixels, the deepest comment on the page keeps 262 pixels of text inside the comments sheet and 271 on the branch page. At 360 pixels it keeps 247 and 256. The difference is the sheet's own padding and edge, and the width of the scrollbar that a desktop browser draws inside it.",
		"The table below gives the figures for the four window widths the look is photographed at. Each row is one width, each column one kind of page.",
	}},
}

// lookNotesTable is the table of figures of section 3.
var lookNotesTable = [][4]string{
	{"Window", "Report page", "Comments sheet", "Branch page"},
	{"360 px", "343", "247", "256"},
	{"375 px", "343", "262", "271"},
	{"390 px", "358", "277", "286"},
	{"1280 px", "1184", "512", "672"},
}

var lookNotesMore = []struct {
	heading string
	paras   []string
}{
	{"4. Reading the figures", []string{
		"A figure that sits close to the floor is a warning, not a pass. The comments sheet at 360 pixels has seven pixels to spare, which is the width of one letter. A change that adds a border, a padding or an indent to any box between the window and the text spends that margin at once, and the next level of the thread then reads narrower than the floor.",
		"For that reason the depth at which the page stops drawing replies is chosen with the indent in view, and the two are changed together. Raising the depth by one level costs eighteen pixels on every page that draws it.",
		"The opposite mistake is also possible. A thread whose cap is so low that most conversations continue on another page makes the reader click for every second reply. Five levels was the smallest depth at which the seeded conversations did not need a second page for their first exchange.",
	}},
	{"5. What was not measured", []string{
		"Nothing here says how the page behaves on a phone whose toolbar slides away while the page is read, or on a phone held sideways. A touch swipe that starts inside the report and carries on into the page was not tried either, because the emulated touch of the browser is not a thumb.",
		"The report itself was not varied. A report is the author's own page, with its own fonts, its own widths and its own colours, and the site draws it in a frame it cannot reach into. Its tables, its figures and its line length are whatever the author made them, and a very wide table scrolls inside the frame, not inside the page.",
	}},
	{"6. Summary", []string{
		"The thread reads on a phone down to the cap at 360 pixels, with seven pixels to spare. The sheet that holds it costs fourteen pixels of padding and edge, and the browser's scrollbar fifteen more where there is one. The next change to any of those widths has to be checked at 360 and at 375 pixels, not only at the width of the desk it was made at.",
		"The three figures worth keeping are the floor of 240 pixels, the indent of eighteen pixels a level, and the cap of five levels. Everything else in this note follows from them.",
	}},
}

// lookNotesHTML is the body of the look's report: a heading, sections of paragraphs, a
// list and a table, in a single page with its own colours (a white page and near-black
// ink), so that it reads the same under the light and the dark scheme. It has no script,
// no font, no image and no link, because the look's browser reaches only this machine.
func lookNotesHTML() string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Look Notes</title>` +
		`<style>html{background:#ffffff;color:#1a1d24}body{max-width:46rem;margin:0 auto;padding:2rem 1.25rem 4rem;` +
		`font-family:system-ui,'Segoe UI',Roboto,sans-serif;line-height:1.65}` +
		`h1{font-size:1.9rem;line-height:1.2;margin:0 0 .5rem}h2{font-size:1.25rem;margin:2.2rem 0 .6rem}` +
		`p,li{font-size:1rem}table{border-collapse:collapse;width:100%;margin:1.25rem 0}` +
		`th,td{border:1px solid #9aa3b2;padding:.45rem .7rem;text-align:left}th{background:#e9edf3}</style></head><body>` +
		`<h1>Look Notes</h1><p><em>How long threads read on small screens: figures and method.</em></p>`)
	section := func(heading string, paras []string) {
		b.WriteString("<h2>" + heading + "</h2>")
		for _, p := range paras {
			b.WriteString("<p>" + p + "</p>")
		}
	}
	for _, s := range lookNotesSections {
		section(s.heading, s.paras)
	}
	b.WriteString(`<table><thead><tr>`)
	for _, c := range lookNotesTable[0] {
		b.WriteString("<th>" + c + "</th>")
	}
	b.WriteString(`</tr></thead><tbody>`)
	for _, row := range lookNotesTable[1:] {
		b.WriteString("<tr>")
		for _, c := range row {
			b.WriteString("<td>" + c + "</td>")
		}
		b.WriteString("</tr>")
	}
	b.WriteString(`</tbody></table><p>Widths are in CSS pixels. The figure for a comment is the width of its text at level five.</p>`)
	for _, s := range lookNotesMore {
		section(s.heading, s.paras)
	}
	b.WriteString(`<h2>7. Checklist for the next change</h2><ul>` +
		`<li>Open the page at 360 and at 375 pixels, with a long login and an unbroken word in a comment.</li>` +
		`<li>Open every reply form and every confirmation tray, and look at the deepest level.</li>` +
		`<li>Read the figures again from the page, not from this note.</li>` +
		`<li>Look at the dark scheme as well as the light one.</li></ul>`)
	// A second pass of the whole text, as an appendix, so the page is several frames tall at every size.
	b.WriteString(`<h2>Appendix: the same figures, section by section</h2>`)
	for _, s := range lookNotesSections {
		section("A. "+s.heading, s.paras)
	}
	for _, s := range lookNotesMore {
		section("A. "+s.heading, s.paras)
	}
	b.WriteString(`</body></html>`)
	return b.String()
}