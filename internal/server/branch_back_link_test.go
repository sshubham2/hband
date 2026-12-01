package server

import (
	"fmt"
	"testing"
)

// The look's Back link is cobalt (--anchor) wherever it is drawn. On the branch page it
// sits inside p.meta, and the meta-link rule must not turn it muted grey.
func TestBranchBackLinkIsTheLinkColour(t *testing.T) {
	w := seedLook(t)
	b := newLookBrowser(t)
	b.tab.Viewport(1280, 900, false)
	for i, dark := range []bool{false, true} {
		b.setScheme(dark)
		b.visit(lookState{name: "reader branch", w: w, sid: w.reader, path: w.branch, scripts: 1})
		var got string
		b.tab.Eval(`getComputedStyle(document.querySelector('a.back')).color`, &got)
		r, g, bl := hexRGB(b.tok["anchor"][i])
		want := fmt.Sprintf("rgb(%d, %d, %d)", r, g, bl)
		if got != want {
			t.Errorf("dark=%v: the branch page's Back link is %s, want the link colour %s", dark, got, want)
		}
	}
}
