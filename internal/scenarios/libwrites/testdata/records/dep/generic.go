package dep

type Number[T ~int] struct{ n T }

func (g Number[T]) Get() T { return g.n }
func (g *Number[T]) Inc()  { g.n++ }

func ResetNumber[T ~int](g *Number[T])     { g.n = 9 }
func IncNumbers[T ~int](gs []Number[T])    { gs[0].n++ }
func IncEach[T ~int](gs map[int]Number[T]) { gs[1] = Number[T]{gs[1].n + 1} }

type Numbers struct{ Rows []Number[int] }

func (p Numbers) Inc() { p.Rows[0].n++ }

type Total struct{ Count Number[int] }

func IncTotal(r *Total) { r.Count.n++ }

// Tally is generic, and gets Inc from a type that is not.
type Tally[T ~int] struct{ counter }

// StoreIn, poll and LoadFrom go through an operand of a type parameter's type.
func StoreIn[P ~*T, T any](p P, v T) { *p = v }
func poll[C ~chan T, P ~*T, T any](c C, p P) {
	select {
	case v := <-c:
		*p = v
	default:
	}
}
func LoadFrom[P ~*T, T any](p P) T { return *p }

// Fetch fills a row from a channel.
func Fetch(r *Row) {
	c := make(chan Row, 1)
	c <- Row{N: 1}
	poll(c, r)
}
