package ifacemethods

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"testing"

	"go.kenn.io/go2tla/internal/scenarios/ifacemethods/lib"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A named type of this package can reach the same methods through an
// interface. The check must judge the method on the embedded value.
type label struct{ lib.Label }
type number struct{ lib.Number }
type secret struct{ lib.Hidden }
type failure struct{ lib.Failure }
type closed struct{ lib.Closed }

func TestLibraryMethodsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*box){
		"String and GoString": func(b *box) {
			v := lib.Label{'a'}
			_ = fmt.Sprint(v)
			b.v = label{v}
			_, _ = fmt.Fprintf(discard{}, "%#v", b.v)
			b.n = int(v[0])
		},
		"Format": func(b *box) {
			v := lib.Hidden{'b'}
			_ = fmt.Sprint(v)
			b.v = secret{v}
			_ = fmt.Sprint(b.v)
			b.n = int(v[0])
		},
		"MarshalText": func(b *box) {
			v := lib.Label{'c'}
			_, _ = json.Marshal(v)
			b.v = label{v}
			_, _ = json.Marshal(b.v)
			b.n = int(v[0])
		},
		"MarshalJSON": func(b *box) {
			v := lib.Number{'7'}
			_, _ = json.Marshal(v)
			b.v = number{v}
			_, _ = json.Marshal(b.v)
			b.n = int(v[0])
		},
		"Error": func(b *box) {
			v := lib.Failure{'d'}
			_ = fmt.Sprint(v)
			b.v = failure{v}
			_ = fmt.Sprint(b.v)
			b.n = int(v[0])
		},
		"WriteString": func(b *box) {
			v := lib.Closed{'e'}
			_, _ = io.WriteString(v, "text")
			b.w = closed{v}
			_, _ = io.WriteString(b.w, "text")
			b.n = int(v[0])
		},
		"WriteTo": func(b *box) {
			v := lib.Closed{'f'}
			_, _ = io.Copy(discard{}, v)
			b.n = int(v[0])
		},
		"ReadFrom": func(b *box) {
			v := lib.Closed{'g'}
			b.w = closed{v}
			_, _ = io.Copy(b.w, empty{})
			b.n = int(v[0])
		},
		"Is As Unwrap and forwarding": func(b *box) {
			v := lib.Failure{'h'}
			_, _ = io.WriteString(lib.Report{Problem: v}, "missing")
			b.n = int(v[0])
		},
		"context passed on": func(b *box) {
			ctx := context.WithValue(context.Background(), named{"n"}, 7)
			_, _ = io.WriteString(waiting{ctx}, "text")
			b.n, _ = ctx.Value(named{"n"}).(int)
		},
	}, func(b *box) string { return fmt.Sprintf(`Box["n"] = %d`, b.n) })
}

type empty struct{}

func (empty) Read([]byte) (int, error) { return 0, io.EOF }
