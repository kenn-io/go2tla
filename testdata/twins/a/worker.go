// Package a is a fixture with a function named like one in another file.
package a

type worker struct{}

func (w *worker) work() {}

func (w *worker) start() {
	go func() {
		w.work()
	}()
}
