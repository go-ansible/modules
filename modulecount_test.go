package modules

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

// measuredFigures asks the registry itself (Default().Names() at
// module.go:178, Default().Get), never a line count of registry.go.
func measuredFigures() (names, impls int, perCollection map[string]int) {
	r := Default()
	perCollection = map[string]int{}
	seen := map[uintptr]bool{}
	for _, n := range r.Names() {
		fn, _ := r.Get(n)
		seen[reflect.ValueOf(fn).Pointer()] = true
		perCollection[Collection(n)]++
	}
	return len(r.Names()), len(seen), perCollection
}

func TestMeasuredFigures(t *testing.T) {
	names, impls, per := measuredFigures()
	t.Logf("distinct registered names: %d; distinct implementations (code pointers): %d; per collection: %v", names, impls, per)
	if sum := per["ansible.builtin"] + per["ansible.posix"] + per["community.general"]; sum != names {
		t.Errorf("the three collections hold %d names but %d are registered; the split is not a partition", sum, names)
	}
	if impls > names {
		t.Errorf("%d implementations for %d names: a name resolved to nothing", impls, names)
	}
}

// claims are the figures a reader is given, built from the measurement
// rather than typed. A figure in prose with nothing asserting it is the
// way the previous one went stale for two months: README.md still said
// "514" in December. These are substrings on purpose -- each carries the
// number AND enough of its sentence that the number cannot be read as
// some other count on the page.
func claims(names, builtin, posix, general int) map[string]string {
	return map[string]string{
		"README.md":                  fmt.Sprintf("%d, %d and %d", builtin, posix, general),
		"README.md (registry total)": fmt.Sprintf("(%d registered names", names),
		"README.md (the figure the old assumption survived)": fmt.Sprintf("survived %d modules", names-builtin),
		"collections.go": fmt.Sprintf("wrong for %d of the %d", names-builtin, names),
	}
}

// missingClaims reports the claims the file does not make.
func missingClaims(doc string, want map[string]string) []string {
	var missing []string
	for what, text := range want {
		if !strings.Contains(doc, text) {
			missing = append(missing, fmt.Sprintf("%s: %q", what, text))
		}
	}
	return missing
}

// TestTheDocumentedFiguresAreTheMeasuredOnes is the gate the previous
// re-measurement did not leave behind: the next module added turns this
// red, and the cure is to re-read the figures from the registry and write
// them down, not to guess.
func TestTheDocumentedFiguresAreTheMeasuredOnes(t *testing.T) {
	names, _, per := measuredFigures()
	want := claims(names, per["ansible.builtin"], per["ansible.posix"], per["community.general"])

	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("README.md: %v", err)
	}
	collections, err := os.ReadFile("collections.go")
	if err != nil {
		t.Fatalf("collections.go: %v", err)
	}
	doc := string(readme) + "\n" + string(collections)

	for _, m := range missingClaims(doc, want) {
		t.Errorf("the registry now measures %d names (%v) and no document says so — %s",
			names, per, m)
	}
}

// TestTheFigureGateRefusesAWrongFigure is this gate's own witness: with
// the figures shifted the check must report every claim as missing.
// Without it a check that silently matched anything would read as a
// pass. The steps differ per figure on purpose -- shifting all four by
// one leaves names-builtin unchanged, so the "survived" claim would
// still match and the ablation would pass for the wrong reason.
func TestTheFigureGateRefusesAWrongFigure(t *testing.T) {
	names, _, per := measuredFigures()
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("README.md: %v", err)
	}
	collections, err := os.ReadFile("collections.go")
	if err != nil {
		t.Fatalf("collections.go: %v", err)
	}
	doc := string(readme) + "\n" + string(collections)

	wrong := claims(names+1, per["ansible.builtin"]+2, per["ansible.posix"]+3, per["community.general"]+4)
	if missing := missingClaims(doc, wrong); len(missing) != len(wrong) {
		t.Errorf("the figures were shifted by one and %d of %d claims still matched; "+
			"the check matches text it should not", len(wrong)-len(missing), len(wrong))
	}
}
