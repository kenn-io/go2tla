package collectrows

import (
	"context"
	"strings"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
	"go.kenn.io/go2tla"
)

// The stubs give an error where the fake's rows scan without one. No stub
// can name the struct lastOwnershipTx declares, so the second gives another.
func noName(pgx.CollectableRow) (string, error) { return "", errScan }

func noOwnership(pgx.CollectableRow) (ownershipRow, error) { return ownershipRow{}, errScan }

func noOwnerships(context.Context, pgx.Tx, uuid.UUID) ([]ownershipRow, error) { return nil, errScan }

func noNames(context.Context, pgx.Tx, uuid.UUID) ([]string, error) { return nil, errScan }

func noOwners(*database) ([]namedOwner, error) { return nil, errScan }

func nothing(*database) {}

func notFailed(db *database) bool { return !modelcheck.Done("A") || !db.failed }

func stubbed(run func(*database), stubs map[string]any) modelcheck.Scenario[*database] {
	return modelcheck.Scenario[*database]{Setup: twoOwners, Actors: map[string]func(*database){"A": run}, Stubs: stubs, Rules: map[string]func(*database) bool{"NoError": notFailed}}
}

// pgx runs the function pgx.CollectRows is given, and the check reads
// pgx.RowTo and pgx.RowToStructByPos itself, so a stub for either would run
// nowhere: the fake's rows scan, and a rule that no error came back would
// hold beside a stub that gives one. The stub is refused where the check
// reads the call, also under a name with the call's types, which is refused
// once and not with advice to write the name without them. Without a stub
// the same scenarios are read and the rule holds.
func TestAStubForARowFunctionIsRefused(t *testing.T) {
	for name, test := range map[string]struct {
		run  func(*database)
		fn   string
		stub any
	}{
		"pgx.RowTo":                          {(*database).listNames, "pgx.RowTo", noName},
		"pgx.RowTo[string]":                  {(*database).listNames, "pgx.RowTo", noName},
		"pgx.RowToStructByPos":               {(*database).listOwnerships, "pgx.RowToStructByPos", noOwnership},
		"pgx.RowToStructByPos[ownershipRow]": {(*database).listOwnerships, "pgx.RowToStructByPos", noOwnership},
	} {
		t.Run(name, func(t *testing.T) {
			want := "the stub for " + name + " stands in for no call: pgx.CollectRows runs " + test.fn + ", and a scenario check reads pgx.CollectRows without the stub. Remove the stub, or make this call in a function of the package that an actor or Setup calls, and give that function a stub"
			_, err := stubbed(test.run, map[string]any{name: test.stub}).Generate("X")
			if err == nil || !strings.HasSuffix(err.Error(), want) || strings.Contains(err.Error(), "names no function") {
				t.Errorf("want %q, got: %v", want, err)
			}
		})
	}
	stubbed((*database).listNames, nil).Verify(t, "")
	stubbed((*database).listOwnerships, nil).Verify(t, "")
}

// A function the check does not run on each row is refused: a variable that
// holds pgx.RowTo, and a function of the package that has a stub. The
// message says what can be given, and to stub the function that makes the
// call where none of it can.
func TestARowFunctionTheCheckDoesNotRun(t *testing.T) {
	for given, check := range map[string]modelcheck.Scenario[*database]{
		"scan":          stubbed((*database).listHeld, nil),
		"scanOwnership": stubbed((*database).listNamed, map[string]any{"scanOwnership": noOwnership}),
	} {
		want := "a scenario check runs pgx.RowTo, pgx.RowToStructByPos, a function literal or a function of the package with no stub, and this is " + given + ": make this call in a function of the package that an actor or Setup calls, and give that function a stub"
		if _, err := check.Generate("X"); err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("want %q, got: %v", want, err)
		}
	}
}

// What these refusals say to do is read: a stub for the function of the
// package that makes the call runs, and the rule fails on the error it
// gives. The check then reads no call of pgx.CollectRows, so a stub for
// pgx.RowTo in the same map, as one other scenarios share, is kept.
func TestAStubForTheFunctionThatCollects(t *testing.T) {
	stubbed((*database).listNames, map[string]any{"ownerNamesTx": noNames, "pgx.RowTo": noName}).ExpectViolation(t, "", "NoError")
	stubbed((*database).listHeld, map[string]any{"heldNamesTx": noNames}).ExpectViolation(t, "", "NoError")
	stubbed((*database).listNamed, map[string]any{"namedOwnershipsTx": noOwnerships, "scanOwnership": noOwnership}).ExpectViolation(t, "", "NoError")
}

// The check runs an actor itself, so a stub for an actor that makes the call
// stands in for nothing and the same refusal comes back. It asks for the
// call in a function the actor calls, and a stub for that function runs.
func TestAnActorThatCollects(t *testing.T) {
	_, err := stubbed((*database).listByName, map[string]any{"database.listByName": nothing}).Generate("X")
	if want := "make this call in a function of the package that an actor or Setup calls, and give that function a stub"; err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
	stubbed((*database).listByNameApart, map[string]any{"database.ownersByName": noOwners}).ExpectViolation(t, "", "NoError")
}
