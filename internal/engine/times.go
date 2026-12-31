package engine

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/tla"
)

// A time in a state the checker prints: the span after its origin, and the
// origin (see internal/extract/times.go).
var heldTime = regexp.MustCompile(`\[at \|-> <<(-?\d+), (\d+), (\d+)>>, by \|-> <<"([^"]*)", (\d+), "(mono|wall|added)">>\]`)

// unknownValue finds a number or a text the model does not know in what the
// checker says, with what gave it.
var unknownValue = regexp.MustCompile(`\[unknown \|-> \\?"([^"\\]*)\\?"\]`)

// wideNumber finds an integer past 32 bits in a state or a message (see
// internal/extract/wideints.go).
var wideNumber = regexp.MustCompile(`\[unknown \|-> <<(-?\d+), (\d+), (\d+)>>\]`)

// readableNumbers writes such integers in digits.
func readableNumbers(text string) string {
	return wideNumber.ReplaceAllStringFunc(text, func(held string) string {
		m := wideNumber.FindStringSubmatch(held)
		return extract.WideNumber(m[1], m[2], m[3])
	})
}

// readableTimes writes the times in a state's text for people: one the
// program computed as a date, and a reading of the clock by who read it,
// where, and how far the time is from it. It leaves out what the model knows
// of the clock, which is not part of the program.
func readableTimes(p *extract.Program, text string) string {
	text = p.PrintedTypes(text)
	const clock = `"goClock" :> `
	if at := strings.Index(text, clock); at >= 0 {
		// The bounds are a function in parentheses, or <<>> before the first
		// comparison.
		end := at + len(clock)
		if strings.HasPrefix(text[end:], "<<>>") {
			end += len("<<>>")
		} else {
			end = tla.Closing(text, end) + 1
		}
		if end > at {
			before, after := strings.TrimSuffix(text[:at], " @@ "), text[end:]
			if len(before) < at {
				text = before + after
			} else {
				text = before + strings.TrimPrefix(after, " @@ ")
			}
		}
	}
	return heldTime.ReplaceAllStringFunc(text, func(held string) string {
		m := heldTime.FindStringSubmatch(held)
		var n [4]int64
		for i, digits := range []string{m[1], m[2], m[3], m[5]} {
			var err error
			if n[i], err = strconv.ParseInt(digits, 10, 64); err != nil {
				return held
			}
		}
		days, seconds, nanos, pc := n[0], n[1], n[2], n[3]
		if m[4] == "" && pc == 0 {
			at := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(days)).Add(time.Duration(seconds)*time.Second + time.Duration(nanos))
			return at.Format(time.RFC3339Nano)
		}
		reading := "a time another package gave"
		switch {
		case m[4] == "?":
			reading = "a clock reading"
		case m[4] != "*":
			who := m[4]
			if who == "" {
				who = "Setup"
			}
			reading = "the clock reading of " + who
			if at, ok := p.PosAt(m[4], int(pc)); ok {
				reading += " at " + at.String()
			}
		}
		if days > -100_000 && days < 100_000 {
			if d := time.Duration(days)*24*time.Hour + time.Duration(seconds)*time.Second + time.Duration(nanos); d != 0 {
				reading += " " + signed(d)
			}
		}
		return "<" + reading + ">"
	})
}

// signed writes a duration with its sign, as +1m0s.
func signed(d time.Duration) string {
	if d > 0 {
		return "+" + d.String()
	}
	return d.String()
}
