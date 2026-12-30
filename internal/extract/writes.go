package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/effects"
	"go.kenn.io/go2tla/internal/process"
)

// The outside call policy assumes a call does not change the shared values
// it is given, as a slice, a map or a pointer to a struct of another
// package: most calls read what they are given. Where a call does write
// into one, the model would miss the write, so these are refused:
//
//   - a function whose source is in the scenario's module, and whose body
//     writes through the parameter it is given the value in, or passes it
//     on to another function of the module unless that function only
//     reads it (see readonly.go);
//   - a function or method listed as a writer, as
//     slices.Sort, which sorts what it is given in place;
//   - a method named Read or ReadAt given a []byte, which it fills;
//   - for a call outside the module, a value of the scenario's own package
//     passed by pointer, or a value written &x, which a call is given to
//     write into.
//
// A stub covers a call that writes.

// A libraryRule describes either a writer or an exception to the
// conservative checks for reads and shared results. A writer changes
// operand first (-1 for the receiver), and every later one if rest is set.
type libraryRule struct {
	first int
	rest  bool
	fill  fillKind
	kind  ruleKind
}

type ruleKind uint8

const (
	writer ruleKind = iota
	unlisted
	readsReceiver
	readsSlice
	shallowCopy
	freshResult
)

// A filler writes a value the policy makes up, as it makes up a result.
// A filler that takes a reader as its first argument also changes that
// reader as it reads from it (see readFrom).
type fillKind uint8

const (
	noFill fillKind = iota
	fillValue
	fillFromReader
)

// ruleFor classifies library calls by their effects. Unknown calls are
// distinct from writers of argument zero.
func ruleFor(name string) libraryRule {
	switch name {
	case "bytes.Buffer.Available", "bytes.Buffer.Cap", "bytes.Buffer.Len", "bytes.Buffer.String",
		"bytes.Reader.Len", "bytes.Reader.Size",
		"crypto/ecdsa.PrivateKey.Bytes", "crypto/ecdsa.PrivateKey.ECDH", "crypto/ecdsa.PrivateKey.Equal",
		"crypto/ecdsa.PrivateKey.Public", "crypto/ecdsa.PublicKey.Bytes", "crypto/ecdsa.PublicKey.ECDH",
		"crypto/ecdsa.PublicKey.Equal",
		"encoding/base64.Encoding.AppendEncode", "encoding/base64.Encoding.DecodeString",
		"encoding/base64.Encoding.DecodedLen", "encoding/base64.Encoding.EncodeToString",
		"encoding/base64.Encoding.EncodedLen",
		"net/http.Header.Clone", "net/http.Header.Get", "net/http.Header.Values", "net/http.Header.Write",
		"net/http.Header.WriteSubset", "net/http.Request.BasicAuth", "net/http.Request.Context",
		"net/http.Request.Cookie", "net/http.Request.Cookies", "net/http.Request.Referer",
		"net/http.Request.UserAgent",
		"net/url.URL.EscapedFragment", "net/url.URL.EscapedPath", "net/url.URL.Hostname",
		"net/url.URL.IsAbs", "net/url.URL.Port", "net/url.URL.Query", "net/url.URL.Redacted",
		"net/url.URL.RequestURI", "net/url.URL.String", "net/url.Values.Encode", "net/url.Values.Get",
		"net/url.Values.Has",
		"sort.Float64Slice.Len", "sort.Float64Slice.Less", "sort.Float64Slice.Search", "sort.IntSlice.Len",
		"sort.IntSlice.Less", "sort.IntSlice.Search", "sort.StringSlice.Len", "sort.StringSlice.Less",
		"sort.StringSlice.Search",
		"strings.Reader.Len", "strings.Reader.Size":
		return libraryRule{kind: readsReceiver}
	case "bytes.Cut", "bytes.CutPrefix", "bytes.CutSuffix", "bytes.Equal", "bytes.Repeat", "bytes.ToLower",
		"bytes.ToUpper", "bytes.Trim", "bytes.TrimFunc", "bytes.TrimLeft", "bytes.TrimLeftFunc",
		"bytes.TrimPrefix", "bytes.TrimRight", "bytes.TrimRightFunc", "bytes.TrimSpace",
		"bytes.TrimSuffix",
		"crypto/ed25519.Sign",
		"encoding/asn1.Unmarshal", "encoding/asn1.UnmarshalWithParams",
		"encoding/pem.Decode",
		"regexp.Regexp.Find", "regexp.Regexp.ReplaceAll", "regexp.Regexp.ReplaceAllFunc",
		"regexp.Regexp.ReplaceAllLiteral",
		"slices.Clip", "slices.Grow":
		return libraryRule{kind: readsSlice}
	// The copies still share any pointers in the elements.
	case "bytes.Clone", "maps.Clone", "slices.Clone", "strings.Clone":
		return libraryRule{kind: shallowCopy}
	// Decoded keys, encoded bytes and replacements all use new buffers.
	case "bytes.Replace", "bytes.ReplaceAll",
		"crypto/tls.X509KeyPair",
		"encoding/json.Marshal", "encoding/json.MarshalIndent",
		"encoding/json/v2.Marshal",
		"encoding/xml.Marshal", "encoding/xml.MarshalIndent",
		"github.com/fxamacker/cbor/v2.Marshal",
		"google.golang.org/protobuf/proto.Marshal":
		return libraryRule{kind: freshResult}
	case "maps.Copy", "maps.DeleteFunc", "maps.Insert",
		"slices.Compact", "slices.CompactFunc", "slices.Delete", "slices.DeleteFunc", "slices.Insert",
		"slices.Replace", "slices.Reverse", "slices.Sort", "slices.SortFunc", "slices.SortStableFunc",
		"sort.Float64s", "sort.Ints", "sort.Slice", "sort.SliceStable", "sort.Sort", "sort.Stable",
		"sort.Strings":
		return libraryRule{first: 0}
	case "sort.Float64Slice.Sort", "sort.Float64Slice.Swap", "sort.IntSlice.Sort", "sort.IntSlice.Swap",
		"sort.StringSlice.Sort", "sort.StringSlice.Swap":
		return libraryRule{first: -1}
	case "encoding/json/v2.UnmarshalRead", "io.ReadAtLeast", "io.ReadFull":
		return libraryRule{first: 1, fill: fillFromReader}
	// CopyBuffer can change all three arguments.
	case "io.CopyBuffer", "math/rand.Shuffle", "math/rand/v2.Shuffle":
		return libraryRule{first: 0, rest: true}
	case "encoding/binary.Read":
		return libraryRule{first: 2, fill: fillFromReader}
	case "crypto/rand.Read",
		"encoding/binary.bigEndian.PutUint16", "encoding/binary.bigEndian.PutUint32",
		"encoding/binary.bigEndian.PutUint64", "encoding/binary.littleEndian.PutUint16",
		"encoding/binary.littleEndian.PutUint32", "encoding/binary.littleEndian.PutUint64",
		"encoding/gob.Decoder.Decode",
		"encoding/json.Decoder.Decode",
		"encoding/xml.Decoder.Decode":
		return libraryRule{first: 0, fill: fillValue}
	case "encoding/json.Unmarshal", "encoding/json/v2.Unmarshal", "encoding/json/v2.UnmarshalDecode",
		"encoding/xml.Unmarshal", "github.com/fxamacker/cbor/v2.DecMode.Unmarshal":
		return libraryRule{first: 1, fill: fillValue}
	case "fmt.Scanf", "fmt.Sscan", "fmt.Sscanln":
		return libraryRule{first: 1, rest: true, fill: fillValue}
	case "fmt.Sscanf":
		return libraryRule{first: 2, rest: true, fill: fillValue}
	case "fmt.Fscan", "fmt.Fscanln":
		return libraryRule{first: 1, rest: true, fill: fillFromReader}
	case "fmt.Fscanf":
		return libraryRule{first: 2, rest: true, fill: fillFromReader}
	case "database/sql.Row.Scan", "database/sql.Rows.Scan", "fmt.Scan", "fmt.Scanln":
		return libraryRule{first: 0, rest: true, fill: fillValue}
	}
	return libraryRule{kind: unlisted}
}

// at reports whether the writer writes into the operand at index.
func (w libraryRule) at(index int) bool {
	return w.kind == writer && (index == w.first || w.rest && index > w.first)
}

// fillsInto reports a writer that fills its operand at index, of type t.
func (w libraryRule) fillsInto(fn *types.Func, t types.Type, index int) bool {
	return w.fill != noFill && w.at(index) || fills(fn, t, index) || scansInto(fn, index)
}

// writesArgument is the read tests' conservative rule for a method
// given a tracked argument, even when its type is unknown.
func (w libraryRule) writesArgument(m *types.Func, index int) bool {
	return w.at(index) || scansInto(m, index) || index == 0 && writesFirst(m.Name())
}

func writesFirst(name string) bool {
	return name == "Read" || name == "ReadAt" || name == "Decode"
}

// scansInto reports an operand of a method Scan(dest ...any) error of an
// interface, which fills each pointer it is given with a column of a row,
// as pgx.Row and the interfaces code declares over it do.
func scansInto(fn *types.Func, index int) bool {
	sig := fn.Signature()
	if index < 0 || fn.Name() != "Scan" || sig.Recv() == nil || !types.IsInterface(sig.Recv().Type()) || !sig.Variadic() || sig.Params().Len() != 1 {
		return false
	}
	elem := sig.Params().At(0).Type().(*types.Slice).Elem()
	i, ok := elem.Underlying().(*types.Interface)
	return ok && i.Empty() && sig.Results().Len() == 1 && isError(sig.Results().At(0).Type())
}

// writerKey names a library function or method for ruleFor.
func writerKey(fn *types.Func) string {
	if fn.Pkg() == nil {
		return ""
	}
	path := fn.Pkg().Path()
	if recv := fn.Signature().Recv(); recv != nil {
		of, _ := receiverOf(recv)
		named, ok := types.Unalias(of).(*types.Named)
		if !ok {
			return ""
		}
		return path + "." + named.Obj().Name() + "." + fn.Name()
	}
	return path + "." + fn.Name()
}

// fills reports a Read or ReadAt method given a []byte at index.
func fills(fn *types.Func, t types.Type, index int) bool {
	if index < 0 || fn.Signature().Recv() == nil || (fn.Name() != "Read" && fn.Name() != "ReadAt") {
		return false
	}
	s, ok := t.Underlying().(*types.Slice)
	if !ok {
		return false
	}
	b, ok := s.Elem().Underlying().(*types.Basic)
	return ok && b.Kind() == types.Byte
}

// writes says how the call may write into e, the operand at index (-1 for
// what a method is called on), or "" where the policy assumes it does not.
func (l *lowerer) writes(fn *types.Func, e ast.Expr, index int) string {
	if l.freshValue(fn, e, index) {
		return ""
	}
	t := l.info.TypeOf(e)
	shared := "which reaches values the scenario shares, so the check cannot know what the call changes"
	if fn == nil {
		return shared
	}
	// A function of the module is read for what it writes, which says more
	// than how it is called.
	if at, read := l.writtenThrough(fn, index); read {
		if at != "" {
			// One that stores only to fields of what the pointer points to
			// is filled there (see fill).
			if len(l.ownFields(fn, index)) > 0 {
				return ""
			}
			return "which " + l.calleeName(fn) + " writes into " + at + ", so the check cannot know what it holds after"
		}
		if fills(fn, t, index) {
			return "which " + l.calleeName(fn) + " fills, so the check cannot follow what it holds after"
		}
		return ""
	}
	// A writer whose operand the policy fills with a value it makes up.
	w := ruleFor(writerKey(fn))
	if w.fillsInto(fn, t, index) {
		if why := l.unfillable(e); why != "" {
			return "which " + l.calleeName(fn) + " writes into, and " + why
		}
		return ""
	}
	if w.at(index) {
		return "which " + l.calleeName(fn) + " writes into, so the check cannot follow what it holds after"
	}
	// A library call whose result may share a slice it is given may write
	// into that slice's room, as an Append function does, unless it is
	// known to read, gives back new memory, or the slice is the function's
	// own.
	if l.sliceWriter(fn, t, index) && !l.ownedSlice(e) {
		return "which " + l.calleeName(fn) + " may write into, as what it gives back may share it, so the check cannot follow what it holds after"
	}
	// The rules below take a library to read what it is given. A check that
	// follows library source knows what its values hold, so it takes only a
	// listed call to do that. A reader a listed call fills from moves on as
	// it is read. One held in an interface is judged where the call runs.
	reader := w.fill == fillFromReader && index == 0 && !types.IsInterface(t)
	if l.plan != nil && (w.kind == unlisted || reader) && !l.newMemory(e) {
		return shared
	}
	if w.fill == fillFromReader && index == 0 && !types.IsInterface(t) && l.pkg.Effects != nil {
		// The call reads from it, which moves it on.
		if m, s := l.pkg.Effects.MethodOf(t, effects.Run{Method: "Read"}); m != nil && m.Pkg() != nil && !l.inModule(m.Pkg().Path()) {
			mem := l.memory(e, false)
			l.memoryUse().narrow(&mem)
			if why := memoryChange(mem, s, 0, l.calleeName(m), false); why != "" {
				return "which " + l.calleeName(fn) + " reads from, " + why
			}
		}
	}
	if l.keeps(fn, e, index) {
		return ""
	}
	if index < 0 && l.newLibraryValue(e) {
		// A method of a library called on a value made where it is called,
		// as (&net.ListenConfig{}).Listen, changes only that value.
		return ""
	}
	if u, ok := ast.Unparen(e).(*ast.UnaryExpr); ok && u.Op == token.AND {
		return shared
	}
	if named := pointedType(t); named != nil && named.Obj().Pkg() == l.pkg.Pkg {
		return shared
	}
	return ""
}

// newMemory reports memory made for the call that leads to none the scenario
// holds: such a literal, or a new slice of a basic type as []byte(text),
// whose elements have no methods the call could run.
func (l *lowerer) newMemory(e ast.Expr) bool {
	if l.newLibraryValue(e) {
		return true
	}
	s, ok := l.info.TypeOf(e).Underlying().(*types.Slice)
	if !ok {
		return false
	}
	_, basic := types.Unalias(s.Elem()).(*types.Basic)
	return basic && l.info.makesSlice(e)
}

// newLibraryValue reports e, a literal of a struct type of a library
// outside the module or its address, written where it is used, each of
// whose elements is nil, a constant, or a value that reaches nothing the
// scenario shares, of no type of the module with methods, and put in no
// interface, func or channel field, whose code the method may run. No
// other value holds it, so a call that changes it changes nothing the
// scenario holds.
func (l *lowerer) newLibraryValue(e ast.Expr) bool {
	e = ast.Unparen(e)
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = ast.Unparen(u.X)
	}
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return false
	}
	named, ok := types.Unalias(l.info.TypeOf(lit)).(*types.Named)
	if !ok || named.Obj().Pkg() == nil || l.inModule(named.Obj().Pkg().Path()) {
		return false
	}
	st, ok := named.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i, elt := range lit.Elts {
		field, elt := literalField(l.info, st, i, elt)
		if field == nil {
			return false
		}
		tv := l.info.value(elt)
		if tv.IsNil() {
			continue
		}
		// A value put in an interface, a func or a channel field, as a
		// client's Transport, is code the method may run.
		switch field.Type().Underlying().(type) {
		case *types.Interface, *types.Signature, *types.Chan:
			return false
		}
		if moduleMethods(namedOf(tv.Type), l.inModule) {
			return false
		}
		if tv.Value == nil && l.reaches(tv.Type, nil) != "" {
			return false
		}
	}
	return true
}

// moduleMethods includes methods with a pointer receiver.
func moduleMethods(named *types.Named, inModule func(string) bool) bool {
	return named != nil && named.Obj().Pkg() != nil && inModule(named.Obj().Pkg().Path()) && types.NewMethodSet(types.NewPointer(named)).Len() > 0
}

// keeps reports a pointer given to a function of a library outside the
// module that the policy takes the call to read, or to keep, and not to
// write through:
//
//   - &x or &T{...} of a value of another package's type, as
//     &key.PublicKey given to x509.CreateCertificate;
//   - a value of the package given where the function takes an interface
//     with methods and keeps it, as retains says: an option, or a logger
//     made around a handler. The library may call its methods later, which
//     the check does not follow.
//
// A pointer given to a decoder, as toml.Decode(data, &cfg), is still taken
// to be written into.
func (l *lowerer) keeps(fn *types.Func, e ast.Expr, index int) bool {
	if fn == nil || fn.Pkg() == nil || l.inModule(fn.Pkg().Path()) || index < 0 {
		return false
	}
	u, addr := ast.Unparen(e).(*ast.UnaryExpr)
	addr = addr && u.Op == token.AND
	if !decoder(fn.Name()) && addr {
		// &x or &T{...} of a type of a library: the library's methods on
		// it, which a call may run, are read as the policy reads them.
		if named := pointedType(l.info.TypeOf(e)); named != nil && named.Obj().Pkg() != nil && !l.inModule(named.Obj().Pkg().Path()) {
			return true
		}
	}
	param := paramType(fn.Signature(), index)
	if param == nil {
		return false
	}
	if i, ok := param.Underlying().(*types.Interface); !ok || i.NumMethods() == 0 {
		return false
	}
	return l.retains(fn)
}

// retains reports a function of a library that keeps a value it is given
// to use later, and calls none of its methods before it returns: an
// option, a function named With..., or one that gives back an option of
// its package, an interface or a func, as sdklog.WithProcessor does, and
// slog.New, which wraps a handler. A constructor that may read what it is
// given at once, as gzip.NewReader reads a header, is no such function.
func (l *lowerer) retains(fn *types.Func) bool {
	if strings.HasPrefix(fn.Name(), "With") || packagePath(fn.Pkg())+"."+fn.Name() == "log/slog.New" {
		return true
	}
	results := fn.Signature().Results()
	if results.Len() != 1 {
		return false
	}
	named, ok := types.Unalias(results.At(0).Type()).(*types.Named)
	if !ok || named.Obj().Pkg() != fn.Pkg() {
		return false
	}
	switch named.Underlying().(type) {
	case *types.Interface, *types.Signature:
		return true
	}
	return false
}

// decoder reports a function named as one that fills what it is given.
func decoder(name string) bool {
	for _, prefix := range []string{"Unmarshal", "Decode", "Scan", "Read"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// paramType gives the type of the parameter that takes the operand at
// index, an element of the last one where it is variadic, or nil.
func paramType(sig *types.Signature, index int) types.Type {
	params := sig.Params()
	if index < 0 || params.Len() == 0 {
		return nil
	}
	if sig.Variadic() && index >= params.Len()-1 {
		if s, ok := params.At(params.Len() - 1).Type().(*types.Slice); ok {
			return s.Elem()
		}
		return nil
	}
	if index >= params.Len() {
		return nil
	}
	return params.At(index).Type()
}

// A completed check belongs to one lowering. Generic calls can see
// different bindings for callbacks in the package under analysis.
type operandKey struct {
	fn    *types.Func
	index int
	scope *typeScope
}

// writtenThrough reads the body of fn, where its source is in the
// scenario's module, for a write through its parameter at index (-1 for
// its receiver), and gives where the first one is, or "". It reports
// whether it read the body.
func (l *lowerer) writtenThrough(fn *types.Func, index int) (string, bool) {
	fn = fn.Origin()
	source := l.module()
	key := operandKey{fn, index, l.info.local}
	if why, ok := source.writes[key]; ok {
		return why, true
	}
	at := l.pkg.importedPosition(fn.Pos())
	if !source.hasFile(at.Filename) {
		return "", false
	}
	f := source.file(at.Filename, "")
	if f == nil {
		return "", false
	}
	var decl *ast.FuncDecl
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil && source.fset.Position(fd.Name.Pos()).Line == at.Line && fd.Name.Name == fn.Name() {
			decl = fd
		}
	}
	if decl == nil {
		return "", false
	}
	why := l.checkWrites(fn, index, f, decl)
	if source.writes == nil {
		source.writes = make(map[operandKey]string)
	}
	source.writes[key] = why
	return why, true
}

func (l *lowerer) checkWrites(fn *types.Func, index int, f *ast.File, decl *ast.FuncDecl) string {
	source := &l.source
	sig := fn.Signature()
	var typ types.Type
	switch {
	case index < 0:
		if sig.Recv() != nil {
			typ = sig.Recv().Type()
		}
	case sig.Params().Len() > 0:
		typ = sig.Params().At(min(index, sig.Params().Len()-1)).Type()
	}
	c := source.certifier()
	// A name the scan cannot follow may still be a read. Require
	// the same proof for the function as for any of its callees.
	if found := c.scanWrites(fn, f, decl, index, typ); found != "" && !c.readFunc(fn, index, typ).ok {
		return found
	}
	// Where the scan and the read test find no write, the write test reads
	// the body by object for one the scan's names miss, as a write through
	// an element append adds, a value a closure gives back, or a method of
	// an interface of the module (see writeFunc). It only adds refusals:
	// a write the scan finds stands above.
	w := source.certifier()
	w.l = l
	if result := w.writeFunc(fn, index, 1); !result.ok {
		return "through its parameter " + paramName(decl, min(index, sig.Params().Len()-1)) + " at " + result.at
	}
	return ""
}

// ownFields accepts only reads and stores of reference-free values to
// fields reached through structs held by value. The caller can then fill
// just those fields. Keep this proof separate from an ordinary read.
func (l *lowerer) ownFields(fn *types.Func, index int) [][]string {
	fn = fn.Origin()
	sig := fn.Signature()
	if index < 0 || index >= sig.Params().Len() || sig.Variadic() && index >= sig.Params().Len()-1 {
		return nil
	}
	source := l.module()
	if !source.hasFile(l.pkg.importedPosition(fn.Pos()).Filename) {
		return nil
	}
	key := operandKey{fn, index, nil}
	if fields, ok := source.fields[key]; ok {
		return fields
	}
	var fields [][]string
	c := source.certifier()
	c.filling = &fields
	if !c.readFunc(fn, index, sig.Params().At(index).Type()).ok {
		fields = nil
	}
	if source.fields == nil {
		source.fields = make(map[operandKey][][]string)
	}
	source.fields[key] = fields
	return fields
}

// scanWrites looks for the first write through a parameter or receiver.
// The scan and the read proof resolve names in the same lexical scope.
func (c *certifier) scanWrites(fn *types.Func, f *ast.File, decl *ast.FuncDecl, index int, typ types.Type) string {
	if index >= 0 {
		// Extra variadic arguments all reach the last parameter.
		n := decl.Type.Params.NumFields()
		if n == 0 {
			return ""
		}
		index = min(index, n-1)
	}
	name := paramName(decl, index)
	if name == "" || name == "_" {
		return ""
	}
	locals, short := localNames(decl)
	s := scan{
		reader: reader{
			c: c, pkg: fn.Pkg(), root: name, imports: importPaths(fn.Pkg(), f),
			locals: locals, params: typedParams(decl, fn.Signature(), locals),
		},
		aliases:  map[string]bool{name: true},
		known:    map[string]types.Type{name: typ},
		shadowed: locals[name].shadows,
	}
	s.indexLocals(short)
	s.alias(decl.Body)
	s.forwards = s.forwarded(decl.Body)
	return s.find(decl.Body)
}

// scan reads one function's body for a write through one parameter.
type scan struct {
	reader
	// known types the parameter and locals bound to a single call result or a copy.
	known map[string]types.Type
	// aliases are the parameter and the local names that hold what it
	// holds, or a part of it.
	aliases map[string]bool
	// shadowed is set where the body declares a name of its own spelled as
	// the parameter, which the scan, reading names, cannot tell apart: it
	// then knows the type of nothing it reaches.
	shadowed bool
	// forwards is set where the body passes what the parameter reaches on
	// to a call. The scan does not follow a struct passed on by value, so
	// a store into the function's own copy of one is then taken to write:
	// the callee may write through a pointer the copy holds.
	forwards bool
}

// rootName gives the name an expression reaches its value through, or "".
func rootName(e ast.Expr) string {
	for {
		switch x := e.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		case *ast.UnaryExpr:
			e = x.X
		default:
			return ""
		}
	}
}

// through reports an expression that reaches the parameter's value.
func (s *scan) through(e ast.Expr) bool { return s.aliases[rootName(e)] }

// reaches reports an expression that may hold what the parameter reaches:
// one through it, or one that builds a value of it, as Batch{Counts: xs},
// []*Counter{c}, map[*Counter]bool{c: true}, Batch{Counts: xs}.Counts, a
// conversion, as Counts(xs), Vals[int](xs) or sort.IntSlice(xs), or
// append(xs, x). A value Go computes from it holds none of it: a
// comparison or arithmetic on it, a conversion to a string or a number,
// and a string or a number read from it, as Tally{N: xs[0]} holds. The
// result of another call, as sha256.Sum256(xs), is new, as the scan has
// always taken it to be.
func (s *scan) reaches(e ast.Expr) bool {
	if s.through(e) {
		return true
	}
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if found {
			return false
		}
		switch x := n.(type) {
		case *ast.BinaryExpr, *ast.FuncLit:
			return false
		case *ast.SelectorExpr:
			// The name after the dot is a field's or a method's, not a
			// variable's.
			if !s.through(x) {
				found = s.reaches(x.X)
				return false
			}
		case *ast.CompositeLit:
			// The key of a struct's element is a field's name, and an
			// array's a constant: only a map's is a value.
			for _, elt := range x.Elts {
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					found = s.mapLiteral(x) && s.holds(kv.Key) || s.holds(kv.Value)
				} else {
					found = s.holds(elt)
				}
				if found {
					break
				}
			}
			return false
		case *ast.CallExpr:
			if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok && id.Name == "append" && s.locals[id.Name].count == 0 && len(x.Args) > 0 {
				found = s.reaches(x.Args[0])
				return false
			}
			// What a function builds of what it is given, as
			// bytes.NewBuffer(b[:0]), or gives back of it, as a function of
			// the module that returns a field of what it is given, holds
			// it, where its result may.
			if fn, named := s.calledFunc(x); named {
				for _, arg := range x.Args {
					if s.reaches(arg) && s.givesBack(x, fn, s.typeAt(arg)) {
						found = true
						break
					}
				}
				return false
			}
			if !s.conversion(x) {
				return false
			}
			if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok {
				if tn, ok := types.Universe.Lookup(id.Name).(*types.TypeName); ok && copiedBasic(tn.Type()) {
					return false
				}
			}
		case ast.Expr:
			if s.through(x) {
				if t := s.typeAt(x); t != nil && valueOnly(t) {
					return false
				}
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// Single-name declarations can copy an earlier call result. A reader
// may also be made through a chain of wrappers in another lexical scope.
func (s *scan) indexLocals(short []*ast.AssignStmt) {
	for _, a := range short {
		if id, ok := a.Lhs[0].(*ast.Ident); ok && s.locals[id.Name].count == 1 && id.Name != s.root {
			if t := s.initialType(a.Rhs[0]); t != nil {
				s.known[id.Name] = t
			}
		}
	}
	hasReader := false
	for _, path := range s.imports {
		if readerPackage(path) {
			hasReader = true
			break
		}
	}
	if !hasReader {
		return
	}
	for grew := true; grew; {
		grew = false
		for name, local := range s.locals {
			if local.count != 1 || local.reassigned || local.notFresh || local.fresh || local.src == nil {
				continue
			}
			if s.freshSource(local.src) {
				local.fresh = true
				s.locals[name] = local
				grew = true
			}
		}
	}
}

// initialType follows x := f(...) and copies such as y := x.
func (s *scan) initialType(e ast.Expr) types.Type {
	switch rhs := ast.Unparen(e).(type) {
	case *ast.CallExpr:
		if fn, _ := s.calledFunc(rhs); fn != nil && fn.Signature().Results().Len() == 1 {
			return fn.Signature().Results().At(0).Type()
		}
	case *ast.Ident:
		return s.known[rhs.Name]
	}
	return nil
}

// givesBack reports a call of fn, a function c calls by name, whose
// result may hold what it is given of type arg. A function of the module
// may give back any part of it, as one that returns a field of what it
// is given does: its types say which. A library's function is taken to
// give back what it is given wherever a result holds a reference, as
// bytes.NewBuffer, bytes.TrimSpace or slices.Grow does, unless the library
// rules list its result as new memory, as json.Marshal's bytes are (see
// calledFunc). A result that holds none, as the [32]byte sha256.Sum256
// gives or a string, cannot. One the scan cannot look up is read from its
// source where it is of the standard library, and otherwise is taken to.
func (s *scan) givesBack(c *ast.CallExpr, fn *types.Func, arg types.Type) bool {
	path := s.pkg.Path()
	name := ""
	if sel, ok := unindexed(c.Fun).(*ast.SelectorExpr); ok {
		if pkg, ok := sel.X.(*ast.Ident); ok {
			path, name = s.imports[pkg.Name], sel.Sel.Name
		}
	}
	if s.c.within(path) {
		return fn == nil || resultsAlias(fn.Signature().Results(), arg)
	}
	// A value that holds no reference, as a string, a result cannot share.
	if arg != nil && valueOnly(arg) {
		return false
	}
	if fn != nil {
		for v := range fn.Signature().Results().Variables() {
			if !valueOnly(v.Type()) && !isError(v.Type()) {
				return true
			}
		}
		return false
	}
	found, results := s.c.stdFunc(path, name)
	if !found {
		return true
	}
	if results == nil {
		return false
	}
	for _, field := range results.List {
		t := field.Type
		if at, ok := t.(*ast.ArrayType); ok && at.Len != nil {
			t = at.Elt
		}
		id, ok := t.(*ast.Ident)
		if !ok {
			return true
		}
		if tn, ok := types.Universe.Lookup(id.Name).(*types.TypeName); !ok || !valueOnly(tn.Type()) && !isError(tn.Type()) {
			return true
		}
	}
	return false
}

// calledFunc gives the function c calls by name: one of the package, or
// one of another package by its package's name, as bytes.NewBuffer. named
// reports a call of a function by name, not of a local func value, a type
// or a built-in, nor of one the library rules list as giving new memory;
// fn is nil where the scan cannot look it up, as where the type checker's
// view of the package lacks the import.
func (s *scan) calledFunc(c *ast.CallExpr) (fn *types.Func, named bool) {
	// Explicit type arguments, as slices.Grow[[]byte], name the function
	// they instantiate.
	switch f := unindexed(c.Fun).(type) {
	case *ast.Ident:
		if s.aliases[f.Name] || s.locals[f.Name].count != 0 {
			return nil, false
		}
		switch obj := s.pkg.Scope().Lookup(f.Name).(type) {
		case *types.Func:
			return obj, true
		case *types.TypeName:
			return nil, false
		case nil:
			// A built-in, or a function the package keeps to itself,
			// which the type checker's view of it may not have.
			return nil, types.Universe.Lookup(f.Name) == nil
		}
		return nil, true
	case *ast.SelectorExpr:
		pkg, ok := f.X.(*ast.Ident)
		if !ok || s.aliases[pkg.Name] || s.locals[pkg.Name].count != 0 {
			return nil, false
		}
		path := s.imports[pkg.Name]
		// A copy, as slices.Clone gives, is the scan's to follow as it did
		// before: a store into it is not one into what it copied.
		if kind := ruleFor(path + "." + f.Sel.Name).kind; path == "" || kind == freshResult || kind == shallowCopy {
			return nil, false
		}
		from := importedFrom(s.pkg, path)
		if from == nil {
			return nil, true
		}
		switch obj := from.Scope().Lookup(f.Sel.Name).(type) {
		case *types.Func:
			return obj, true
		case nil:
			return nil, true
		}
	}
	return nil, false
}

// holds reports an element of a literal that may hold what the parameter
// reaches: a string or a number read from it is a copy.
func (s *scan) holds(e ast.Expr) bool {
	if t := s.typeAt(e); t != nil && valueOnly(t) && s.through(e) {
		return false
	}
	return s.reaches(e)
}

// mapLiteral reports a literal of a map type, written out or named by the
// package.
func (s *scan) mapLiteral(lit *ast.CompositeLit) bool {
	switch t := ast.Unparen(lit.Type).(type) {
	case *ast.MapType:
		return true
	case *ast.Ident:
		if tn, ok := s.pkg.Scope().Lookup(t.Name).(*types.TypeName); ok {
			_, isMap := tn.Type().Underlying().(*types.Map)
			return isMap
		}
	}
	return false
}

// conversion reports a call that converts its one argument to a type: one
// of the package or of Go, an instance of a generic one, one of an
// imported package, or one written out, as []byte or *T.
func (s *scan) conversion(c *ast.CallExpr) bool {
	if len(c.Args) != 1 {
		return false
	}
	switch f := unindexed(c.Fun).(type) {
	case *ast.Ident:
		if s.locals[f.Name].count != 0 {
			return false
		}
		if _, ok := s.pkg.Scope().Lookup(f.Name).(*types.TypeName); ok {
			return true
		}
		_, ok := types.Universe.Lookup(f.Name).(*types.TypeName)
		return ok
	case *ast.SelectorExpr:
		pkg, ok := f.X.(*ast.Ident)
		if !ok || s.aliases[pkg.Name] || s.imports[pkg.Name] == "" {
			return false
		}
		if imp := directImport(s.pkg, s.imports[pkg.Name]); imp != nil {
			_, ok := imp.Scope().Lookup(f.Sel.Name).(*types.TypeName)
			return ok
		}
	case *ast.ArrayType, *ast.MapType, *ast.StarExpr, *ast.ChanType, *ast.FuncType, *ast.InterfaceType:
		return true
	}
	return false
}

// mentions reports an expression that names the parameter or a local name
// that holds what it holds, anywhere in it, as &Runner{Dst: b}.
func (s *scan) mentions(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && s.aliases[id.Name] {
			found = true
		}
		// A conversion to a string or a number, as string(b), copies.
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := ast.Unparen(c.Fun).(*ast.Ident); ok && s.locals[id.Name].count == 0 {
				if tn, ok := types.Universe.Lookup(id.Name).(*types.TypeName); ok && copiedBasic(tn.Type()) {
					return false
				}
			}
		}
		return !found
	})
	return found
}

// into reports a store through the parameter, not to a name of it, or to
// a field of the function's own copy of a struct given by value.
func (s *scan) into(e ast.Expr) bool {
	if _, ok := ast.Unparen(e).(*ast.Ident); ok {
		return false
	}
	if s.through(e) {
		return !s.copyField(e)
	}
	// A store into an element or a field of a value built of it, as
	// Counts(xs)[0]++ or Batch{Counts: xs}.Counts[0]++.
	base := ast.Unparen(e)
	for {
		switch x := base.(type) {
		case *ast.SelectorExpr:
			base = ast.Unparen(x.X)
			continue
		case *ast.IndexExpr:
			base = ast.Unparen(x.X)
			continue
		case *ast.StarExpr:
			base = ast.Unparen(x.X)
			continue
		case *ast.SliceExpr:
			base = ast.Unparen(x.X)
			continue
		}
		break
	}
	return base != ast.Unparen(e) && s.reaches(base)
}

// forwarded reports a call in body of a function of the module, which the
// scan does not follow, that is given what the parameter reaches. A call
// of a library outside the module is taken to read what it is given.
func (s *scan) forwarded(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || found {
			return !found
		}
		switch f := unindexed(c.Fun).(type) {
		case *ast.Ident:
			if types.Universe.Lookup(f.Name) != nil {
				return true
			}
			if _, isType := s.pkg.Scope().Lookup(f.Name).(*types.TypeName); isType {
				return true
			}
		case *ast.SelectorExpr:
			// A function of a package outside the module reads what it is
			// given. A method, whose type the scan does not know, may not.
			if pkg, ok := f.X.(*ast.Ident); ok && s.imports[pkg.Name] != "" && !s.aliases[pkg.Name] && !s.c.within(s.imports[pkg.Name]) {
				return true
			}
		default:
			return true
		}
		for _, arg := range c.Args {
			if !s.reaches(arg) {
				continue
			}
			// A string or an integer read from the struct is a copy of
			// that field, not the struct.
			if t := s.typeAt(arg); t != nil {
				if _, basic := t.Underlying().(*types.Basic); basic {
					continue
				}
			}
			found = true
		}
		return !found
	})
	return found
}

// copyField reports a field of a struct the parameter holds by value,
// reached through fields held by value only, as session.Expiry for a
// parameter session of a struct type. The function has a copy of it, so
// a store there changes nothing the caller holds.
func (s *scan) copyField(e ast.Expr) bool {
	sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if s.forwards {
		return false
	}
	for {
		t := s.typeAt(sel.X)
		if t == nil {
			return false
		}
		if _, ok := t.Underlying().(*types.Struct); !ok {
			return false
		}
		// A field promoted through an embedded pointer is reached through
		// that pointer.
		if obj, _, indirect := types.LookupFieldOrMethod(t, true, s.pkg, sel.Sel.Name); obj == nil || indirect {
			return false
		}
		switch x := ast.Unparen(sel.X).(type) {
		case *ast.Ident:
			return x.Name == s.root
		case *ast.SelectorExpr:
			sel = x
		default:
			return false
		}
	}
}

// alias adds the local names given what the parameter reaches, until no
// more are added.
func (s *scan) alias(body *ast.BlockStmt) {
	for grew := true; grew; {
		grew = false
		ast.Inspect(body, func(n ast.Node) bool {
			bind := func(name string, rhs ast.Expr) {
				if name != "" && name != "_" && !s.aliases[name] && s.reaches(rhs) {
					s.aliases[name], grew = true, true
				}
			}
			switch loop := n.(type) {
			case *ast.RangeStmt:
				for _, e := range []ast.Expr{loop.Key, loop.Value} {
					if id, ok := e.(*ast.Ident); ok {
						bind(id.Name, loop.X)
					}
				}
			case *ast.AssignStmt, *ast.ValueSpec:
				for b := range process.Bindings(n) {
					// Only the first result of v, ok := m[k] comes from the map.
					if b.Src == nil || b.Result > 0 {
						continue
					}
					if id, ok := b.Dst.(*ast.Ident); ok {
						bind(id.Name, b.Src)
					} else if root := rootName(b.Dst); s.locals[root].count != 0 {
						// A store into a field or element also reaches the local.
						bind(root, b.Src)
					}
				}
			}
			return true
		})
	}
}

// typeAt gives the type of an expression through the parameter, read from
// the parameter's type, or nil where it cannot be told, as through a local
// name.
func (s *scan) typeAt(e ast.Expr) types.Type {
	if s.shadowed {
		// A name of the body's own spelled as the parameter may hold
		// another type.
		return nil
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return s.known[x.Name]
	case *ast.SelectorExpr:
		if t := s.typeAt(x.X); t != nil {
			if v, ok := lookup(t, s.pkg, x.Sel.Name).(*types.Var); ok {
				return v.Type()
			}
		}
	case *ast.IndexExpr:
		_, elem := indexTypes(s.typeAt(x.X), nil)
		return elem
	case *ast.StarExpr:
		return derefType(s.typeAt(x.X))
	}
	return nil
}

func lookup(t types.Type, pkg *types.Package, name string) types.Object {
	obj, _, _ := types.LookupFieldOrMethod(t, true, pkg, name)
	return obj
}

// find gives where the first write through the parameter is, or "".
func (s *scan) find(body *ast.BlockStmt) string {
	for n := range ast.Preorder(body) {
		var how string
		switch x := n.(type) {
		case *ast.AssignStmt, *ast.IncDecStmt:
			if !slices.ContainsFunc(process.Targets(n), s.into) {
				continue
			}
		case *ast.CallExpr:
			result := s.call(x)
			if result.ok {
				continue
			}
			how = result.at
		default:
			continue
		}
		return "through its parameter " + s.root + " at " + sourceLine(s.c.fset, n) + how
	}
	return ""
}

// call tests whether the call leaves the parameter alone. A refusal
// describes the chain of calls from here to the first possible write.
func (s *scan) call(c *ast.CallExpr) certified {
	fun := unindexed(c.Fun)
	read := certified{ok: true}
	firstArg := libraryRule{first: 0}
	given := func(w libraryRule) bool {
		for i, arg := range c.Args {
			if w.at(i) && s.reaches(arg) {
				return true
			}
		}
		return false
	}
	// Arguments passed by value can still share storage with the caller.
	// A local function or an unresolved method has no proof to follow.
	passOn := func(copied func(types.Type) bool, test func(int, types.Type) certified) certified {
		for i, arg := range c.Args {
			if !s.reaches(arg) {
				continue
			}
			t := s.typeAt(arg)
			if copied(t) {
				continue
			}
			var result certified
			if test != nil {
				result = test(i, t)
				if result.ok {
					continue
				}
			}
			return certified{at: result.passedTo(types.ExprString(fun))}
		}
		return read
	}
	switch f := fun.(type) {
	case *ast.Ident:
		if s.aliases[f.Name] {
			// A func value taken from what the parameter reaches, as
			// run := b.Mark, a method value whose receiver is a copy that
			// shares the batch's counts, may write through it. The scan
			// does not tell which value a local holds where it is called.
			return certified{at: ", where it calls " + f.Name + ", a func value it takes from it"}
		}
		switch f.Name {
		case "append", "copy", "clear", "delete":
			return certified{ok: !given(firstArg)}
		}
		// A call of a name that is no built-in and no type is a function
		// the check does not read: one of the package, which may be one
		// the package keeps to itself and so missing from what the type
		// checker knows of it, or a local function value.
		if _, isType := s.pkg.Scope().Lookup(f.Name).(*types.TypeName); isType {
			return read
		}
		if types.Universe.Lookup(f.Name) != nil {
			return read
		}
		if s.locals[f.Name].count != 0 {
			// A local func value, not the function of the package.
			return passOn(valueOnly, nil)
		}
		return passOn(valueOnly, func(index int, t types.Type) certified {
			return s.c.function(s.pkg, f.Name, index, t)
		})
	case *ast.SelectorExpr:
		if pkg, ok := f.X.(*ast.Ident); ok && s.imports[pkg.Name] != "" && !s.aliases[pkg.Name] {
			path := s.imports[pkg.Name]
			if w := ruleFor(path + "." + f.Sel.Name); w.kind == writer {
				// A reader changes as it is read, though the policy does not
				// fill it.
				writes := given(w) || w.fill == fillFromReader && given(firstArg) && !s.freshSource(c.Args[0])
				return certified{ok: !writes}
			}
			if s.c.within(path) {
				return passOn(valueOnly, func(index int, t types.Type) certified {
					return s.c.function(importedFrom(s.pkg, path), f.Sel.Name, index, t)
				})
			}
			return read
		}
		// binary.BigEndian.PutUint32(b, v) writes into b.
		if order, ok := f.X.(*ast.SelectorExpr); ok {
			if pkg, ok := order.X.(*ast.Ident); ok && s.imports[pkg.Name] == "encoding/binary" && !s.aliases[pkg.Name] && order.Sel.Name != "" {
				name := "encoding/binary." + strings.ToLower(order.Sel.Name[:1]) + order.Sel.Name[1:] + "." + f.Sel.Name
				if w := ruleFor(name); given(w) {
					return certified{}
				}
			}
		}
		if writesFirst(f.Sel.Name) && given(firstArg) {
			return certified{}
		}
		if !s.through(f.X) {
			// A method of something else. One of a value whose type the
			// scan can tell, as base64.RawURLEncoding or new(big.Int), is
			// read as the certifier reads it (see readonly.go). Otherwise
			// the scan does not know its type, so it may be a method of the
			// module that writes through what it is given.
			r := s.reader
			if s.mentions(f.X) && !s.freshSource(f.X) {
				// What the method is called on holds the parameter, as
				// &Runner{Dst: b}, and the method may write through it.
				// A reader made of it in the call only reads it (see
				// typedReader.freshSource).
				return certified{}
			}
			if _, method, _ := r.member(r.exprType(f.X), f.Sel.Name); method != nil {
				for i, arg := range c.Args {
					if !s.reaches(arg) {
						continue
					}
					t := s.typeAt(arg)
					if valueOnly(t) {
						continue
					}
					r.used = true
					if !r.passed(c, i, t) {
						if r.callee != nil && r.callee.at != "" {
							return certified{at: r.callee.passedTo(types.ExprString(f))}
						}
						return certified{}
					}
				}
				return read
			}
			return passOn(s.heldCopy, nil)
		}
		if s.freshSource(f.X) {
			// A reader the function makes only reads what it was made of
			// (see freshSource). What the call is given is judged as any
			// call's.
			return passOn(s.heldCopy, nil)
		}
		// A method called on what the parameter reaches: one of the module
		// with a pointer receiver may change it, and one whose type cannot
		// be told is taken to. A method of a package outside the module is
		// taken to read, as the policy takes a call of one, unless it is a
		// listed writer.
		t := s.typeAt(f.X)
		if t == nil {
			return certified{}
		}
		m, ok := lookup(t, s.pkg, f.Sel.Name).(*types.Func)
		if !ok {
			// A method the scan cannot look up, as an unexported one of
			// another package, is taken to write.
			return certified{}
		}
		_, pointer := m.Signature().Recv().Type().(*types.Pointer)
		inModule := m.Pkg() != nil && s.c.within(m.Pkg().Path())
		if ruleFor(writerKey(m)).at(-1) {
			return certified{}
		}
		// A method with a value receiver gets a copy, which shares what the
		// value holds by reference, as a Batch's counts: it is tested as
		// one with a pointer receiver is, unless the value holds nothing by
		// reference.
		// A method of an interface keeps the reading the policy gives it.
		if inModule && (pointer || !s.heldCopy(t) && !types.IsInterface(m.Signature().Recv().Type())) {
			// One that only reads what it is called on reads it.
			switch result := s.c.method(m, -1); {
			case result.at != "":
				return certified{at: ", where it calls " + types.ExprString(f) + ", which uses it at " + usesAt(result.at)}
			case !result.ok:
				return certified{}
			}
		}
		// A method of a library's type called on what the parameter
		// reaches may write it, as UnmarshalText on a time.Time field of
		// it does, unless it only reads its receiver (see
		// libraryMethodReads) or is called on a library handle whose
		// state the model does not follow.
		if !inModule && m.Pkg() != nil && m.Pkg().Path() != "sync" && m.Pkg().Path() != "sync/atomic" && !libraryMethodReads(m, t, f.X) && !opaqueHandle(m.Signature().Recv().Type()) {
			return certified{at: ", where it calls " + types.ExprString(f) + ", a method of another package that may write what it is called on"}
		}
		// A method of the module may write through what it is given.
		if inModule {
			return passOn(valueOnly, func(index int, t types.Type) certified {
				return s.c.method(m, index)
			})
		}
	}
	return read
}

// heldCopy reports a value of type t that a copy shares nothing of: a
// string, a number, a struct or an array of those, or a value of the
// standard library that Go can compare and whose fields no other package
// can name, as a time.Time, whose *Location code outside package time
// cannot write through. A type of the module is never one of the standard
// library, though the module's path, as app, has no dot.
func (s *scan) heldCopy(t types.Type) bool {
	if t == nil {
		return false
	}
	if valueOnly(t) {
		return true
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil || named.TypeArgs().Len() > 0 {
		return false
	}
	if path := named.Obj().Pkg().Path(); s.c.within(path) || !standardPath(path) {
		return false
	}
	st, ok := named.Underlying().(*types.Struct)
	return ok && sealed(st, nil) && types.Comparable(named)
}

// freshSource reports a reader the function makes, by the names it
// calls: bytes.NewReader or strings.NewReader of anything, a decoder or a
// buffered reader made of such a reader, or a local set once to one (see
// indexLocals and typedReader.freshSource).
func (s *scan) freshSource(e ast.Expr) bool {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		return s.locals[id.Name].fresh
	}
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := unindexed(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || s.imports[pkg.Name] == "" || s.aliases[pkg.Name] || s.locals[pkg.Name].count != 0 {
		return false
	}
	return freshReader(s.imports[pkg.Name], sel.Sel.Name, call.Args, s.freshSource)
}
