// Package link is a circular list with a sentinel held inside the list.
package link

type Node[K comparable, V any] struct {
	next, prev *Node[K, V]
	list       *List[K, V]
	Key        K
	Value      V
}

type List[K comparable, V any] struct {
	root Node[K, V]
	size int
}

func New[K comparable, V any]() *List[K, V] { return new(List[K, V]).Reset() }

func (l *List[K, V]) Reset() *List[K, V] {
	l.root.next, l.root.prev = &l.root, &l.root
	l.size = 0
	return l
}

func (l *List[K, V]) Size() int { return l.size }

func (l *List[K, V]) Push(k K, v V) *Node[K, V] {
	n, at := &Node[K, V]{Key: k, Value: v}, &l.root
	n.prev, n.next = at, at.next
	n.prev.next, n.next.prev = n, n
	n.list = l
	l.size++
	return n
}

func (l *List[K, V]) Last() *Node[K, V] {
	if l.size == 0 {
		return nil
	}
	return l.root.prev
}

// Loop keeps the node's own address in it.
func Loop[K comparable, V any](n *Node[K, V], v V)   { n.next, n.Value = n, v }
func Looped[K comparable, V any](n *Node[K, V]) bool { return n.next == n }

func (l *List[K, V]) Drop(n *Node[K, V]) {
	n.prev.next, n.next.prev = n.next, n.prev
	n.next, n.prev, n.list = nil, nil, nil
	l.size--
}
