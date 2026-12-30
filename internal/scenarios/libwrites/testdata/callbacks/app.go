// Package app holds scenarios that call helper, which gives the library
// funcs to run on the scenario's bytes.
package app

import (
	"net/http"
	"strings"

	"app/helper"
	"app/other"
	"example.com/dep"
)

type box struct {
	n    int
	done bool
	r    *http.Request
}

func fresh() *box {
	return &box{r: &http.Request{Header: http.Header{"User-Agent": {"a"}, "Accept": {"b"}}}}
}

func (s *box) variadic()    { b := []byte{2}; helper.Variadic(b); s.n = int(b[0]); s.done = true }
func (s *box) pointer()     { b := []byte{2}; helper.Pointer(b); s.n = int(b[0]); s.done = true }
func (s *box) boxed()       { b := []byte{2}; helper.Box(b); s.n = int(b[0]); s.done = true }
func (s *box) receiver()    { b := []byte{2}; helper.Receiver(b); s.n = int(b[0]); s.done = true }
func (s *box) channel()     { b := []byte{2}; helper.Chan(b); s.n = int(b[0]); s.done = true }
func (s *box) generic()     { b := []byte{2}; helper.Generic(b); s.n = int(b[0]); s.done = true }
func (s *box) reflected()   { b := []byte{2}; helper.Reflect(b); s.n = int(b[0]); s.done = true }
func (s *box) literal()     { b := []byte{2}; helper.Literal(b); s.n = int(b[0]); s.done = true }
func (s *box) literalEdit() { b := []byte{2}; helper.LiteralEdit(b); s.n = int(b[0]); s.done = true }
func (s *box) promoted()    { b := []byte{2}; helper.Promoted(b); s.n = int(b[0]); s.done = true }
func (s *box) counted()     { b := []byte{2}; helper.Counted(b); s.n = int(b[0]); s.done = true }
func (s *box) agent() {
	helper.Agent(s.r)
	s.n = len(s.r.Header)
	s.done = true
}

func (s *box) methodIface() { b := []byte{2}; helper.MethodIface(b); s.n = int(b[0]); s.done = true }
func (s *box) methodRead()  { b := []byte{2}; helper.MethodRead(b); s.n = int(b[0]); s.done = true }
func (s *box) interfaceList() {
	b := []byte{2}
	helper.InterfaceList(b)
	s.n = int(b[0])
	s.done = true
}
func (s *box) anyLocal()  { b := []byte{2}; helper.AnyLocal(b); s.n = int(b[0]); s.done = true }
func (s *box) anyList()   { b := []byte{2}; helper.AnyList(b); s.n = int(b[0]); s.done = true }
func (s *box) boxAny()    { b := []byte{2}; helper.BoxAny(b); s.n = int(b[0]); s.done = true }
func (s *box) recvAny()   { b := []byte{2}; helper.RecvAny(b); s.n = int(b[0]); s.done = true }
func (s *box) described() { b := []byte{2}; helper.Described(b); s.n = int(b[0]); s.done = true }
func (s *box) stored() {
	b := []byte{2}
	helper.Stored(b, other.Writer{})
	s.n = int(b[0])
	s.done = true
}
func (s *box) describedAny() {
	b := []byte{2}
	helper.DescribedAny(b, 3)
	s.n = int(b[0])
	s.done = true
}
func (s *box) decodedAny() {
	b := []byte{'2'}
	helper.DecodedAny(b)
	s.n = int(b[0] - '0')
	s.done = true
}
func (s *box) storedAny()   { b := []byte{2}; helper.StoredAny(b); s.n = int(b[0]); s.done = true }
func (s *box) fieldStored() { b := []byte{2}; helper.FieldStored(b); s.n = int(b[0]); s.done = true }
func (s *box) aliasStored() { b := []byte{2}; helper.AliasStored(b); s.n = int(b[0]); s.done = true }
func (s *box) embedded()    { b := []byte{2}; helper.Embedded(b); s.n = int(b[0]); s.done = true }
func (s *box) nestedApply() { b := []byte{2}; helper.NestedApply(b); s.n = int(b[0]); s.done = true }
func (s *box) narrowed()    { b := []byte{2}; helper.Narrowed(b); s.n = int(b[0]); s.done = true }
func (s *box) genericApplied() {
	b := []byte{2}
	helper.GenericApplied(b)
	s.n = int(b[0])
	s.done = true
}
func (s *box) channeled() { b := []byte{2}; helper.Channeled(b); s.n = int(b[0]); s.done = true }
func (s *box) stored2() {
	b := []byte{2}
	helper.Stored2(b, other.NewSink2())
	s.n = int(b[0])
	s.done = true
}
func (s *box) describedValue() {
	b := []byte{2}
	helper.DescribedValue(b)
	s.n = int(b[0])
	s.done = true
}
func (s *box) paired() {
	b := []byte{2}
	helper.Paired(b, dep.Pair{R: helper.EditRunner()})
	s.n = int(b[0])
	s.done = true
}
func (s *box) pulled() {
	b := []byte{2}
	helper.Pulled(strings.NewReader("2"))
	s.n = int(b[0])
	s.done = true
}
func (s *box) wrapped() { b := []byte{2}; _ = helper.Wrapped(b); s.n = int(b[0]); s.done = true }
func (s *box) convertedAlias() {
	b := []byte{2}
	helper.ConvertedAlias(b)
	s.n = int(b[0])
	s.done = true
}
func (s *box) keyStored() { b := []byte{2}; helper.KeyStored(b); s.n = int(b[0]); s.done = true }
func (s *box) copied()    { b := []byte{2}; helper.Copied(b); s.n = int(b[0]); s.done = true }
func (s *box) dual()      { b := []byte{2}; helper.Dual(b); s.n = int(b[0]); s.done = true }
func (s *box) promotedRunner() {
	b := []byte{2}
	helper.PromotedRunner(b)
	s.n = int(b[0])
	s.done = true
}
func (s *box) appendedAdapter() {
	b := []byte{2}
	helper.AppendedAdapter(b)
	s.n = int(b[0])
	s.done = true
}
func (s *box) replaced()    { b := []byte{2}; helper.Replaced(b); s.n = int(b[0]); s.done = true }
func (s *box) nilChecked()  { b := []byte{2}; helper.NilChecked(b); s.n = int(b[0]); s.done = true }
func (s *box) elementView() { b := []byte{2}; helper.ElementView(b); s.n = int(b[0]); s.done = true }
func (s *box) namedViews()  { b := []byte{2}; helper.NamedViews(b); s.n = int(b[0]); s.done = true }
func (s *box) fieldViews()  { b := []byte{2}; helper.FieldViews(b); s.n = int(b[0]); s.done = true }
