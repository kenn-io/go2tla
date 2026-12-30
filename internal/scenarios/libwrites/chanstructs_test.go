package libwrites

import "testing"

// A library of another module, example.com/dep, receives from a channel
// it is given in a struct, as a value or as a type parameter's. A helper
// of the app that gives it the scenario's struct may empty the channel,
// and is refused; one that gives it a struct of a number is read (see
// testdata/chanstructs/app_test.go). The fixture is its own module, so
// the library is outside the module the check reads, as a dependency is.
func TestALibraryGivenAStructOfAChannel(t *testing.T) {
	testModule(t, "testdata/chanstructs", false)
}
