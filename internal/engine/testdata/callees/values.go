package callees

type flags struct{ on bool }

// snap defers a function literal and passes it the flag. Go reads the flag
// at the defer statement, while it is still set.
func snap(st *flags) {
	st.on = true
	defer func(armed bool) {
		if armed {
			bad()
		}
	}(st.on)
	st.on = false
}

// peek passes the flag to a helper that tests it later.
func peek(st *flags) {
	st.on = true
	late(st.on)
}

func late(armed bool) {
	pause()
	if armed {
		bad()
	}
}

// keep passes reset a copy of the flags. Clearing the copy leaves the flag set.
func keep(st *flags) {
	st.on = true
	reset(*st)
	if st.on {
		bad()
	}
}

func reset(copy flags) { copy.on = false }

// through calls a method with a variadic parameter by its type. The first
// argument is the receiver, and the method tests the second.
func through(st, other *flags) {
	other.on = true
	(*flags).test(st, other)
}

func (r *flags) test(p *flags, rest ...int) {
	if p.on {
		bad()
	}
}

func bad()   {}
func pause() {}
