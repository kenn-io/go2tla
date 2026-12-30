package keys

import (
	"encoding/asn1"
	"fmt"
	"io"
	"net/http"
)

// Rerun makes a runner that holds the bytes and runs it on bytes of its
// own, which writes the bytes it holds.
func Rerun(b []byte) { (&Runner{Dst: b}).Run([]byte{1}) }

// State is a struct of the module with no methods.
type State struct{ N int }

// Decode passes the state on to a function that decodes into it.
func Decode(s *State) { decodeState(s) }

func decodeState(s *State) { _, _ = asn1.Unmarshal(nil, s) }

func (c *Counter) serve(http.ResponseWriter, *http.Request) { c.N++ }

// Serve registers a method value of the counter, which the mux runs.
func Serve(c *Counter) { http.DefaultServeMux.HandleFunc("/", c.serve) }

// Boxed brings Write along from the writer it embeds.
type Boxed = struct{ io.Writer }

// PrintBoxed passes a struct that embeds a writer to fmt.Fprint, which
// calls the Write of what the writer holds.
func PrintBoxed(w *Boxed) { printBoxed(w) }

func printBoxed(w *Boxed) { fmt.Fprint(w, "x") }

// Plain is a struct of no name.
type Plain = struct{ N int }

// DecodePlain passes the struct on to a function that decodes into it.
func DecodePlain(p *Plain) { decodePlain(p) }

func decodePlain(p *Plain) { _, _ = asn1.Unmarshal(nil, p) }
