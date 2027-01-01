package extract

import (
	"go/ast"
	"go/types"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// A Done method of an interface, as a context's, gives a channel that
// closes once, when what it watches is over. Where no type of the package
// implements the interface and no stub stands in for it, the check makes
// the channel up: one for each receiver, the same on every call, as a real
// Done gives, which the model may close at any step, or never. A receive
// from it, or a select on it, so meets both.

// doneSite is the name of a place that makes such channels, in an object's
// identity. It is no Go identifier, so no type of the package can share it.
// They are channels, and GoChannels lists them as well.
const doneSite = "done-chan"

// madeDone lowers call, a call of fn on receiver, where fn is a method
// Done of an interface whose parameters hold no reference and that gives a
// channel of struct{} to receive from, alone or with a bool, no type of
// the package implements the interface, and no stub stands in for fn. It
// reports whether it did.
//
// The channel is one for each receiver and each set of arguments, as
// Done(journeyID) gives one for each journey. With a bool, the call
// gives false with a nil channel, as for a key it does not know, or true
// with the channel.
func (l *lowerer) madeDone(call *ast.CallExpr, fn *types.Func, receiver ast.Expr) bool {
	// Only a method named Done, as context.Context's, makes the promise:
	// one channel that closes once. A channel only to receive from, so no
	// caller sends on it.
	sig := fn.Signature()
	results := sig.Results()
	if fn.Name() != "Done" || sig.Variadic() || results.Len() < 1 || results.Len() > 2 {
		return false
	}
	ch, ok := results.At(0).Type().Underlying().(*types.Chan)
	if !ok || ch.Dir() != types.RecvOnly {
		return false
	}
	if st, ok := ch.Elem().Underlying().(*types.Struct); !ok || st.NumFields() != 0 {
		return false
	}
	if results.Len() == 2 && !types.Identical(results.At(1).Type().Underlying(), types.Typ[types.Bool]) {
		return false
	}
	// A key the model holds as itself: a boolean, a number, a string, or an
	// array or a struct of those. A pointer, a channel or a value of
	// another package may be held as one placeholder for many, which
	// would give two keys one channel; and the call could act on it.
	for p := range sig.Params().Variables() {
		if !holdsNoReference(p.Type(), map[types.Type]bool{}) {
			return false
		}
	}
	// One argument for each parameter, not the results of another call
	// passed on whole.
	if len(call.Args) != sig.Params().Len() {
		return false
	}
	outs := l.resultSlots(results)
	box := l.heldCallee(call, receiver)
	var args []string
	for i, arg := range call.Args {
		key := l.local("doneArg", sig.Params().At(i).Type())
		l.update(arg.Pos(), write(key)+" = "+l.value(arg, sig.Params().At(i).Type()))
		args = append(args, read(key))
	}
	l.checkNil(call.Pos(), boxedType(box))
	// A value of another package that reaches what the scenario shares,
	// as one that holds a channel of the scenario, may give that channel:
	// the check ends there, as it does for any method of such a value.
	l.halts(call.Pos(), boxedType(box)+" \\in GoShares", "the interface holds a value of another package that reaches values the scenario shares, whose "+fn.Name()+" may give a channel of the scenario's, which the check does not follow,")
	l.p.doneZero = l.zero(ch.Elem())
	pool := l.pool(call.Pos(), doneSite, nil)
	// The types of the arguments come first (see boxes.go): two values of
	// other packages may be held alike, and take a number and a text. Two
	// interfaces may write the parameters of one method in two ways. The
	// signature is the same, whatever it names them.
	given := l.typeLabel(types.NewSignatureType(nil, nil, nil, sig.Params(), nil, false))
	of := "<<" + strings.Join(append([]string{quote(given), box}, args...), ", ") + ">>"
	made := "[buf |-> <<>>, cap |-> 0, closed |-> FALSE, rq |-> <<>>, sq |-> <<>>, of |-> " + of + "]"
	next := l.next()
	known := ""
	if len(outs) == 2 {
		known = ", " + write(outs[1]) + " = TRUE"
	}
	effect := strings.Join([]string{
		"LET found == {o \\in GoDoneChannels : o \\in DOMAIN s.h /\\ s.h[o].of = " + of + "} IN",
		"IF found # {} THEN " + tla.Transition(next, write(outs[0])+" = CHOOSE o \\in found : TRUE"+known),
		"ELSE IF " + pool.full + " THEN " + pool.halt,
		"ELSE LET new == " + pool.next + " IN " + tla.Transition(next, pool.put(made, "@"), write(outs[0])+" = new"+known),
	}, " ")
	if len(outs) == 2 {
		// A key it does not know: a nil channel, which never closes.
		unknown := tla.Transition(next, write(outs[0])+` = ""`, write(outs[1])+" = FALSE")
		effect = unknown + " \\cup (" + effect + ")"
	}
	l.emit(call.Pos(), effect)
	l.setResults(call, outs...)
	return true
}

// closeDone is the step in which the model closes a channel a Done method
// gave, which it may take at any time while the run goes on, once for each
// channel. Every caller waiting to receive from it goes on with the zero
// value, as close does.
func closeDone(zero string) string {
	return CloseDone + ` ==
  /\ goFatal = "" /\ goStop = ""
  /\ \E o \in GoDoneChannels :
       /\ o \in DOMAIN goHeap
       /\ ~goHeap[o].closed
       /\ LET q == goHeap[o]
              rs == {q.rq[i] : i \in DOMAIN q.rq}
              rg == {e.g : e \in rs} IN
            /\ goHeap' = [GoUnwait(goHeap, rg) EXCEPT ![o].closed = TRUE]
            /\ goWake' = [a \in DOMAIN goWake |-> IF a \in rg THEN ` + woken("(CHOOSE e \\in rs : e.g = a).c", zero, "FALSE", "FALSE") + ` ELSE goWake[a]]
  /\ UNCHANGED <<goLocals, goRoot, goPC, goAlloc, goRanged, goFatal, goStop>>
`
}
