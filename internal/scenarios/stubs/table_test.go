package stubs

import (
	"strings"
	"testing"
)

func TestPackageSliceInVariadicInterface(t *testing.T) {
	one((*box).passSlice, nil, "Okay", okay).Verify(t, "")
	one((*box).passSlice, nil, "NotOkay", notOk).ExpectViolation(t, "", "NotOkay")
}

func TestChangedBeforeSetup(t *testing.T) {
	for _, run := range []func(*box){(*box).afterInit, (*box).afterDeclaration} {
		b := fresh()
		run(b)
		if !b.ok {
			t.Fatal("Go did not change the table")
		}
		_, err := one(run, nil, "Open", notOk).Generate("X")
		if err == nil || !strings.Contains(err.Error(), "other than by range") {
			t.Fatalf("want table refusal, got %v", err)
		}
	}
}

func TestImportedSliceAfterSetup(t *testing.T) {
	one((*box).closeAfterSetup, nil, "Closed", okay).Verify(t, "")
	one((*box).closeAfterSetup, nil, "Open", notOk).ExpectViolation(t, "", "Open")
}
