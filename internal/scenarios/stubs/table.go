package stubs

import (
	"sort"
	"strings"
)

var statuses = []string{"open"}

type queryer interface{ query(...any) }

func (b *box) query(args ...any) {
	values, ok := args[0].([]string)
	if ok {
		b.text = values[0]
		values[0] = "closed"
	}
}

func (b *box) passSlice() {
	_ = strings.Join(statuses, ",")
	var db queryer = b
	db.query(statuses)
	b.ok = b.text == "open" && statuses[0] == "closed"
}

var atInit = sort.StringSlice{"open"}
var atDeclaration = sort.StringSlice{"open"}
var _ = closeTable(atDeclaration)

func init()    { prepare() }
func prepare() { closeTable(atInit) }

func closeTable(args ...any) bool {
	if values, ok := args[0].(sort.StringSlice); ok {
		values[0] = "closed"
	}
	return true
}

func (b *box) afterInit()        { b.ok = atInit[0] == "closed" }
func (b *box) afterDeclaration() { b.ok = atDeclaration[0] == "closed" }

var afterSetup = sort.StringSlice{"open"}

func (b *box) closeAfterSetup() {
	closeTable(afterSetup)
	b.ok = afterSetup[0] == "closed"
}
