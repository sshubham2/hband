package server

import "testing"

// A zero basis, a zero minimum, or a minimum reset to its initial value (auto), written
// another way is the same CSS as the corpus's fire rows (zb-001, zb-010, zb-011), and
// the lint has to say so.
func TestWrapTriggerLintReadsEquivalentSpellings(t *testing.T) {
	for _, css := range []string{
		".sheet { flex: 999 1 0.0; }",
		".sheet { flex: 999 1 0vw; }",
		".sheet { flex: 999 1 0; min-inline-size: initial; }",
		".sheet { flex: 999 1 0; min-inline-size: unset; }",
		".sheet { flex: 999 1 0; min-inline-size: 0.0%; }",
	} {
		if len(lintWrapTriggers(css)) == 0 {
			t.Errorf("%s: no finding, yet the box grows from a zero basis with no minimum, exactly as zb-001/zb-010/zb-011 do", css)
		}
	}
}
