package channels

// park never returns.
func park(stop func()) {
	stop()
	select {}
}

// spawn starts a goroutine whose body switches on a type.
func spawn(job any, done func()) {
	go func() {
		switch job.(type) {
		case int:
			done()
		}
	}()
}

// held starts a function literal through the variable that holds it.
func held(done func()) {
	g := func() { done() }
	go g()
}

// quiet calls done, then starts a goroutine that returns before its own call.
func quiet(done func()) {
	done()
	go func() {
		return
		done()
	}()
}

// assigned gives its variable a literal after declaring it, and calls done
// itself too.
func assigned(done func()) {
	var g func()
	g = func() { done() }
	done()
	go g()
}

var global = func() { stop() }

func stop() {}

// packaged starts a function literal held in a package variable, and calls
// stop itself too.
func packaged() {
	stop()
	go global()
}

// quietRange ranges over a channel, then starts a goroutine that returns
// before its own loop over it.
func quietRange(ch chan int) {
	for range ch {
		break
	}
	go func() {
		return
		for range ch {
		}
	}()
}

type callbacks struct {
	run func()
}

// stored keeps a function literal in a field, then starts it, and calls stop
// itself too.
func (c *callbacks) stored() {
	c.run = func() { stop() }
	stop()
	go c.run()
}

// quietNested calls done, then starts a goroutine whose own goroutine
// returns before its call.
func quietNested(done func()) {
	done()
	go func() {
		go func() {
			return
			done()
		}()
	}()
}

// shadowed starts the package function stop. A block before it declares its
// own stop and gives it a literal, which is another variable.
func shadowed() {
	{
		stop := func() {}
		stop()
	}
	go stop()
}

// otherFile gives a variable that channels.go declares a literal, starts it,
// and calls stop itself too.
func otherFile() {
	elsewhere = func() { stop() }
	stop()
	go elsewhere()
}
