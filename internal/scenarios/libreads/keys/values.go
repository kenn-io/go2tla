package keys

import "time"

// Session holds times beside the hashes it shares.
type Session struct {
	Issued, Expires time.Time
	Hashes          []string
}

// ValidSession passes the session on to a function that compares its
// times through methods of time.Time, one of which gives back a time.
func ValidSession(s Session) bool { return validSession(s) }

func validSession(s Session) bool {
	return !s.Expires.After(s.Issued.Add(time.Hour)) && len(s.Hashes) > 0
}

func (c Cand) unique(cs []Cand, i int) string {
	if len(cs) > i && cs[i].Org == c.Org {
		return c.Org
	}
	return ""
}

func (c Cand) clobber(cs []Cand) string {
	cs[0].Org = ""
	return c.Org
}

// Values gives a value for each candidate through a method called on a
// variable of a range, given the candidates, which only reads them.
func Values(cs []Cand) []string {
	values := make([]string, 0, len(cs))
	for i, c := range cs {
		values = append(values, c.unique(cs, i))
	}
	return values
}

// Clobbered calls, on each candidate, a method that writes the candidates
// it is given.
func Clobbered(cs []Cand) []string {
	values := make([]string, 0, len(cs))
	for _, c := range cs {
		values = append(values, c.clobber(cs))
	}
	return values
}

// Scribe writes the first candidate it is given.
type Scribe struct{ Out []string }

func (w Scribe) unique(cs []Cand, i int) string {
	cs[i].Org = ""
	return ""
}

// Rescan binds c twice: to each candidate, and then to a scribe, whose
// unique writes the candidates.
func Rescan(cs []Cand) int {
	n := 0
	for i, c := range cs {
		n += len(c.unique(cs, i))
	}
	for _, c := range []Scribe{{}} {
		n += len(c.unique(cs, 0))
	}
	return n
}

// sc is a scribe of the package, which Shadowed calls after a range that
// binds the name to each candidate.
var sc Scribe

// Shadowed calls unique on each candidate, then on the package's scribe,
// whose unique writes the candidates.
func Shadowed(cs []Cand) int {
	n := 0
	for i, sc := range cs {
		n += len(sc.unique(cs, i))
	}
	n += len(sc.unique(cs, 0))
	return n
}

// Window holds two times and the hashes it shares.
type Window struct {
	From, To time.Time
	Hashes   []string
}

// ValidWindow passes the window on to a function that compares one of its
// times with the other through a method called on a field.
func ValidWindow(w Window) bool { return validWindow(w) }

func validWindow(w Window) bool { return w.To.After(w.From) && len(w.Hashes) > 0 }
