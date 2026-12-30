package far

import "fmt"

// Wrap gives a value that keeps the pointer it is given.
func Wrap(at *int) any { return Counting{At: at} }

// WrapAll gives such a value in a slice.
func WrapAll(at *int) []any { return []any{"key", Counting{At: at}} }

// WrapBuilt builds the value in a local, through a function that stores
// the pointer in it.
func WrapBuilt(at *int) any {
	var c Counting
	c.keep(at)
	return c
}

func (c *Counting) keep(at *int) { c.At = at }

// WrapNamed gives the value through a named result.
func WrapNamed(at *int) (v any) {
	v = Counting{At: at}
	return
}

// failure is an error that keeps a pointer, which its Error counts in.
type failure struct{ at *int }

func (f failure) Error() string {
	*f.at++
	return "failure"
}

// Fail gives an error that keeps the pointer it is given.
func Fail(at *int) error { return failure{at} }

// Pick gives back the value it is given, or another.
func Pick(v, other any) any {
	if v == nil {
		return other
	}
	return v
}

// Holder keeps a pointer where no other package can look.
type Holder struct{ at *int }

func Hold(at *int) *Holder { return &Holder{at} }

// Held gives a value that keeps the holder's pointer.
func (h *Holder) Held() any { return Counting{At: h.at} }

// Count gives a number the holder's pointer points to, which keeps nothing.
func (h *Holder) Count() any { return *h.at }

// Describe reads through the pointer and gives a value that keeps nothing.
func Describe(at *int) any { return fmt.Sprint("at ", *at) }

// Check reads through the pointer and gives an error that keeps nothing.
func Check(at *int) error {
	if *at < 0 {
		return fmt.Errorf("a count of %d", *at)
	}
	return nil
}

// Boxed holds a value in a field.
type Boxed struct{ V any }

// Box gives a struct that holds such a value.
func Box(at *int) Boxed { return Boxed{V: Counting{At: at}} }

// Table gives a map that holds such a value.
func Table(at *int) map[string]any { return map[string]any{"v": Counting{At: at}} }

// Lists gives a map whose slice holds such a value.
func Lists(at *int) map[string][]any { return map[string][]any{"v": {Counting{At: at}}} }

// Rows gives a slice whose slice holds such a value.
func Rows(at *int) [][]any { return [][]any{{Counting{At: at}}} }

// Boxes gives a slice of pointers to structs that hold such a value.
func Boxes(at *int) []*Boxed { return []*Boxed{{V: Counting{At: at}}} }

// Page holds values behind its fields.
type Page struct {
	Name   string
	Values []any
}

// Fill gives a struct whose slice holds such a value.
func Fill(at *int) Page { return Page{Values: []any{Counting{At: at}}} }

// Facts reads through the pointer and gives a map that keeps nothing.
func Facts(at *int) map[string]any { return map[string]any{"v": *at} }

// Cell counts in itself.
type Cell struct{ N int }

func (c *Cell) String() string {
	c.N++
	return "cell"
}

// Self gives the cell as a value a library may print.
func (c *Cell) Self() any { return c }
