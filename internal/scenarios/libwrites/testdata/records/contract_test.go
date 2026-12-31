package app

import (
	"os"
	"path/filepath"
	"testing"

	"example.com/dep"
	"go.kenn.io/go2tla"
)

// watched holds a row whose field no Go code of the package reads.
type watched struct {
	seen *dep.Watched
	shut dep.Shut
	done bool
}

func watching() *watched { return &watched{seen: &dep.Watched{}} }

func (w *watched) written()  { w.seen.Raise(); w.done = true }
func (w *watched) keptRow()  { k := dep.KeepWatched(w.seen); k.Raise(); w.done = true }
func (w *watched) private()  { w.shut.Raise(); w.done = true }
func (w *watched) onlyRead() { w.seen.Look(); w.done = true }

// contract writes a TLA+ contract, whose rule only the checker reads.
func contract(t *testing.T, rule string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Watched.tla")
	text := "---- MODULE Watched ----\nEXTENDS GoData, Integers\nLevel == goPC[\"a\"] = 0 => " + rule + "\n====\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path[:len(path)-len(".tla")]+".cfg", []byte("INIT GoInit\nNEXT GoNext\nINVARIANT Level\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A contract can read any field of the model, also one no Go code names. So a
// library call that may write one is refused, directly or through an object
// that keeps it, and one that only reads passes.
func TestAContractReadsWhatTheCodeDoesNot(t *testing.T) {
	const level = `goHeap[goHeap[goRoot]["seen"]]["Level"] = 0`
	for name, run := range map[string]func(*watched){"written": (*watched).written, "kept": (*watched).keptRow, "private": (*watched).private} {
		t.Run(name, func(t *testing.T) {
			w := watching()
			if run(w); dep.LevelOf(w.seen)+dep.ShutLevel(&w.shut) != 1 {
				t.Fatal("Go did not change the field")
			}
			s := go2tla.Scenario[*watched]{Setup: watching, Actors: map[string]func(*watched){"a": run}, Contract: contract(t, level)}
			refused(t, s.Check(t.Context()))
			if _, err := s.Generate("Watched"); err == nil {
				t.Fatal("Generate gave a model that hides the write")
			}
		})
	}
	s := go2tla.Scenario[*watched]{Setup: watching, Actors: map[string]func(*watched){"a": (*watched).onlyRead}, Contract: contract(t, level)}
	s.Verify(t)
	s.Contract = contract(t, `goHeap[goHeap[goRoot]["seen"]]["Level"] = 1`)
	s.ExpectViolation(t, "Level")
}
