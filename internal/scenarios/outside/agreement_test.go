package outside

import (
	"fmt"
	"net"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestObjectsOfAnotherPackageAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, newResolving, map[string]func(*resolving){
		"a field of net.DefaultResolver": (*resolving).preferGo,
		"another of its fields": func(r *resolving) {
			before := net.DefaultResolver.StrictErrors
			r.failed = before
			r.done = true
		},
	}, func(r *resolving) string {
		return fmt.Sprintf(`Box["failed"] = %s /\ Box["done"] = TRUE`, scenariotest.Bool(r.failed))
	})
}
