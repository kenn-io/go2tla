package stubs

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestUnwrapValueField(t *testing.T) {
	b := fresh()
	b.isWrapped()
	if !b.ok {
		t.Fatal("Go did not match the wrapped target")
	}
	one((*box).isWrapped, nil, "Okay", okay).Verify(t, "")
	one((*box).isWrapped, nil, "NotOkay", notOk).ExpectViolation(t, "", "NotOkay")
}

func TestCustomIsBeforeUnwrap(t *testing.T) {
	b := fresh()
	b.customIs()
	if !b.ok {
		t.Fatal("Go did not call Is")
	}
	stopped := scenariotest.Unfinished(t, one((*box).customIs, nil, "Okay", okay), "")
	if !strings.Contains(stopped.Reason, "Is or Unwrap method of its own") {
		t.Fatal(stopped.Reason)
	}
}
