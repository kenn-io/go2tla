package stubs

import (
	"strings"
	"testing"
)

func TestInterfaceStubInstances(t *testing.T) {
	actors := map[string]func(*reader){"a": (*reader).readText}
	stubs := map[string]any{"source[int].Read": func(source[int]) int { return 7 }}
	if _, err := reading(map[string]func(*reader){"a": (*reader).measured}, stubs).Generate("X"); err != nil {
		t.Fatalf("unused instance: %v", err)
	}
	_, err := reading(actors, stubs).Generate("X")
	if err == nil || !strings.Contains(err.Error(), "no stub matches source[string].Read") {
		t.Fatalf("missing instance: %v", err)
	}
	stubs["source[string].Read"] = func(source[string]) string { return "seven" }
	reading(actors, stubs).Verify(t, "")
	stubs["source[string].Read"] = func(source[string]) string { return "eight" }
	reading(actors, stubs).ExpectViolation(t, "", "Seven")
}
