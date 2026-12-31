package engine

import (
	"fmt"
	"strings"

	"go.kenn.io/go2tla/internal/reach"
)

// Unreached is go2tla.Unreached, whose comments say what each field means.
type Unreached struct{ States []string }

func (u *Unreached) Error() string {
	names, them := strings.Join(u.States, ", "), "it"
	if last := len(u.States) - 1; last > 0 {
		names, them = strings.Join(u.States[:last], ", ")+" or "+u.States[last], "them"
	}
	return fmt.Sprintf("go2tla: the rules hold, but no order of the callers reaches %s. The pass says nothing about %s", names, them)
}

// unreached is the result of a search that finished and broke no rule.
func unreached(states reach.States, printed []byte) error {
	missed, err := states.Missed(printed)
	if err != nil {
		return fmt.Errorf("go2tla: %w; run `go2tla doctor` to check its version", err)
	}
	if len(missed) > 0 {
		return &Unreached{States: missed}
	}
	return nil
}
