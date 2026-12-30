package transactions

import (
	"testing"

	"go.kenn.io/go2tla"
)

// noLostUpdate is the rule that once both transfers are done, each account
// holds what the two transfers leave it: 10 moves from account 1 to account 2,
// and 30 back.
func noLostUpdate(k *bank) bool {
	if !modelcheck.Done("toB") || !modelcheck.Done("toA") {
		return true
	}
	return k.rows[1].balance == 120 && k.rows[2].balance == 80
}

var rules = map[string]func(*bank) bool{"NoLostUpdate": noLostUpdate}

func transfers(toB, toA func(*bank)) modelcheck.Scenario[*bank] {
	return modelcheck.Scenario[*bank]{
		Setup:  newBank,
		Actors: map[string]func(*bank){"toB": toB, "toA": toA},
		Rules:  rules,
	}
}

// Two transfers between the same two accounts, in opposite directions.
func TestTransfersLoseNoUpdate(t *testing.T) {
	transfers(
		func(k *bank) { k.transfer(1, 2, 10) },
		func(k *bank) { k.transfer(2, 1, 30) },
	).Verify(t, "")
}

// transferUnlocked reads the balances before it takes the locks, as a
// plain SELECT before an UPDATE does.
func (k *bank) transferUnlocked(from, to int, n int) {
	fromBalance, toBalance := k.rows[from].balance, k.rows[to].balance
	first, second := from, to
	if second < first {
		first, second = second, first
	}
	k.rows[first].mu.Lock()
	defer k.rows[first].mu.Unlock()
	k.rows[second].mu.Lock()
	defer k.rows[second].mu.Unlock()
	k.rows[from].balance = fromBalance - n
	k.rows[to].balance = toBalance + n
}

// Control: a read outside the locks writes back what the other transfer
// changed in between, and loses it.
func TestAReadWithoutTheLockLosesAnUpdate(t *testing.T) {
	transfers(
		func(k *bank) { k.transferUnlocked(1, 2, 10) },
		func(k *bank) { k.transferUnlocked(2, 1, 30) },
	).ExpectViolation(t, "", "NoLostUpdate")
}

// transferInArgumentOrder locks the row it takes from first, so two
// transfers in opposite directions lock the two rows in opposite orders.
func (k *bank) transferInArgumentOrder(from, to int, n int) {
	k.rows[from].mu.Lock()
	defer k.rows[from].mu.Unlock()
	k.rows[to].mu.Lock()
	defer k.rows[to].mu.Unlock()
	k.rows[from].balance -= n
	k.rows[to].balance += n
}

// Control: each transfer can hold one row and wait for the other's. The
// empty rule name asks for a deadlock.
func TestOppositeLockOrdersDeadlock(t *testing.T) {
	transfers(
		func(k *bank) { k.transferInArgumentOrder(1, 2, 10) },
		func(k *bank) { k.transferInArgumentOrder(2, 1, 30) },
	).ExpectViolation(t, "", "")
}
