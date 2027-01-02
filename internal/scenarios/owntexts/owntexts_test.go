package owntexts

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func is1(p *page) bool { return p.got == 0 || p.got == 1 }
func is2(p *page) bool { return p.got == 0 || p.got == 2 }

// A text keeps what it says, also where the model has the same letters for an
// operator.
func TestATextIsNoSyntax(t *testing.T) {
	scenariotest.Results(t, fresh, func(p *page) int { return p.got }, "AsGo", "Otherwise", []scenariotest.ResultCase[*page, int]{
		{"the length of a call", (*page).madeLength, 2, is2, is1},
		{"any length", (*page).anyLength, 2, is2, is1},
		{"one text twice", (*page).itself, 1, is1, is2},
		{"beside an unknown duration", (*page).beside, 2, is2, is1},
		{"names of operators", (*page).operators, 2, is2, is1},
	})
}
