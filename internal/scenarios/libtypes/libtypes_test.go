package libtypes

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// contract gives a check whose rule compares the type of what is kept.
func contract(t *testing.T, run func(*box), op, name string) go2tla.Scenario[*box] {
	check := go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"a": run}}
	return scenariotest.WithContract(check, scenariotest.Contract(t, "Typed", "EXTENDS GoData\nTyped == GoDone(\"a\") => GoTypeOf(goHeap[goRoot][\"kept\"]) "+op+" \""+name+"\"\n", "INVARIANT Typed"))
}

// A value the library makes has the type that Go prints for it.
func TestEachValueHasItsTypeInGo(t *testing.T) {
	for name, run := range map[string]func(*box){
		"errors.New": (*box).plain, "Errorf of a text": (*box).noVerb, "Errorf with %v of an error": (*box).printed, "Errorf with %d": (*box).number,
		"Errorf with %w": (*box).wrapped, "Errorf with %w of nil": (*box).wrapsNil, "Errorf with two %w": (*box).wrapsTwo, "errors.Join": (*box).joined,
		"io.EOF": (*box).eof, "context.Canceled": (*box).canceled, "context.DeadlineExceeded": (*box).deadline, "net.ErrClosed": (*box).closed,
		"Background": (*box).background, "TODO": (*box).todo, "WithValue": (*box).value, "WithCancel": (*box).cancel, "WithCancelCause": (*box).cause, "WithTimeout": (*box).timeout,
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			run(b)
			printed := fmt.Sprintf("%T", b.kept)
			contract(t, run, "=", printed).Verify(t)
			contract(t, run, "#", printed).ExpectViolation(t, "Typed")
		})
	}
}

// The model does not know the type of a context another package gives, nor of one
// with a second deadline, and names none that Go has.
func TestAContextOfAnUnknownType(t *testing.T) {
	for name, run := range map[string]func(*box){"of another function": (*box).without, "of two deadlines": (*box).soon} {
		t.Run(name, func(t *testing.T) {
			contract(t, run, "=", "context of another package").Verify(t)
			contract(t, run, "#", "context of another package").ExpectViolation(t, "Typed")
		})
	}
}

// What the code asks of the library's values is what Go answers.
func TestTheLibrarysValuesAnswerAsInGo(t *testing.T) {
	for name, run := range map[string]func(*box){
		"Unwrap": (*box).unwraps, "text of io.EOF": (*box).textOfEOF, "type of io.EOF": (*box).typeOfEOF, "type of TODO": (*box).typeOfTODO,
		"type of two %w": (*box).typeOfTwo, "text of a wrapped sentinel": (*box).textOfWrap, "errors.Is": (*box).found,
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			run(b)
			says := func(op string) go2tla.Scenario[*box] {
				check := go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"a": run}}
				return scenariotest.WithContract(check, scenariotest.Contract(t, "Says", fmt.Sprintf("EXTENDS GoData\nSays == GoDone(\"a\") => goHeap[goRoot][\"text\"] %s %q\n", op, b.text), "INVARIANT Says"))
			}
			says("=").Verify(t)
			says("#").ExpectViolation(t, "Says")
		})
	}
}
