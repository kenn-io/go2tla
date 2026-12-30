package pointers

import "encoding/json"

// outcome is a struct a reporter copies into a new object with new.
type outcome struct {
	failures int
	note     string
}

type reporter struct {
	current outcome
	kept    *outcome
	zero    *outcome
	ok      bool
	done    bool
}

func newReporter() *reporter { return &reporter{current: outcome{failures: 2, note: "late"}} }

func (r *reporter) snapshot() outcome { return r.current }

// keep copies what snapshot gives into a new object, as Go 1.26's new of a
// value does, and makes a zero one with new of the type. A later change to
// the reporter's own outcome leaves the copy.
func (r *reporter) keep() {
	r.kept = new(r.snapshot())
	r.zero = new(outcome)
	r.current.failures = 5
	r.ok = r.kept.failures == 2 && r.kept.note == "late" && r.zero.failures == 0 && r.zero.note == "" && r.kept != r.zero
	r.done = true
}

// keepControl expects the copy to follow the reporter's own outcome.
func (r *reporter) keepControl() {
	r.kept = new(r.snapshot())
	r.current.failures = 5
	r.ok = r.kept.failures == 5
	r.done = true
}

// anonymous makes a struct with no name with new, as &struct{...}{} makes
// one, and gives a decoder a new struct{} that it fills.
func (r *reporter) anonymous() {
	count := new(struct{ n int })
	count.n = 2
	_ = json.Unmarshal([]byte(`{}`), new(struct{}))
	r.ok = count.n == 2
	r.done = true
}

// anonymousControl expects the count new gave to be zero after it is set.
func (r *reporter) anonymousControl() {
	count := new(struct{ n int })
	count.n = 2
	r.ok = count.n == 0
	r.done = true
}
