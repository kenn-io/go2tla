package app

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

func check(run func(*box), rule func(*box) bool) modelcheck.Scenario[*box] {
	return modelcheck.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"a": run}, Rules: map[string]func(*box) bool{"Rule": rule}}
}

func two(s *box) bool   { return !s.done || s.n == 2 }
func seven(s *box) bool { return !s.done || s.n == 7 }

// Each helper gives the library a func that writes the bytes, by a shape
// other than a func parameter: Go leaves 7 in them, so a model that read
// the call would keep 2 and prove two.
func TestAFuncTheLibraryMayRunIsRefused(t *testing.T) {
	for name, test := range map[string]struct {
		run  func(*box)
		want string
	}{
		"variadic":        {(*box).variadic, "helper.Variadic is outside the package the check reads, and is given b"},
		"pointer":         {(*box).pointer, "helper.Pointer is outside the package the check reads, and is given b"},
		"boxed":           {(*box).boxed, "helper.Box is outside the package the check reads, and is given b"},
		"receiver":        {(*box).receiver, "helper.Receiver is outside the package the check reads, and is given b"},
		"channel":         {(*box).channel, "helper.Chan is outside the package the check reads, and is given b"},
		"generic":         {(*box).generic, "helper.Generic is outside the package the check reads, and is given b"},
		"reflected":       {(*box).reflected, "helper.Reflect is outside the package the check reads, and is given b"},
		"promoted":        {(*box).promoted, "helper.Promoted is outside the package the check reads, and is given b"},
		"methodIface":     {(*box).methodIface, "where it passes it to dep.Interface, which may call app/helper.editor.Apply"},
		"interfaceList":   {(*box).interfaceList, "given dep.Edit(edit), a func it may call through example.com/dep.Runner"},
		"anyLocal":        {(*box).anyLocal, "where it passes it to dep.Any, given edit, a func it may call through any"},
		"anyList":         {(*box).anyList, "where it passes it to dep.AnyList, given edit, a func it may call through any"},
		"boxAny":          {(*box).boxAny, "where it passes it to dep.BoxedAny, given edit, a func it may call through any"},
		"recvAny":         {(*box).recvAny, "where it passes it to r.Run, given edit, a func it may call through any"},
		"stored":          {(*box).stored, "where it passes it to dep.Store, which may call *app/other.Writer.Put"},
		"storedAny":       {(*box).storedAny, "where it passes it to dep.Any, given v, an any the check cannot tell the contents of"},
		"fieldStored":     {(*box).fieldStored, "where it passes it to dep.BoxedAny, given d, an any the check cannot tell the contents of"},
		"aliasStored":     {(*box).aliasStored, "where it passes it to dep.AnyList, given xs, an any the check cannot tell the contents of"},
		"paired":          {(*box).paired, "where it passes it to dep.Pairs, which may call *app/helper."},
		"embedded":        {(*box).embedded, "where it passes it to dep.Interface, which may call struct{app/helper.editor}.Apply"},
		"nestedApply":     {(*box).nestedApply, "where it passes it to dep.Nested, which may call app/helper.editor.Apply"},
		"narrowed":        {(*box).narrowed, "where it passes it to dep.WriteAny, which may call app/helper.scribbler.Write"},
		"genericApplied":  {(*box).genericApplied, "where it passes it to dep.GenericRunner, which may call app/helper.editor.Apply"},
		"channeled":       {(*box).channeled, "where it passes it to dep.ChanAny, given c, an any the check cannot tell the contents of"},
		"stored2":         {(*box).stored2, "where it passes it to dep.Store2, which may call"},
		"convertedAlias":  {(*box).convertedAlias, "where it passes it to dep.AnyList, given xs, an any the check cannot tell the contents of"},
		"keyStored":       {(*box).keyStored, "where it passes it to dep.Keys, which may call *app/helper."},
		"copied":          {(*box).copied, "where it passes it to dep.AnyList, given xs, an any the check cannot tell the contents of"},
		"dual":            {(*box).dual, "where it passes it to dep.Pairs, which may call *app/helper.dual.Apply"},
		"appendedAdapter": {(*box).appendedAdapter, "where it passes it to dep.InterfaceSlice, given dep.Edit(edit), a func it may call through example.com/dep.Runner"},
		"replaced":        {(*box).replaced, "where it passes it to dep.AnyList, given xs, an any the check cannot tell the contents of"},
		"nilChecked":      {(*box).nilChecked, "where it passes it to dep.Show, which may call app/helper.view.String"},
		"elementView":     {(*box).elementView, "where it passes it to fmt.Sprint, which may call app/helper.view.String"},
		"namedViews":      {(*box).namedViews, "where it passes it to fmt.Sprint, which may call app/helper.view.String"},
		"fieldViews":      {(*box).fieldViews, "where it passes it to fmt.Sprint, which may call app/helper.view.String"},
		"promotedRunner":  {(*box).promotedRunner, "where it passes it to w.Run, given dep.Edit(edit), a func it may call through example.com/dep.Runner"},
	} {
		b := fresh()
		test.run(b)
		if b.n != 7 {
			t.Fatalf("%s: Go gives %d", name, b.n)
		}
		_, err := check(test.run, two).Generate("X")
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: want %q, got: %v", name, test.want, err)
		}
	}
}

// A func written in the call is read where it is: one that only reads
// leaves the bytes as they were, and one that writes is seen to.
func TestAFuncWrittenInTheCallIsRead(t *testing.T) {
	b := fresh()
	(*box).literal(b)
	if b.n != 2 {
		t.Fatalf("Go gives %d", b.n)
	}
	check((*box).literal, two).Verify(t, "")
	check((*box).literal, seven).ExpectViolation(t, "", "Rule")
	b = fresh()
	(*box).literalEdit(b)
	if b.n != 7 {
		t.Fatalf("Go gives %d", b.n)
	}
	_, err := check((*box).literalEdit, two).Generate("X")
	if err == nil || !strings.Contains(err.Error(), "helper.LiteralEdit is outside the package the check reads, and is given b") {
		t.Errorf("want LiteralEdit refused, got: %v", err)
	}
}

// A method the call reaches only reads: one a wrapper promotes from a
// library value that holds no func, though the wrapper holds a hook, and
// UserAgent, which the policy knows to read the request, though the
// request has a GetBody field. Each is read as it was.
func TestAReceiverThatRunsNothingIsRead(t *testing.T) {
	for name, run := range map[string]func(*box){"counted": (*box).counted, "agent": (*box).agent} {
		b := fresh()
		run(b)
		if b.n != 2 {
			t.Fatalf("%s: Go gives %d", name, b.n)
		}
		check(run, two).Verify(t, "")
		check(run, seven).ExpectViolation(t, "", "Rule")
	}
}

// A value given to the library as an interface runs no code of the module
// that writes the bytes: a type of the module whose Apply only reads, a
// number given as any, and an any a decoder fills with values of its own.
// Each is read as it was.
func TestAnInterfaceThatRunsNothingIsRead(t *testing.T) {
	for name, run := range map[string]func(*box){"methodRead": (*box).methodRead, "described": (*box).described, "decodedAny": (*box).decodedAny, "describedValue": (*box).describedValue, "pulled": (*box).pulled, "wrapped": (*box).wrapped} {
		b := fresh()
		run(b)
		if b.n != 2 {
			t.Fatalf("%s: Go gives %d", name, b.n)
		}
		check(run, two).Verify(t, "")
		check(run, seven).ExpectViolation(t, "", "Rule")
	}
}

// An any given whole, whose contents the function cannot tell, is
// refused, though Go runs nothing it holds here: the library may.
func TestAnAnyOfUnknownContentsIsRefused(t *testing.T) {
	_, err := check((*box).describedAny, two).Generate("X")
	if want := "given v, an any the check cannot tell the contents of"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
}
