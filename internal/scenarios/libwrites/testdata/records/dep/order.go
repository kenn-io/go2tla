package dep

// Target leads to a row, and Order and Nested embed it, one and two levels up.
type Target struct{ To *Row }

type Order struct {
	Target
	ID int
}

type Nested struct {
	Order
	Note string
}

func IncOrder(o Order)      { o.To.N++ }
func IncNested(o *Nested)   { o.To.N++ }
func LookOrder(o Order) int { return o.To.N + o.ID }

// NewNested names the promoted field in the library's own source.
func NewNested(r *Row) *Nested { return &Nested{To: r, ID: 1} }
