// Package unsupported holds one example of every construct the modelcheck
// linter rejects in a //tla:process function.
package unsupported

func work() {}

var global = func() {}

//tla:process
func rejected(ch chan int, v any) {
	select {} // want `select with no cases is not supported`

	switch v.(type) { // want `type switch is not supported`
	}

	held := func() {}
	go held() // want `go statement that starts the function literal held in held is not supported`

	go global() // want `go statement that starts the function literal held in global is not supported`

	var box struct{ run func() }
	box.run = func() {}
	go box.run() // want `go statement that starts the function literal held in box.run is not supported`

	var later func()
	later = func() {}
	go later() // want `go statement that starts the function literal held in later is not supported`

	// The body of a goroutine's function literal is part of the function.
	go func() {
		switch v.(type) { // want `type switch is not supported`
		}
	}()

	// A function literal called in place is part of the function, but not
	// inside a larger expression, where it has no place in the order of steps.
	_ = 1 + func() int { return 1 }() // want `a function literal called inside a larger expression is not supported`
	func() {
		switch v.(type) { // want `type switch is not supported`
		}
	}()

	_ = recover() // want `call to recover is not supported`
	if v == nil {
		panic("nil") // want `call to panic is not supported`
	}

	goto done // want `goto is not supported`
done:
}

//tla:process
func bodyless() // want `a modeled function needs a Go body`

// A function literal that is only stored runs nothing, so the linter does not
// read its body.
//
//tla:process
func storesLiteral(ch chan int) func() {
	return func() { ch <- 1 }
}

// The linter reads only functions marked //tla:process.
func unmarked(ch chan int) {
	go work()
	ch <- 1
}

// Every construct here is supported, so the linter reports nothing.
//
//tla:process
func supported(items []int, kind string, ch chan int) int {
	defer work()
	defer func() { work() }()
	func() { work() }()
	(func() {})()
	go work()
	go func() { ch <- 1 }()
	select {
	case v := <-ch:
		ch <- v
	default:
	}
	for range ch {
	}
	close(ch)
	total := 0
outer:
	for i := 0; i < 3; i++ {
		for _, item := range items {
			if item < 0 {
				continue outer
			}
			if item == 0 {
				break outer
			}
			total += item
		}
	}
	switch kind {
	case "a":
		fallthrough
	case "b":
		total++
	default:
	}
	return total
}

// Only the exact line //tla:process marks a function.
//
//tla:processes
func nearMiss(ch chan int) {
	ch <- 1
}
