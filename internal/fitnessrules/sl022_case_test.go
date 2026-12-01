package fitnessrules

import "testing"

// CSS property names and keywords are ASCII case-insensitive: Chrome applies each of
// these declarations, so each rule has to fire on it as it does on the lower-case one.
func TestSiteCSSRulesIgnoreLetterCase(t *testing.T) {
	rules := loadRules(t, repoRoot(t))
	for _, c := range []struct{ rule, text string }{
		{"no box on a site page scrolls sideways inside itself", ".rail { OVERFLOW-X: AUTO; }"},
		{"no band is fixed or sticky over the page", ".site-header { Position: Sticky; top: 0; }"},
		{"no text sits on an image or gradient", ".hero { Background-Image: none; }"},
	} {
		r := rules[c.rule]
		if r == nil {
			t.Fatalf("fitness.yaml has no rule %q", c.rule)
		}
		fired, skipped := r.fires("internal/server/static/site.css", c.text)
		if len(skipped) > 0 {
			t.Fatalf("%q: patterns Go cannot compile: %v", c.rule, skipped)
		}
		if !fired {
			t.Errorf("%q does not fire on %q", c.rule, c.text)
		}
	}
}
