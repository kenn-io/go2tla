// Package owntexts holds the fixtures for texts of a program that look like the
// syntax of the model.
package owntexts

import (
	"sync"
	"time"
)

type page struct {
	mu   sync.Mutex
	text string
	got  int
}

func fresh() *page { return &page{} }

// compare writes one text and compares it with another.
func (p *page) compare(text, with string) {
	p.mu.Lock()
	p.text = text
	if p.text == with {
		p.got = 1
	} else {
		p.got = 2
	}
	p.mu.Unlock()
}

// The model writes the first of each pair for something of its own, and
// changes it to the second.
func (p *page) madeLength() { p.compare("GoGapMade(s.me, 1)", "GoGapAny") }
func (p *page) anyLength()  { p.compare("GoGapAny", "GoGapMade(s.me, 1)") }
func (p *page) itself()     { p.compare("GoGapMade(s.me, 1)", "GoGapMade(s.me, 1)") }

// parsed does so beside a duration the check does not know.
func (p *page) parsed(text string) {
	d, _ := time.ParseDuration(text)
	if d > time.Second {
		p.compare("GoGapMade(s.me, 1)", "GoGapAny")
	} else {
		p.compare("GoGapAny", "GoGapMade(s.me, 1)")
	}
}

func (p *page) beside() { p.parsed(p.text) }

// operators holds the names of operators that are in a model only where the
// code needs them.
func (p *page) operators() {
	p.compare("GoTimerRestart( !.n GoRanges GoIs( GoDrop( GoHalt( GoTimers GoChannels GoDoneChannels GoAsWalk( GoShares GoOwnUnwrap GoRunsGoKept", "")
}
