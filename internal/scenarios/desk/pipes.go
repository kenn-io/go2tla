package desk

// Pipe has callers that wait for each other on channels.
type Pipe struct {
	left, right chan int
	got         int
}

func newPipe() *Pipe { return &Pipe{left: make(chan int), right: make(chan int)} }

// halfPipe has one side that never gives anything.
func halfPipe() *Pipe { return &Pipe{right: make(chan int)} }

// Send waits for somebody to take its number.
func (p *Pipe) Send() { p.right <- 5 }

// SendSelected does so through a variable whose name starts like a select.
func (p *Pipe) SendSelected() {
	selected := p.right
	selected <- 5
}

// Take takes a number from either side.
func (p *Pipe) Take() {
	select {
	case v := <-p.left:
		p.got = v
	case v := <-p.right:
		p.got = v + 1
	}
}

// TakeRight does so from the right alone.
func (p *Pipe) TakeRight() {
	select {
	case v := <-p.right:
		p.got = v
	}
}

// Wait waits for a number from the right.
func (p *Pipe) Wait() { p.got = <-p.right }
