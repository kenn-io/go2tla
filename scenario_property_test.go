//go:build (linux && !android && (amd64 || arm64)) || (darwin && !ios && arm64) || (windows && (amd64 || arm64))

package modelcheck_test

import (
	"path/filepath"
	"strconv"
	"testing"

	"hegel.dev/go/hegel"
)

// Each caller gets its own lock action, even when several callers name
// the same function. Neither the order nor names of callers bind a rule.
func TestScenarioGeneratesItsModule(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		contract := "Tally" + hegel.Draw(ht, hegel.Text().Alphabet("abc012_").MaxSize(12))
		actors := map[string]string{}
		for i, relock := range hegel.Draw(ht, hegel.Lists(hegel.Booleans()).MinSize(1).MaxSize(8)) {
			name := hegel.Draw(ht, hegel.Text().Alphabet(`ABab_ "\`).MaxSize(6)) + "Caller" + strconv.Itoa(i)
			actors[name] = "add"
			if relock {
				actors[name] = "addRelocked"
			}
		}
		checkModule(ht, contract, actors)
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(24))
}

// Parentheses and type arguments leave which calls need an actor unchanged.
func TestGoCalleeIdentity(t *testing.T) {
	dir := t.TempDir()
	hegel.Test(t, func(ht *hegel.T) {
		checkGoCallees(ht, dir, hegel.Draw(ht, hegel.Integers(1, 8)),
			hegel.Draw(ht, hegel.SampledFrom([]string{"int", "*w", "func()", "[]runner", "map[string]derived"})))
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(8))
}

// Vary the installed receiver and where the new type sorts among the
// implementations. Only installing it may change the generated branches.
func TestStoreReachability(t *testing.T) {
	dir := t.TempDir()
	hegel.Test(t, func(ht *hegel.T) {
		setup := hegel.Draw(ht, hegel.SampledFrom([]string{"withMem", "withDoubled", "withOuter", "withWrapper"}))
		store := hegel.Draw(ht, hegel.Text().Alphabet("azAZ_").MaxSize(8)) + "StoreImpl"
		checkStoreReachability(ht, dir, setup, store)
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(8))
}

func TestDeferredReceiverIdentity(t *testing.T) {
	file := filepath.Join(t.TempDir(), "calls.go")
	hegel.Test(t, func(ht *hegel.T) {
		checkDeferredReceiver(ht, file, hegel.Draw(ht, hegel.Integers(0, 12)), hegel.Draw(ht, hegel.Booleans()))
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(12))
}
