package structs

import (
	"fmt"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func unread() *promoted { return &promoted{} }

// A key of a struct literal may name a field of an embedded struct, at any
// depth. The value goes into that struct, with the zero value in the fields
// the literal leaves out, and the values are evaluated in the order they
// are written. Each row compares what the caller read with a run of Go, and
// checks that the rule that it read something else fails.
func TestAKeyThatNamesAPromotedField(t *testing.T) {
	scenariotest.AsGo(t, unread, map[string]func(*promoted){
		"a struct":                             (*promoted).value,
		"a pointer to a struct":                (*promoted).pointer,
		"fields at each of two levels":         (*promoted).twoLevels,
		"an embedded struct's embedded struct": (*promoted).oneLevel,
		"elements written without their type":  (*promoted).elements,
		"a field the outer struct also has":    (*promoted).ownName,
		"calls in the order they are written":  (*promoted).inOrder,
		"a struct that holds a lock":           (*promoted).locked,
		"a field whose address is taken":       (*promoted).addressed,
		"an instance of a generic struct":      (*promoted).instance,
		"a struct of another package":          (*promoted).anotherPackages,
		"a package variable":                   (*promoted).packageVariable,
		"a package variable, two levels":       (*promoted).packageVariableDeep,
		"a generic function's literal":         (*promoted).genericFunction,
		"a duration":                           (*promoted).duration,
		"a time":                               (*promoted).instant,
		"a pointer written through":            (*promoted).writtenThrough,
		"a package variable's duration":        (*promoted).packageDuration,
		"a changed package variable's":         (*promoted).packageDurationChanged,
		"a package variable's elements":        (*promoted).packageTable,
	}, func(p *promoted) string {
		return fmt.Sprintf(`Box["got"] = %d /\ Box["owner"] = %q /\ Box["calls"] = %d`, p.got, p.owner, p.calls)
	})
}

// A promoted field of a struct the model does not hold has no place to go,
// so the literal is refused at the key. TestAKeyThatNamesAPromotedField is
// the control, on structs it holds.
func TestAPromotedFieldTheModelDoesNotHold(t *testing.T) {
	_, err := modelcheck.Scenario[*promoted]{Setup: unread, Actors: map[string]func(*promoted){"A": (*promoted).pool}}.Generate("X")
	if want := "field Pool: a scenario check does not read sync.Pool yet"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
}
