package modelcheck

// All stands, in a rule of a Scenario, for every object of the type P that
// the program has made so far, as in
//
//	for _, c := range modelcheck.All[*candidate]() {
//
// P is a pointer to a struct type of the package. A rule is never run, so
// All is never called: the check reads the rule's source. Calling it
// anywhere else panics.
func All[P any]() []P {
	panic("modelcheck.All is read in a rule of a Scenario, and is never called")
}

// Done stands, in a rule of a Scenario, for whether the actor of that name
// has returned. Calling it anywhere else panics.
func Done(actor string) bool {
	panic("modelcheck.Done is read in a rule of a Scenario, and is never called")
}
