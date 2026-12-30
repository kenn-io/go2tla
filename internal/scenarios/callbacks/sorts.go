package callbacks

import (
	"cmp"
	"slices"
	"sort"
	"strings"
)

type task struct {
	name     string
	priority int
}

type queue struct {
	tasks []task
	ids   []int
	more  []int
	names []string
	ok    bool
	done  bool
}

func unsorted() *queue {
	return &queue{
		tasks: []task{{"c", 3}, {"a", 1}, {"b", 2}},
		ids:   []int{8, 3, 5},
		more:  []int{9, 2, 4},
		names: []string{"b", "a"},
	}
}

// ascending reports the tasks and the ids in ascending order.
func (q *queue) ascending() bool {
	return q.tasks[0].priority == 1 && q.tasks[1].priority == 2 && q.tasks[2].priority == 3 &&
		q.ids[0] == 3 && q.ids[1] == 5 && q.ids[2] == 8
}

// byPriority sorts with a comparison of the elements, and the ids with
// cmp.Compare.
func (q *queue) byPriority() {
	slices.SortFunc(q.tasks, func(a, b task) int { return a.priority - b.priority })
	slices.SortFunc(q.ids, func(a, b int) int { return cmp.Compare(a, b) })
	q.ok = q.ascending()
	q.done = true
}

// reversed sorts with a comparison that puts the larger first.
func (q *queue) reversed() {
	slices.SortStableFunc(q.tasks, func(a, b task) int { return b.priority - a.priority })
	slices.SortFunc(q.ids, func(a, b int) int { return cmp.Compare(b, a) })
	q.ok = q.ascending()
	q.done = true
}

// byIndex sorts with a function of two indexes, which reads the slice the
// sort is changing.
func (q *queue) byIndex() {
	sort.Slice(q.tasks, func(i, j int) bool { return q.tasks[i].priority < q.tasks[j].priority })
	sort.SliceStable(q.ids, func(i, j int) bool { return cmp.Less(q.ids[i], q.ids[j]) })
	q.ok = q.ascending()
	q.done = true
}

// plain sorts integers by their value, and the tasks by a function of the
// package.
func (q *queue) plain() {
	slices.Sort(q.ids)
	sort.Ints(q.more)
	slices.SortFunc(q.tasks, byPriority)
	q.ok = q.ascending() && q.more[0] == 2 && q.more[1] == 4 && q.more[2] == 9
	q.done = true
}

func byPriority(a, b task) int { return cmp.Compare(a.priority, b.priority) }

// byName sorts strings: no element is lost or doubled.
func (q *queue) byName() {
	slices.Sort(q.names)
	sort.Strings(q.names)
	slices.SortFunc(q.tasks, func(a, b task) int { return strings.Compare(a.name, b.name) })
	q.ok = len(q.names) == 2 && q.names[0] != q.names[1] && (q.names[0] == "a" || q.names[0] == "b") && (q.names[1] == "a" || q.names[1] == "b") &&
		q.tasks[0].priority+q.tasks[1].priority+q.tasks[2].priority == 6 && q.tasks[0].priority != q.tasks[1].priority
	q.done = true
}

// stable sorts tasks two of which have one priority: they keep their order.
func (q *queue) stable() {
	q.tasks = append(q.tasks, task{"d", 1})
	slices.SortStableFunc(q.tasks, func(a, b task) int { return a.priority - b.priority })
	q.ok = q.tasks[0].name == "a" && q.tasks[1].name == "d"
	q.done = true
}

// byLibrary sorts with strings.Compare given as the comparison, which the
// model orders as Go does: "a" first.
func (q *queue) byLibrary() {
	slices.SortFunc(q.names, strings.Compare)
	q.ok = q.names[0] == "a"
	q.done = true
}

// namesSorted sorts strings, and branches on the first.
func (q *queue) namesSorted() {
	slices.Sort(q.names)
	sort.Strings(q.names)
	if q.names[0] == "a" {
		q.ok = true
	}
	q.done = true
}

// namesSortedControl takes the branch the unsorted order would.
func (q *queue) namesSortedControl() {
	slices.Sort(q.names)
	if q.names[0] == "b" {
		q.ok = true
	}
	q.done = true
}

// wordsSorted sorts strings by their bytes, as Go does: upper case before
// lower case, a prefix before what extends it, and a character of several
// bytes after every ASCII one.
func (q *queue) wordsSorted() {
	words := []string{"é", "ab", "b", "B", "a"}
	sort.Strings(words)
	q.ok = words[0] == "B" && words[1] == "a" && words[2] == "ab" && words[3] == "b" && words[4] == "é"
	q.done = true
}

// wordsSortedControl expects the order of characters by case, not bytes.
func (q *queue) wordsSortedControl() {
	words := []string{"é", "ab", "b", "B", "a"}
	sort.Strings(words)
	q.ok = words[0] == "a"
	q.done = true
}

// tasksByName sorts by a comparison of strings, which the model orders.
func (q *queue) tasksByName() {
	slices.SortFunc(q.tasks, func(a, b task) int { return strings.Compare(a.name, b.name) })
	q.ok = q.tasks[0].name == "a" && q.tasks[2].name == "c"
	q.done = true
}

// tasksByNameControl expects the order the tasks had.
func (q *queue) tasksByNameControl() {
	slices.SortFunc(q.tasks, func(a, b task) int { return cmp.Compare(a.name, b.name) })
	q.ok = q.tasks[0].name == "c"
	q.done = true
}

// floatsSorted sorts floats, which the model does not order.
func (q *queue) floatsSorted() {
	scores := []float64{2.5, 1.5}
	slices.Sort(scores)
	q.ok = scores[0] == 1.5
	q.done = true
}

// byIndexOf sorts with a function of another package the check does not
// follow.
func (q *queue) byIndexOf() {
	slices.SortFunc(q.names, strings.Index)
	q.done = true
}

type comparison[T any] func(a, b T) int

func (q *queue) namedComparisons() {
	var byValue comparison[int] = cmp.Compare[int]
	var byTask comparison[task] = byPriority
	slices.SortFunc(q.ids, byValue)
	slices.SortFunc(q.tasks, byTask)
	q.ok = q.ascending()
	q.done = true
}

func (q *queue) namedComparisonsControl() {
	var byValue comparison[int] = cmp.Compare[int]
	byValue = func(a, b int) int { return b - a }
	slices.SortFunc(q.ids, byValue)
	q.ok = q.ids[0] == 3
	q.done = true
}

func (q *queue) writingComparison() {
	var byValue comparison[int] = func(a, b int) int {
		q.done = true
		return a - b
	}
	slices.SortFunc(q.ids, byValue)
}
