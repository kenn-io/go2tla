package keys

import "encoding/json"

// Proof is a struct of the module with no methods, which holds a slice.
type Proof struct {
	Sig  string
	Keys []string
}

// Digest passes the proof on to digest, which blanks its own copy's
// signature and marshals it, as a function that builds a transcript does.
func Digest(p Proof) int { return digest(p) }

func digest(p Proof) int {
	p.Sig = ""
	b, _ := json.Marshal(p)
	return len(b)
}

// Strip passes the proof on to strip, which writes into the slice the copy
// shares with the caller.
func Strip(p Proof) { strip(p) }

func strip(p Proof) { p.Keys[0] = "" }
