package globals

// Tests replace seams and keep tables in ways the check does not read.
// None of it is the package's code, so the scenarios above still read the
// declared values.
var replacements = []func(int) int{func(n int) int { return n }}

func replaceFromTable() { double = replacements[0] }

func keepCodes() any {
	saved := codes
	return saved
}

var _, _ = replaceFromTable, keepCodes

// testDouble is a seam a test file declares, which a stub of the test
// calls.
var testDouble = func(n int) int { return n * 2 }

func fakeDouble(n int) int { return n }

// setupFake replaces a seam in a scenario's Setup.
func setupFake() *box {
	double = fakeDouble
	return fresh()
}

// twiceFake replaces a seam in an actor.
func (b *box) twiceFake() {
	double = fakeDouble
	b.twice()
}
