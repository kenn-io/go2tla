package go2tla

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// account is the code under test. Its lock guards every read and write of
// balance.
type account struct {
	mu      sync.Mutex
	balance int
}

// withdraw checks the balance and takes the money under one lock.
func (a *account) withdraw(n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.balance >= n {
		a.balance -= n
	}
}

// withdrawInTwoSteps lets go of the lock between the check and the withdrawal.
func (a *account) withdrawInTwoSteps(n int) {
	a.mu.Lock()
	enough := a.balance >= n
	a.mu.Unlock()
	if enough {
		a.mu.Lock()
		a.balance -= n
		a.mu.Unlock()
	}
}

// twoWithdrawals has two callers who each want 80 of the 100 in the account.
func twoWithdrawals(withdraw func(*account)) Scenario[*account] {
	return Scenario[*account]{
		Setup:  func() *account { return &account{balance: 100} },
		Actors: map[string]func(*account){"ann": withdraw, "bob": withdraw},
		Rules: map[string]func(*account) bool{
			"NeverOverdrawn": func(a *account) bool { return a.balance >= 0 },
		},
	}
}

// Two callers withdraw from one account. In a test, call Verify for the code
// that must hold the rule and ExpectViolation for the variant that must break
// it. A program without a testing.TB calls Check, as here.
func ExampleScenario() {
	ctx := context.Background()

	err := twoWithdrawals(func(a *account) { a.withdraw(80) }).Check(ctx, "")
	fmt.Println("one lock:", err)

	err = twoWithdrawals(func(a *account) { a.withdrawInTwoSteps(80) }).Check(ctx, "")
	if broken, ok := errors.AsType[*Violation](err); ok {
		fmt.Println("two locks:", broken.Name, "is broken")
	}
	// This prints:
	//
	//	one lock: <nil>
	//	two locks: NeverOverdrawn is broken
}
