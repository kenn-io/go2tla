package tla

import "strings"

// TLA+ is read from top to bottom: a definition can use only what is above
// it, or an operator a RECURSIVE line above it names. Order writes the
// definitions of a generated module so that this holds, whatever order they
// were made in. Each definition goes after the ones it uses, and otherwise
// they keep their order. text holds whole definitions, each starting at the
// beginning of a line, with its comment lines above it and its other lines
// indented.
//
// A recursive operator needs only its RECURSIVE line above a use, and its
// definition goes below that use, so operators that use one another find each
// other. A definition that uses itself without such a line has no place. It
// stays as it is, and the checker names it.
func Order(text string) string {
	parts := definitions(text)
	defined := make(map[string]int, len(parts))
	declared := map[string]int{}
	for i, d := range parts {
		if d.recursive {
			declared[d.name] = i
		} else if d.name != "" {
			defined[d.name] = i
		}
	}
	var out strings.Builder
	out.Grow(len(text))
	placed := make([]bool, len(parts))
	var owed []int
	var place func(i int)
	place = func(i int) {
		if placed[i] {
			return
		}
		placed[i] = true
		d := parts[i]
		if at, ok := declared[d.name]; ok {
			place(at)
		}
		for name := range d.uses() {
			at, ok := defined[name]
			if line, recursive := declared[name]; recursive {
				place(line)
				owed = append(owed, at)
			} else if ok {
				place(at)
			}
		}
		out.WriteString(d.text)
	}
	for i := range parts {
		place(i)
		for len(owed) > 0 {
			next := owed[0]
			owed = owed[1:]
			place(next)
		}
	}
	return out.String()
}

type definition struct {
	name      string
	recursive bool // a RECURSIVE line, which declares the operator
	text      string
}

// definitions cuts text before each definition and the comments above it.
func definitions(text string) []definition {
	var all []definition
	start, comments := 0, -1
	var current definition
	for at := 0; at < len(text); {
		end := len(text)
		if n := strings.IndexByte(text[at:], '\n'); n >= 0 {
			end = at + n + 1
		}
		line := text[at:end]
		if strings.HasPrefix(line, `\*`) {
			if comments < 0 {
				comments = at
			}
		} else {
			if name, recursive, ok := defines(line); ok {
				from := at
				if comments >= 0 {
					from = comments
				}
				if from > start {
					current.text = text[start:from]
					all = append(all, current)
				}
				start, current = from, definition{name: name, recursive: recursive}
			}
			comments = -1
		}
		at = end
	}
	if start < len(text) {
		current.text = text[start:]
		all = append(all, current)
	}
	return all
}

// defines reads the name a line starts to define or to declare.
func defines(line string) (name string, recursive, ok bool) {
	rest, recursive := strings.CutPrefix(line, "RECURSIVE ")
	rest = strings.TrimPrefix(rest, "LOCAL ")
	start, end, found := NextIdent(rest, 0)
	if !found || start != 0 || end == 0 {
		return "", false, false
	}
	name, rest = rest[:end], rest[end:]
	if recursive {
		return name, true, true
	}
	if strings.HasPrefix(rest, "(") {
		closing := Closing(rest, 0)
		if closing < 0 {
			return "", false, false
		}
		rest = rest[closing+1:]
	}
	return name, false, strings.HasPrefix(strings.TrimLeft(rest, " \t"), "==")
}

// uses yields the identifiers in the definition, outside its comments.
func (d *definition) uses() func(func(string) bool) {
	return func(yield func(string) bool) {
		for line := range strings.Lines(d.text) {
			if strings.HasPrefix(strings.TrimLeft(line, " "), `\*`) {
				continue
			}
			for i := 0; ; {
				start, end, ok := NextIdent(line, i)
				if !ok || start == end {
					break
				}
				if name := line[start:end]; name != d.name && !yield(name) {
					return
				}
				i = end
			}
		}
	}
}

// DefinitionAt gives the name of the definition a line of a module is in,
// counting lines from 1, or "". A definition starts at the beginning of a line.
func DefinitionAt(module string, line int) string {
	name, n := "", 0
	for text := range strings.Lines(module) {
		if n++; n > line {
			break
		}
		if at, recursive, ok := defines(text); ok && !recursive {
			name = at
		}
	}
	return name
}
