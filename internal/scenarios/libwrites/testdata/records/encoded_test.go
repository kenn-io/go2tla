package app

import (
	"io"
	"strings"
	"testing"

	"example.com/dep"
	"go.kenn.io/go2tla"
)

type archive struct {
	same   bool
	result dep.Result
	tree   dep.Tree
	raw    []byte
}

func filed() *archive { return archived(0) }

// touched is what a call that changes the values leaves.
func touched() *archive { return archived(1) }

func archived(n int) *archive {
	tags := map[string]int{"asked": n}
	return &archive{result: dep.Result{Tags: tags}, tree: dep.Tree{Tags: tags}, raw: []byte("{")}
}

func (a *archive) look() {
	a.same = a.result.Tags["asked"] == 0 && a.tree.Tags["asked"] == 0 && a.raw[0] == '{'
}

func sameArchive(a *archive) bool    { return !modelcheck.Done("a") || a.same }
func changedArchive(a *archive) bool { return !modelcheck.Done("a") || !a.same }

// Where nothing a library encodes has a method of its own, the error it wraps is
// one of the encoder's package, whose methods only read.
func TestAnErrorOfAnEncoder(t *testing.T) {
	for name, run := range map[string]func(*archive){
		"v1":           func(a *archive) { _ = dep.SaveV1(a.result); a.look() },
		"v2":           func(a *archive) { _ = dep.SaveV2(&a.result); a.look() },
		"indented":     func(a *archive) { _ = dep.SaveIndented(a.result); a.look() },
		"with options": func(a *archive) { _ = dep.SaveWith(a.result); a.look() },
		"a list":       func(a *archive) { _ = dep.SaveList(a.result); a.look() },
		"a tree":       func(a *archive) { _ = dep.SaveTree(&a.tree); a.look() },
		"its text":     func(a *archive) { _ = dep.SaveText(a.result); a.look() },
		"to a writer":  func(a *archive) { _ = dep.SaveTo(io.Discard, a.result); a.look() },
		"printed":      func(a *archive) { _ = dep.PrintTo(io.Discard, a.result); a.look() },
		"decoded":      func(a *archive) { _ = dep.Load(a.raw); a.look() },
	} {
		t.Run(name, func(t *testing.T) {
			a := filed()
			if run(a); !a.same {
				t.Fatal("Go changed the value")
			}
			reads(t, filed, run, sameArchive, changedArchive)
			scenario(false, touched, run, sameArchive).ExpectViolation(t, "", "Same")
		})
	}
}

// Beside them, the error comes from a method of the value, a function of an option,
// or the writer, and asking it for its text changes the value.
func TestAnErrorAMethodGivesAnEncoder(t *testing.T) {
	for name, run := range map[string]func(*archive){
		"MarshalJSON":    func(a *archive) { _ = dep.SaveByJSON(a.result.Tags); a.look() },
		"MarshalJSONTo":  func(a *archive) { _ = dep.SaveByJSONTo(a.result.Tags); a.look() },
		"MarshalText":    func(a *archive) { _ = dep.SaveByText(a.result.Tags); a.look() },
		"AppendText":     func(a *archive) { _ = dep.SaveByAppend(a.result.Tags); a.look() },
		"of a field":     func(a *archive) { _ = dep.SaveByField(a.result.Tags); a.look() },
		"embedded":       func(a *archive) { _ = dep.SaveByEmbedded(a.result.Tags); a.look() },
		"in an any":      func(a *archive) { _ = dep.SaveByAny(a.result.Tags); a.look() },
		"option":         func(a *archive) { _ = dep.SaveByOption(a.result.Tags); a.look() },
		"writer":         func(a *archive) { _ = dep.SaveByWrite(a.result.Tags); a.look() },
		"printed":        func(a *archive) { _ = dep.PrintByWrite(a.result.Tags); a.look() },
		"local types v1": func(a *archive) { _ = dep.SaveLocalV1(a.result.Tags); a.look() },
		"local types v2": func(a *archive) { _ = dep.SaveLocalV2(a.result.Tags); a.look() },
		"either local":   func(a *archive) { _ = dep.SaveEither(a.result.Tags, false); a.look() },
		"put in another": func(a *archive) { _ = dep.SaveChanged(a.result.Tags); a.look() },
	} {
		t.Run(name, func(t *testing.T) {
			a := filed()
			if run(a); a.same {
				t.Fatal("Go did not change the value")
			}
			for _, follow := range modes {
				err := scenario(follow, filed, run, sameArchive).Check(t.Context(), "")
				refused(t, err)
				if !follow && !strings.Contains(err.Error(), "it passes it to a") {
					t.Errorf("the refusal does not say what runs: %v", err)
				}
			}
		})
	}
}
