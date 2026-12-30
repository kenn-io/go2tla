// Package collect holds the fixtures for slices.Collect, Sorted and
// SortedFunc of the keys or the values of a map.
package collect

import (
	"maps"
	"slices"
	"strings"
)

type registry struct {
	ports map[int]string
	names map[string]int
	n     int
	ok    bool
	done  bool
}

func fresh() *registry {
	return &registry{ports: map[int]string{8080: "web", 443: "tls"}, names: map[string]int{"web": 8080, "tls": 443}}
}

// sortedPorts sorts the keys of a map of integers.
func (r *registry) sortedPorts() {
	ports := slices.Sorted(maps.Keys(r.ports))
	r.ok = len(ports) == 2 && ports[0] == 443 && ports[1] == 8080
	r.done = true
}

// collected collects the keys, in any order Go gives.
func (r *registry) collected() {
	ports := slices.Collect(maps.Keys(r.ports))
	r.ok = len(ports) == 2 && ports[0] == 443
	r.n = len(ports)
	r.done = true
}

// values collects the values of a map of strings.
func (r *registry) values() {
	ports := slices.Sorted(maps.Values(r.names))
	r.ok = len(ports) == 2 && ports[0] == 443 && ports[1] == 8080
	r.done = true
}

// sortedNames sorts strings by their bytes, as Go does.
func (r *registry) sortedNames() {
	names := slices.Sorted(maps.Keys(r.names))
	r.ok = names[0] == "tls"
	r.n = len(names)
	r.done = true
}

// byFunc sorts the ports with a comparison, from the largest.
func (r *registry) byFunc() {
	ports := slices.SortedFunc(maps.Keys(r.ports), func(a, b int) int { return b - a })
	r.ok = ports[0] == 8080 && ports[1] == 443
	r.done = true
}

// empty collects the keys of an empty map, which gives nil.
func (r *registry) empty() {
	none := map[int]string{}
	ports := slices.Collect(maps.Keys(none))
	r.ok = ports == nil
	r.done = true
}

// twoSteps keeps the iterator in a variable first.
func (r *registry) twoSteps() {
	keys := maps.Keys(r.ports)
	r.n = len(slices.Collect(keys))
}

// many sorts the keys of a map of seven integers.
func (r *registry) many() {
	m := map[int]bool{7: true, 3: true, 5: true, 1: true, 6: true, 2: true, 4: true}
	keys := slices.Sorted(maps.Keys(m))
	r.ok = keys[0] == 1 && keys[3] == 4 && keys[6] == 7
	r.done = true
}

// appendTwice appends to the sorted keys twice: Go may give the two one
// array, where the second append overwrites the first.
func (r *registry) appendTwice() {
	ports := slices.Sorted(maps.Keys(r.ports))
	a := append(ports, 1)
	_ = append(ports, 2)
	r.ok = a[2] == 1
	r.done = true
}

// firstPort records the first key Collect gives.
func (r *registry) firstPort() {
	ports := slices.Collect(maps.Keys(r.ports))
	r.n = ports[0]
	r.done = true
}

// firstName records which name Sorted gives first: 1 for "tls", 2 for
// "web". Go gives "tls".
func (r *registry) firstName() {
	names := slices.Sorted(maps.Keys(r.names))
	switch names[0] {
	case "tls":
		r.n = 1
	case "web":
		r.n = 2
	}
	r.done = true
}

// sortedScores sorts floats, which the model does not order.
func (r *registry) sortedScores() {
	scores := slices.Sorted(maps.Values(map[string]float64{"a": 2.5, "b": 1.5}))
	r.ok = scores[0] == 1.5
	r.done = true
}

// sortedByIndex sorts with a function of another package the check does
// not follow.
func (r *registry) sortedByIndex() {
	names := slices.SortedFunc(maps.Keys(r.names), strings.Index)
	r.ok = len(names) == 2
	r.done = true
}
