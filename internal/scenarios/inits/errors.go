package inits

import "errors"

// Reading a sentinel made from a named constant leaves it unchanged.
const message = "closed"

var errClosed = errors.New(message)

func init() { checkClosed() }

func checkClosed() {
	if errClosed == nil {
		unreadableInit()
	}
}

func (b *box) readClosed() {
	if errClosed.Error() == message {
		b.out = 42
	}
}
