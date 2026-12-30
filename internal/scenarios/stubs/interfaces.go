package stubs

type source[T any] interface{ Read() T }

func readNumber(s source[int]) int { return s.Read() }

func (r *reader) readText() {
	var s source[string]
	if s.Read() == "seven" {
		r.got = 7
	}
}
