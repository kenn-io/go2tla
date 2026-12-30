// Package funcslices holds the fixtures for calls of the functions a slice
// holds. Each function adds a digit to trace, so trace tells which functions
// ran, and in which order.
package funcslices

import (
	"context"
	"errors"
	"slices"
	"sync"
)

type store struct {
	trace int
	// handles is the hand that reports true, and fails is the one that
	// fails.
	handles int
	fails   int
	handed  bool
	failed  bool
	mu      sync.Mutex
	hooks   []func()
}

func fresh() *store { return &store{} }

// second is a store whose second hand reports true.
func second() *store { return &store{handles: 2} }

// failing is a store whose second hand fails.
func failing() *store { return &store{fails: 2} }

type dispatchWork struct{ id, attempt int }

var errHand = errors.New("hand")

func (s *store) hand(n int) (bool, error) {
	s.trace = s.trace*10 + n
	if s.fails == n {
		return false, errHand
	}
	return s.handles == n, nil
}

func handFirst(_ context.Context, s *store, work dispatchWork) (bool, error) {
	return s.hand(work.id)
}

func handSecond(_ context.Context, s *store, work dispatchWork) (bool, error) {
	return s.hand(work.id + 1)
}

func handThird(_ context.Context, s *store, work dispatchWork) (bool, error) {
	return s.hand(work.id + 2)
}

// handOnce runs each function of the package in turn until one handles the
// work or fails.
func handOnce(ctx context.Context, s *store, work dispatchWork) (bool, error) {
	for _, hand := range []func(context.Context, *store, dispatchWork) (bool, error){
		handFirst, handSecond,
		handThird,
	} {
		handed, err := hand(ctx, s, work)
		if err != nil || handed {
			return handed, err
		}
	}
	return false, nil
}

func (s *store) packageFunctions() {
	handed, err := handOnce(context.Background(), s, dispatchWork{id: 1})
	s.handed, s.failed = handed, err != nil
}

// keepsGoing forgets to stop at the function that handles the work.
func (s *store) keepsGoing() {
	for _, hand := range []func(context.Context, *store, dispatchWork) (bool, error){handFirst, handSecond, handThird} {
		handed, err := hand(context.Background(), s, dispatchWork{id: 1})
		if err != nil {
			return
		}
		s.handed = s.handed || handed
	}
}

func (s *store) queueFirst(_ context.Context, tenant int) error {
	_, err := s.hand(tenant)
	return err
}

func (s *store) queueSecond(_ context.Context, tenant int) error {
	_, err := s.hand(tenant + 1)
	return err
}

func (s *store) queueThird(_ context.Context, tenant int) error {
	_, err := s.hand(tenant + 2)
	return err
}

// queueAll runs each method value in turn until one fails.
func (s *store) queueAll(ctx context.Context, tenant int) error {
	for _, queue := range []func(context.Context, int) error{
		s.queueFirst,
		s.queueSecond,
		s.queueThird,
	} {
		if err := queue(ctx, tenant); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) methodValues() { s.failed = s.queueAll(context.Background(), 1) != nil }

func (s *store) one()   { s.trace = s.trace*10 + 1 }
func (s *store) two()   { s.trace = s.trace*10 + 2 }
func (s *store) three() { s.trace = s.trace*10 + 3 }
func (s *store) four()  { s.trace = s.trace*10 + 4 }

// expressions lists method expressions, whose calls pass the receiver.
func (s *store) expressions() {
	for _, run := range []func(*store){(*store).three, (*store).one} {
		run(s)
	}
}

// receivers makes one method's value on two objects.
func (s *store) receivers() {
	a, b := &store{trace: 4}, &store{trace: 5}
	for _, run := range []func(){b.one, a.two, b.three} {
		run()
	}
	s.trace = a.trace*1000 + b.trace
}

// literals share the variable they capture with one another and with the
// function around them, which changes it in the loop.
func (s *store) literals() {
	n := 1
	for _, run := range []func(){
		func() { n += 2; s.trace = s.trace*10 + n },
		func() { n *= 2; s.trace = s.trace*10 + n },
	} {
		run()
		n--
	}
	s.trace = s.trace*10 + n
}

// perTurn captures the variable of each turn of the loop around it.
func (s *store) perTurn() {
	for _, n := range []int{3, 1, 2} {
		for _, run := range []func(){func() { s.trace = s.trace*10 + n }, func() { n++ }, func() { s.trace = s.trace*10 + n }} {
			run()
		}
	}
}

// nilElement stops at the nil after it ran the first.
func (s *store) nilElement() {
	for _, run := range []func(){s.one, nil, s.three} {
		run()
	}
}

// nilSkipped looks at each function first.
func (s *store) nilSkipped() {
	for _, run := range []func(){s.one, nil, s.three} {
		if run != nil {
			run()
		}
	}
}

// backward runs the last function first, as cleanups do.
func (s *store) backward() {
	for _, run := range slices.Backward([]func(){s.one, s.two, s.three}) {
		run()
	}
}

// replaced gives the variable of one turn another function.
func (s *store) replaced() {
	for i, run := range []func(){s.one, s.two, s.one} {
		if i == 1 {
			run = s.three
		}
		run()
	}
}

// byIndex calls the elements themselves.
func (s *store) byIndex() {
	runs := []func(){s.one, s.two, s.three}
	for i := range runs {
		runs[i]()
	}
	runs[1]()
}

// pastTheEnd calls an element the slice does not have.
func (s *store) pastTheEnd() {
	runs := []func(){s.one, s.two}
	for i := range 3 {
		runs[i]()
	}
}

// indexMoves changes the index in the argument, which Go reads before the
// element.
func (s *store) indexMoves() {
	runs := []func(int){func(n int) { s.trace = n }, func(n int) { s.trace = 10 * n }}
	i := 0
	move := func() int { i = 1; return 3 }
	runs[i](move())
}

// deferred keeps the element the defer read.
func (s *store) deferred() {
	runs := []func(){s.one, s.two}
	defer runs[0]()
	runs[0] = s.two
	s.three()
}

// inVariable ranges over a variable that holds the slice.
func (s *store) inVariable() {
	runs := []func(){s.two, s.one}
	for _, run := range runs {
		run()
	}
}

// swapped changes elements before the loop and during it. A turn reads its
// element when it starts.
func (s *store) swapped() {
	runs := []func(){s.one, s.two, s.three}
	runs[0], runs[1] = runs[1], runs[0]
	for i, run := range runs {
		run()
		if i == 0 {
			runs[0], runs[2] = runs[2], runs[0]
		}
	}
}

// assigned gives the variable another slice during the loop, which ranges
// over the one it started with.
func (s *store) assigned() {
	runs := []func(){s.one, s.two}
	for _, run := range runs {
		runs = []func(){s.three, s.three, s.three}
		run()
	}
	for _, run := range runs {
		run()
	}
}

// stored puts a function in the slice that its literal does not have.
func (s *store) stored() {
	runs := []func(){s.one, s.two}
	runs[1] = s.three
	for _, run := range runs {
		run()
	}
}

// storedByIndex does too, and calls the element.
func (s *store) storedByIndex() {
	runs := []func(){s.one, s.two}
	runs[1] = s.three
	runs[1]()
}

// appended grows the slice by a function its literal does not have.
func (s *store) appended() {
	runs := []func(){s.one, s.two}
	runs = append(runs, s.three)
	for _, run := range runs {
		run()
	}
}

// appendedByIndex calls the function the append put in.
func (s *store) appendedByIndex() {
	runs := []func(){s.one, s.two}
	runs = append(runs, s.three)
	runs[2]()
}

// appendedDuring grows the variable during the loop, which adds no turn.
func (s *store) appendedDuring() {
	runs := []func(){s.one, s.two}
	for _, run := range runs {
		runs = append(runs, s.three)
		run()
	}
}

func (s *store) runAll(runs []func()) {
	for _, run := range runs {
		run()
	}
}

// passed gives the slice to a function that another caller gives another.
func (s *store) passed() {
	s.runAll([]func(){s.three, s.one})
	s.runAll([]func(){s.two})
}

func storeLast(runs []func(), f func()) { runs[len(runs)-1] = f }

// storedElsewhere has another function change an element.
func (s *store) storedElsewhere() {
	runs := []func(){s.one, s.two}
	storeLast(runs, s.three)
	for _, run := range runs {
		run()
	}
}

func (s *store) runEach(runs ...func()) {
	for _, run := range runs {
		run()
	}
}

// listed passes the functions one by one.
func (s *store) listed() { s.runEach(s.two, s.one) }

// listedNone passes none.
func (s *store) listedNone() { s.runEach(); s.one() }

func hooked() *store {
	s := &store{}
	s.hooks = []func(){s.one, s.two}
	return s
}

// runHooks runs what the field holds when the loop starts.
func (s *store) runHooks() {
	for _, run := range s.hooks {
		run()
	}
}

// resetHooks gives the field another slice, and runs what that one holds.
func (s *store) resetHooks() {
	s.hooks = []func(){s.three}
	s.runHooks()
}

// runLocked reads each element under the lock, so another caller may change
// one between two of them.
func (s *store) runLocked() {
	for i := range s.hooks {
		s.mu.Lock()
		run := s.hooks[i]
		s.mu.Unlock()
		run()
	}
}

// swapHook changes an element to another the slice's literal lists.
func (s *store) swapHook() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooks[1] = s.hooks[0]
}

// storeHook changes an element to a function no literal lists.
func (s *store) storeHook() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooks[1] = s.four
}

// otherReceiver changes an element to the same method of another object of
// the package.
func (s *store) otherReceiver() {
	a := &store{trace: 4}
	runs := []func(){a.one, a.two}
	runs[0] = s.one
	for _, run := range runs {
		run()
	}
	runs[1] = s.two
	runs[1]()
	s.trace = s.trace*100 + a.trace
}

func (s *store) adder(n int) func() { return func() { s.trace = s.trace*10 + n } }

// otherCapture changes an element to the same literal with another capture.
func (s *store) otherCapture() {
	runs := []func(){s.adder(1), s.adder(2)}
	runs[0] = s.adder(3)
	for _, run := range runs {
		run()
	}
	runs[1] = s.adder(4)
	runs[1]()
}

func (s *store) built() []func() { return []func(){s.three, s.one} }

// returned ranges over the slice a call gives.
func (s *store) returned() {
	for _, run := range s.built() {
		run()
	}
}

func (s *store) runMany(runs []func()) {
	for _, run := range runs {
		run()
	}
}

func (s *store) appendedMany() { s.runMany(append([]func(){s.two}, s.four)) }

// listedMany passes a literal to a function an earlier caller passes a slice
// the check does not follow.
func (s *store) listedMany() { s.runMany([]func(){s.three, s.one}) }

// first gives a slice the check does not follow in one return, and a literal
// in a later one.
func (s *store) first() []func() {
	if s.handled() {
		return append([]func(){s.two}, s.four)
	}
	return []func(){s.three, s.one}
}

func (s *store) handled() bool { return s.trace > 0 }

// returnedFirst ranges over the literal.
func (s *store) returnedFirst() {
	for _, run := range s.first() {
		run()
	}
}
