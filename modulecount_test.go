package modules

import (
	"reflect"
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
}
