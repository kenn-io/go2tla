package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"math/big"
	"testing"

	"example.com/dep"
	"go.kenn.io/go2tla"
)

// shelf holds values the code reads by a part of them.
type shelf struct {
	same  bool
	rack  *dep.Rack
	tally *dep.Mark
	key   *ecdsa.PublicKey
}

func stocked() *shelf {
	s := &shelf{rack: &dep.Rack{}, tally: &dep.Mark{}, key: keyOn(elliptic.P256())}
	s.rack.First.Count.Tallied = 1
	return s
}

func keyOn(c elliptic.Curve) *ecdsa.PublicKey {
	return &ecdsa.PublicKey{Curve: c, X: big.NewInt(1), Y: big.NewInt(1)}
}

// bent is a curve that changes the coordinates it is given.
type bent struct{ *elliptic.CurveParams }

func (b bent) Params() *elliptic.CurveParams { return &elliptic.CurveParams{N: big.NewInt(7)} }
func (b bent) ScalarMult(x, y *big.Int, k []byte) (*big.Int, *big.Int) {
	x.SetInt64(5)
	return big.NewInt(1), big.NewInt(1)
}

func (b bent) ScalarBaseMult(k []byte) (*big.Int, *big.Int)     { return big.NewInt(1), big.NewInt(1) }
func (b bent) Add(x1, y1, x2, y2 *big.Int) (*big.Int, *big.Int) { return big.NewInt(1), big.NewInt(1) }

func sameOn(s *shelf) bool    { return !modelcheck.Done("a") || s.same }
func changedOn(s *shelf) bool { return !modelcheck.Done("a") || !s.same }

// A library writes a value as a whole, or behind the slice Go makes for a
// variadic parameter. The code reads a part of the value.
func TestAWriteOfWhatHoldsWhatTheCodeReads(t *testing.T) {
	for name, test := range map[string]struct{ writes, reads func(*shelf) }{
		"whole": {
			func(s *shelf) { s.rack.Clear(); s.same = s.rack.First.Count.Tallied == 1 },
			func(s *shelf) { s.rack.Look(); s.same = s.rack.First.Count.Tallied == 1 },
		},
		"row": {
			func(s *shelf) { s.rack.Swap(); s.same = s.rack.First.Count.Tallied == 1 },
			func(s *shelf) { s.rack.Look(); s.same = s.rack.First.Count.Tallied == 1 },
		},
		"type parameter": {
			func(s *shelf) { dep.SetTo(s.rack, dep.Rack{}); s.same = s.rack.First.Count.Tallied == 1 },
			func(s *shelf) { s.rack.Look(); s.same = s.rack.First.Count.Tallied == 1 },
		},
		"variadic": {
			func(s *shelf) { dep.Each(s.tally); s.same = s.tally.Tallied == 0 },
			func(s *shelf) { dep.Sum(s.tally); s.same = s.tally.Tallied == 0 },
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := stocked()
			if test.writes(s); s.same {
				t.Fatal("Go did not change the value")
			}
			for _, follow := range modes {
				err := scenario(follow, stocked, test.writes, sameOn).Check(t.Context(), "")
				refused(t, err)
			}
			reads(t, stocked, test.reads, sameOn, changedOn)
		})
	}
}

// A curve of the package that changes what it is given stops a check that
// verifies with it.
func TestACurveThatWrites(t *testing.T) {
	run := func(s *shelf) {
		ecdsa.Verify(s.key, []byte("hash"), big.NewInt(1), big.NewInt(1))
		s.same = s.key.X.Sign() == 1 && s.key.X.IsInt64() && s.key.X.Int64() == 1
	}
	setup := func() *shelf { s := stocked(); s.key = keyOn(bent{}); return s }
	s := setup()
	if run(s); s.same {
		t.Fatal("Go did not change the key")
	}
	for _, follow := range modes {
		refused(t, scenario(follow, setup, run, sameOn).Check(t.Context(), ""))
	}
	verify := func(s *shelf) {
		s.same = !ecdsa.Verify(s.key, nil, big.NewInt(1), big.NewInt(1)) || s.tally.Tallied == 0
	}
	scenario(false, stocked, verify, sameOn).Verify(t, "")
}
