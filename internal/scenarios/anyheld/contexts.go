package anyheld

import (
	"context"
	"fmt"
	"net/http"
)

type ctxKey struct{}

// request gives the context of a request, which net/http gives back as it
// got it. Where no request is made, it gives a context that holds nothing.
func request(ctx context.Context) context.Context {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	if err != nil {
		return context.Background()
	}
	return r.Context()
}

func (s *state) contextGivenBack() {
	ctx := request(context.WithValue(context.Background(), ctxKey{}, s.v))
	_ = fmt.Sprint(ctx.Value(ctxKey{}))
	s.done = true
}

// contextAddedTo finds the value in what the package added.
func (s *state) contextAddedTo() {
	ctx := context.WithValue(request(context.Background()), ctxKey{}, s.v)
	if _, ok := ctx.Value(ctxKey{}).(fmt.Stringer); ok {
		s.done = true
	}
}

// visit holds what the code reads in the context of a request.
type visit struct {
	n    int
	text string
	done bool
}

type otherKey struct{}

func (v *visit) read(ctx context.Context) {
	v.n, _ = ctx.Value(ctxKey{}).(int)
	v.text, _ = ctx.Value(otherKey{}).(string)
	v.done = true
}

func (v *visit) number() {
	r, err := http.NewRequestWithContext(context.WithValue(context.Background(), ctxKey{}, 7), http.MethodGet, "/", nil)
	if err != nil {
		return
	}
	v.n, _ = r.Context().Value(ctxKey{}).(int)
	v.done = true
}

func (v *visit) words() {
	r, err := http.NewRequestWithContext(context.WithValue(context.Background(), otherKey{}, "seven"), http.MethodGet, "/", nil)
	if err != nil {
		return
	}
	v.text, _ = r.Context().Value(otherKey{}).(string)
	v.done = true
}

// replaced asks a request that was given another context.
func (v *visit) replaced(r *http.Request) {
	next := r.WithContext(context.WithValue(context.Background(), ctxKey{}, 7))
	if next == nil {
		return
	}
	v.n, _ = next.Context().Value(ctxKey{}).(int)
	v.done = true
}

func (v *visit) uncancelled() {
	v.n, _ = context.WithoutCancel(context.WithValue(context.Background(), ctxKey{}, 7)).Value(ctxKey{}).(int)
	v.done = true
}

// behindAnother asks for the older of two values, of which the package added
// one after the request was made.
func (v *visit) behindAnother() {
	r, err := http.NewRequestWithContext(context.WithValue(context.Background(), ctxKey{}, 7), http.MethodGet, "/", nil)
	if err != nil {
		return
	}
	v.n, _ = context.WithValue(r.Context(), otherKey{}, "seven").Value(ctxKey{}).(int)
	v.done = true
}

// addedLater asks for what the package put in the context of the request.
func (v *visit) addedLater() {
	r, err := http.NewRequestWithContext(context.WithValue(context.Background(), ctxKey{}, 1), http.MethodGet, "/", nil)
	if err != nil {
		return
	}
	v.read(context.WithValue(context.WithValue(r.Context(), otherKey{}, "seven"), ctxKey{}, 7))
}

// passedOn gives the context to the package and to libraries, and asks it for
// no value.
func (v *visit) passedOn() {
	r, err := http.NewRequestWithContext(context.WithValue(context.Background(), ctxKey{}, 1), http.MethodGet, "/", nil)
	if err != nil {
		return
	}
	next, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "/", nil)
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(next.Context())
	defer cancel()
	if ctx.Err() == nil {
		v.n, v.text, v.done = 7, "seven", true
	}
}
