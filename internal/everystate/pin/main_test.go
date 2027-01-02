package main

import (
	"strings"
	"testing"
)

// Git for Windows checks text files out with CRLF by default.
func TestPinKeepsLineEndings(t *testing.T) {
	const was = "[tools.\"github:mattzcarey/everystate\"]\nversion = \"0.4.13\"\nplatforms = {}\n"
	const want = "[tools.\"github:mattzcarey/everystate\"]\nversion = \"0.4.14\"\nplatforms = {}\n"
	for name, ending := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
		t.Run(name, func(t *testing.T) {
			got := pin.ReplaceAllString(strings.ReplaceAll(was, "\n", ending), "${1}0.4.14${3}")
			if want := strings.ReplaceAll(want, "\n", ending); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}
