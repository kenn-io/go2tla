package values

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestTheModelStoresWhatGoStoresInMoreForms(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"integers of every width", (*box).widths, (*box).widthsControl},
		{"two variables in one declaration", (*box).twoInOneDeclaration, (*box).twoInOneDeclarationControl},
		{"continue with a label", (*box).labeledContinue, (*box).labeledContinueControl},
		{"a plus sign in front of a value", (*box).unaryPlus, (*box).unaryPlusControl},
		{"a struct literal without field names", (*box).positional, (*box).positionalControl},
		{"two objects made on one line", (*box).twoOnOneLine, (*box).twoOnOneLineControl},
		{"a mutex declared in the function", (*box).localMutex, (*box).localMutexControl},
		{"min and max inside each other", (*box).clamped, (*box).clampedControl},
		{"a sum that wraps around in 64 bits", (*box).wideSum, (*box).wideSumControl},
	})
}
