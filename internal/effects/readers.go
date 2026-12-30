package effects

import (
	"go/types"
	"slices"
	"strings"
)

// The functions here are the ones the analysis cannot settle: they have no Go
// source, or they go through reflection, unsafe pointers or a pool shared by
// every caller, where it sees far more than happens. All else is read.
//
// A wrong row hides a real write, so each names its functions one by one and
// was checked against the source of Go 1.27 in the file it names. It says all
// the function does before it returns: what it writes, what it keeps, which
// results share memory with an operand, and which methods and functions of the
// caller it calls. A function that calls code no row can name, as a driver or
// a handler, has no row. TestEveryRowRuns runs each in Go.

// A row says what each function it names does. A method goes by Type.Method.
type row struct {
	names string
	does  func(*listing)
}

// rows holds the rows by the full name of the function.
var rows = func() map[string]func(*listing) {
	out := map[string]func(*listing){}
	for path, in := range table {
		for _, r := range in {
			for name := range strings.FieldsSeq(r.names) {
				if out[path+" "+name] != nil {
					panic("two rows for " + path + " " + name)
				}
				out[path+" "+name] = r.does
			}
		}
	}
	return out
}()

// listed gives the summary of such a function, or nil.
func listed(fn *types.Func) *Summary {
	if fn.Pkg() == nil {
		return nil
	}
	sig := fn.Signature()
	does := rows[fn.Pkg().Path()+" "+rowName(fn)]
	if does == nil {
		return nil
	}
	l := listing{fn: fn, sig: sig, s: newSummary(sig.Results().Len())}
	for v := range taken(sig) {
		l.operands = append(l.operands, v.Type())
	}
	does(&l)
	return l.s
}

func rowName(fn *types.Func) string {
	recv := fn.Signature().Recv()
	if recv == nil {
		return fn.Name()
	}
	of := strings.TrimPrefix(types.TypeString(recv.Type(), func(*types.Package) string { return "" }), "*")
	of, _, _ = strings.Cut(of, "[")
	return of + "." + fn.Name()
}

// taken lists the receiver, where there is one, and then the parameters.
func taken(sig *types.Signature) func(func(*types.Var) bool) {
	return func(yield func(*types.Var) bool) {
		if sig.Recv() != nil && !yield(sig.Recv()) {
			return
		}
		sig.Params().Variables()(yield)
	}
}

type listing struct {
	fn       *types.Func
	sig      *types.Signature
	s        *Summary
	operands []types.Type
}

// fieldOf names a field of a struct type that the package of the function, or
// one it imports, declares, and the memory the field points to.
func (l *listing) fieldOf(path, owner, name string) (field, behind Cell) {
	for _, p := range append(l.fn.Pkg().Imports(), l.fn.Pkg()) {
		if p.Path() != path || p.Scope().Lookup(owner) == nil {
			continue
		}
		t := p.Scope().Lookup(owner).Type()
		if v, _, _ := types.LookupFieldOrMethod(t, true, p, name); v != nil {
			if v, ok := v.(*types.Var); ok {
				return FieldOf(t, v), at(v.Type())
			}
		}
	}
	return AnyCell, AnyCell
}

// borrows lets every result be a part of the operands, or new.
func (l *listing) borrows(os ...int) {
	for i := range l.s.Results {
		if refers(l.sig.Results().At(i).Type()) {
			l.s.Results[i] = keeping(os...)
			for _, o := range os {
				l.s.Results[i].is.add(surface(o))
				l.s.Results[i].is.add(deeper(o))
			}
		}
	}
}

// parses lets the first result be a part of operand 0, or a new object that
// keeps one. The error that comes with it holds none.
func (l *listing) parses() {
	l.borrows(0)
	l.s.Results[1] = Result{}
}

// gives lets every result be a part of any operand, or new.
func (l *listing) gives() {
	var os []int
	for o, t := range l.operands {
		if refers(t) {
			os = append(os, o)
		}
	}
	l.borrows(os...)
}

// made gives results that lead to no operand: new objects, or what package
// variables lead to where fresh is not set.
func (l *listing) made(fresh bool) {
	for i := range l.s.Results {
		if refers(l.sig.Results().At(i).Type()) {
			l.s.Results[i].Fresh, l.s.Results[i].Global = fresh, !fresh
		}
	}
}

// writes has the function write c through operand o, and store there what
// the other operands lead to.
func (l *listing) writes(o int, c Cell, what string) {
	put(l.s.writes, surface(o), c, Why{What: what})
	if c == AnyCell {
		put(l.s.writes, deeper(o), c, Why{What: what})
	}
	for p, t := range l.operands {
		if p != o && refers(t) {
			l.s.keeps(p, o, Why{What: what})
		}
	}
}

// inside has the function run a method on an operand and all it leads to.
func (l *listing) inside(o int, r Run, w Why) {
	put(l.s.runs, surface(o), r, w)
	put(l.s.runs, deeper(o), r, w)
}

// runOf names a method of face: an interface that the package of the function, or
// one it imports, declares, or "print" or "encoding" for one of those the
// package looks for by reflection.
func (l *listing) runOf(face, method string) Run {
	pkg, name, declared := strings.Cut(face, ".")
	run := Run{Method: method, Interface: "(" + face + ")." + method, Nested: !declared}
	if face == "print" && method == "Format" {
		// Other types have a Format of their own, as time.Time does.
		run.takes = l.runOf("fmt.Formatter", method).takes
	}
	for _, p := range append(l.fn.Pkg().Imports(), l.fn.Pkg()) {
		if t := p.Scope().Lookup(name); p.Name() == pkg && t != nil {
			if m, _, _ := types.LookupFieldOrMethod(t.Type(), true, p, method); m != nil {
				run.takes = signature(m.(*types.Func))
			}
		}
	}
	return run
}

// calls has the function call the methods of an operand, or of what it leads
// to, that face names, as "io.Reader: Read".
func (l *listing) calls(o int, face string, methods ...string) {
	for _, m := range methods {
		l.inside(o, l.runOf(face, m), Why{What: "it calls the method " + m + " of what it is given"})
	}
}

// wraps has the function make, or fill, an object that calls methods of operand
// o later. It counts the calls here (see Run.settled).
func (l *listing) wraps(o int, face string, methods ...string) {
	l.s.wraps = true
	for _, m := range methods {
		put(l.s.runs, surface(o), l.runOf(face, m), Why{What: "what it makes calls the method " + m + " of it"})
	}
}

// wrapped has a method of such an object call the methods of what it wraps,
// and change the object itself.
func (l *listing) wrapped(face string, methods ...string) {
	l.moves(0)
	for _, m := range methods {
		run := l.runOf(face, m)
		run.settled = true
		l.inside(0, run, Why{What: "it calls the method " + m + " of what it wraps"})
	}
}

// moves has the function change the object operand o points to, but nothing
// that leads to.
func (l *listing) moves(o int) {
	put(l.s.writes, surface(o), at(l.operands[o].Underlying().(*types.Pointer).Elem()), Why{What: "it moves its state on"})
}

// fills has the function write a []byte.
func (l *listing) fills(o int, what string) {
	put(l.s.writes, surface(o), Cell{Type: "uint8"}, Why{What: what})
}

// function has the function call the one operand o is, with the parts given as
// each parameter, and holds one that operand o leads to.
func (l *listing) function(o int, given ...set) {
	l.run(surface(o), "it calls the function it is given", given)
}
func (l *listing) holds(o int, given ...set) { l.run(deeper(o), "it calls a function it holds", given) }

func (l *listing) run(on part, what string, given []set) {
	put(l.s.runs, on, Run{}, Why{What: what})
	for i, parts := range given {
		l.s.handed[hand{on: on, param: i}] = parts
	}
}

// whole is all operand o leads to.
func whole(o int) set { return setOf(surface(o), deeper(o)) }

// prints has the function call the methods fmt calls on what it prints, and on
// what that leads to.
func (l *listing) prints(from int) {
	for o := from; o < len(l.operands); o++ {
		if refers(l.operands[o]) {
			l.calls(o, "print", "Format", "GoString", "Error", "String")
		}
	}
}

// fails lets the error the function returns be one that a method of an operand
// gave, which may lead to what the method was called on. A call whose operands
// have no such method gets an error of the package alone (see failure).
func (l *listing) fails() {
	r := &l.s.Results[len(l.s.Results)-1]
	r.fails, r.Global, r.leadsGlobal, r.Fresh = true, true, true, true
	for o := range l.operands {
		if itself, inside := l.s.Runs(o); len(itself)+len(inside) > 0 {
			for _, p := range []part{surface(o), deeper(o)} {
				r.is.add(p)
				r.in.add(p)
			}
		}
	}
}

// nothing is for a function that only reads its operands, and gives back
// nothing that leads to them.
func nothing(*listing) {}

// product gives a name for each kind and operation, as Int32.Load.
func product(kinds, join, ops string, before bool) string {
	var out []string
	for k := range strings.FieldsSeq(kinds) {
		for op := range strings.FieldsSeq(ops) {
			if before {
				out = append(out, op+join+k)
			} else {
				out = append(out, k+join+op)
			}
		}
	}
	return strings.Join(out, " ")
}

const (
	atomicNumbers = "Int32 Int64 Uint32 Uint64 Uintptr"
	atomicWrites  = "Store Swap CompareAndSwap"
)

var table = map[string][]row{
	// internal/bytealg/*_native.go: assembly that compares, counts and searches.
	"internal/bytealg": {
		{"Compare CompareString Count CountString Index IndexByte IndexByteString IndexString", nothing},
		// runtime/slice.go: a new array.
		{"MakeNoZero", func(l *listing) { l.made(true) }},
	},

	// The block function of a hash, in *block*.go, reads the message into the
	// digest.
	"crypto/md5":                     {{"block", hashBlock}},
	"crypto/sha1":                    {{"block", hashBlock}},
	"crypto/internal/fips140/sha256": {{"block", hashBlock}},
	"crypto/internal/fips140/sha512": {{"block", hashBlock}},

	// internal/abi/escape.go: both give back what they are given.
	"internal/abi": {
		{"NoEscape Escape", (*listing).gives},
		// type.go: a type descriptor, which nothing changes.
		{"TypeOf TypeFor", func(l *listing) { l.made(false) }},
	},
	"internal/reflectlite": {
		{"TypeOf", func(l *listing) { l.made(false) }},
	},

	// reflect/value.go, map.go, type.go, makefunc.go.
	"reflect": {
		// A type leads to nothing of the value it was asked of.
		{"TypeOf TypeFor PointerTo ArrayOf VisibleFields Value.Type", func(l *listing) { l.made(false) }},
		{"New Zero MakeSlice MakeMap", func(l *listing) { l.made(true) }},
		// These look, and what they give is a part of the value.
		{"ValueOf Indirect DeepEqual MapIter.Key MapIter.Value", (*listing).gives},
		{`Value.Addr Value.Bool Value.CanAddr Value.CanInterface Value.CanSet Value.Cap Value.Comparable
		Value.Complex Value.Convert Value.Elem Value.Equal Value.Field Value.FieldByIndex Value.FieldByIndexErr
		Value.FieldByName Value.Float Value.Index Value.Int Value.Interface Value.IsNil Value.IsValid Value.IsZero
		Value.Kind Value.Len Value.MapIndex Value.MapKeys Value.MapRange Value.NumField
		Value.NumMethod Value.OverflowFloat Value.OverflowInt Value.OverflowUint Value.Slice
		Value.String Value.Uint`, (*listing).gives},
		// A number no longer says where it points, and a method value no longer
		// says which method it is.
		{"Value.Pointer Value.MethodByName", func(l *listing) {
			why := Why{What: "it gives a number or a function that reflection made of it"}
			l.s.unknown[surface(0)], l.s.unknown[deeper(0)] = why, why
			l.gives()
		}},
		{"MapIter.Next", func(l *listing) { l.writes(0, AnyCell, "it moves the iterator on") }},
		{"Append Copy Value.SetMapIndex", func(l *listing) {
			l.writes(0, AnyCell, "it changes what the value holds")
			l.gives()
		}},
		// These change the location the value stands for, and not what that leads
		// to. Only Set and SetString store something else there.
		{"Value.Set Value.SetBool Value.SetComplex Value.SetFloat Value.SetInt Value.SetLen Value.SetString Value.SetUint", func(l *listing) {
			why := Why{What: "it changes what the value holds"}
			put(l.s.writes, surface(0), AnyCell, why)
			if len(l.operands) > 1 && refers(l.operands[1]) {
				l.s.keeps(1, 0, why)
			}
		}},
		{"Value.Call", func(l *listing) {
			why := Why{What: "it calls the function it holds"}
			for o := range l.operands {
				l.s.unknown[surface(o)] = why
			}
			l.s.GlobalWrites[AnyCell] = why
			l.gives()
			for i := range l.s.Results {
				l.s.Results[i].Global = true
			}
		}},
	},

	// fmt/print.go and errors.go: handleMethods calls the methods of a value, at
	// any depth, before it returns. The printer comes from a pool and is cleared.
	"fmt": {
		{"Fprint Fprintf Fprintln", func(l *listing) {
			l.calls(0, "io.Writer", "Write")
			l.prints(1)
			l.fails()
		}},
		{"Append Appendf Appendln", func(l *listing) {
			l.fills(0, "it appends to the slice, which may have room")
			l.prints(1)
			l.borrows(0)
		}},
		{"Print Printf Println Sprint Sprintf Sprintln", func(l *listing) { l.prints(0) }},
		{"Errorf", func(l *listing) {
			l.prints(1)
			l.s.Results[0] = keeping(1)
		}},
	},

	// log/log.go: output calls the Write of the logger's writer, which New and
	// SetOutput count, and prints with fmt.Append. Fatal and Panic do so first.
	"log": {
		{"Logger.SetOutput", func(l *listing) {
			l.wraps(1, "io.Writer", "Write")
			l.writes(0, at(l.operands[0].Underlying().(*types.Pointer).Elem()), "it sets the writer")
		}},
		{"SetOutput", func(l *listing) {
			l.wraps(0, "io.Writer", "Write")
			l.s.global[surface(0)] = Why{What: "it keeps it as the writer of the standard logger"}
		}},
		{"Logger.Print Logger.Printf Logger.Println Logger.Fatal Logger.Fatalf Logger.Fatalln Logger.Panic Logger.Panicf Logger.Panicln", func(l *listing) {
			l.wrapped("io.Writer", "Write")
			l.prints(1)
		}},
		{"Logger.Output", func(l *listing) {
			l.wrapped("io.Writer", "Write")
			l.fails()
		}},
		{"Print Printf Println Output Fatal Fatalf Fatalln Panic Panicf Panicln", func(l *listing) {
			l.prints(0)
			l.s.GlobalWrites[AnyCell] = Why{What: "it calls the writer of the standard logger"}
		}},
	},

	// encoding/json/v2_encode.go, v2_decode.go and v2_stream.go, which is what
	// Go 1.27 builds, go through v2.
	"encoding/json": {
		{"Marshal MarshalIndent", func(l *listing) {
			l.encodes(0)
			l.made(true)
			l.fails()
		}},
		{"Unmarshal", func(l *listing) {
			l.decodes(1)
			l.fails()
		}},
		// v2_scanner.go and v2_indent.go: they read data, and write to dst alone.
		{"Valid", nothing},
		{"Compact Indent HTMLEscape", func(l *listing) { l.writes(0, AnyCell, "it writes to the buffer"); clear(l.s.kept) }},
		{"NewEncoder", func(l *listing) {
			l.wraps(0, "io.Writer", "Write")
			l.s.Results[0] = keeping(0)
		}},
		{"Encoder.Encode", func(l *listing) {
			l.wrapped("io.Writer", "Write")
			l.encodes(1)
			l.fails()
		}},
		{"NewDecoder", func(l *listing) {
			l.wraps(0, "io.Reader", "Read")
			l.s.Results[0] = keeping(0)
		}},
		{"Decoder.Decode", func(l *listing) {
			l.wrapped("io.Reader", "Read")
			l.decodes(1)
			l.fails()
		}},
	},
	// encoding/json/v2/arshal.go, arshal_methods.go, arshal_funcs.go and
	// fields.go.
	"encoding/json/v2": {
		{"Marshal", func(l *listing) {
			l.encodes(0)
			l.options(1, 0)
			l.made(true)
			l.fails()
		}},
		{"MarshalWrite", func(l *listing) {
			l.calls(0, "io.Writer", "Write")
			l.encodes(1)
			l.options(2, 1)
			l.fails()
		}},
		{"MarshalEncode", func(l *listing) {
			l.wrapped("io.Writer", "Write")
			l.encodes(1)
			l.options(2, 1)
			l.fails()
		}},
		{"Unmarshal", func(l *listing) {
			l.decodes(1)
			l.options(2, 1)
			l.fails()
		}},
		{"UnmarshalRead", func(l *listing) {
			l.calls(0, "io.Reader", "Read")
			l.decodes(1)
			l.options(2, 1)
			l.fails()
		}},
		{"UnmarshalDecode", func(l *listing) {
			l.wrapped("io.Reader", "Read")
			l.decodes(1)
			l.options(2, 1)
			l.fails()
		}},
	},
	// encoding/json/jsontext/decode.go and encode.go. A decoder reads into a
	// buffer of its own, or takes the bytes a bytes.Buffer holds, and what it
	// gives back can share them. An encoder writes to its writer, and into the
	// room a bytes.Buffer has, as a Write to that does. Both keep their options, which
	// can hold functions that encode or decode.
	"encoding/json/jsontext": {
		{"NewDecoder", func(l *listing) {
			l.wraps(0, "io.Reader", "Read")
			l.s.Results[0] = keeping(0, 1)
		}},
		{"NewEncoder", func(l *listing) {
			l.wraps(0, "io.Writer", "Write")
			l.s.Results[0] = keeping(0, 1)
		}},
		{"Decoder.ReadToken Decoder.ReadValue", func(l *listing) {
			l.wrapped("io.Reader", "Read")
			l.borrows(0)
		}},
	},

	// compress/flate/deflate.go: the steps of a compressor are functions it
	// keeps in fields, each one of its own methods. They write its own buffers.
	"compress/flate": {
		{"NewWriter", func(l *listing) {
			l.wraps(0, "io.Writer", "Write")
			l.s.Results[0] = keeping(0)
		}},
		{"Writer.Reset", func(l *listing) {
			l.wraps(1, "io.Writer", "Write")
			l.writes(0, at(l.operands[0].Underlying().(*types.Pointer).Elem()), "it starts again")
		}},
		{"Writer.Write Writer.Flush Writer.Close", func(l *listing) {
			l.wrapped("io.Writer", "Write")
			l.borrows(0)
		}},
	},

	// bufio/bufio.go and scan.go. Reader.WriteTo and Writer.ReadFrom hand on
	// what they wrap, so they have no row.
	"bufio": {
		{"NewReader NewReaderSize", func(l *listing) {
			// One of a bufio.Reader can be that reader itself.
			l.wraps(0, "io.Reader", "Read")
			l.borrows(0)
		}},
		{"NewWriter NewWriterSize", func(l *listing) {
			l.wraps(0, "io.Writer", "Write", "WriteString")
			l.borrows(0)
		}},
		{"Reader.Reset", func(l *listing) {
			l.wraps(1, "io.Reader", "Read")
			l.writes(0, at(l.operands[0].Underlying().(*types.Pointer).Elem()), "it starts again")
		}},
		{"Writer.Reset", func(l *listing) {
			l.wraps(1, "io.Writer", "Write", "WriteString")
			l.writes(0, at(l.operands[0].Underlying().(*types.Pointer).Elem()), "it starts again")
		}},
		{"Reader.Read", func(l *listing) {
			l.wrapped("io.Reader", "Read")
			l.fills(1, "it fills it")
			l.borrows(0)
		}},
		{"Reader.Peek Reader.Discard Reader.ReadByte Reader.ReadRune Reader.ReadSlice Reader.ReadLine Reader.ReadBytes Reader.ReadString", func(l *listing) {
			l.wrapped("io.Reader", "Read")
			l.borrows(0)
		}},
		{"Writer.Write Writer.WriteByte Writer.WriteRune Writer.WriteString Writer.Flush", func(l *listing) {
			l.wrapped("io.Writer", "Write", "WriteString")
			l.borrows(0)
		}},
		// A Scanner reads into its buffer, one it makes or one Buffer gives it,
		// and gives the bytes to the split function it keeps, ScanLines unless
		// Split sets another. So Buffer and Split count what Scan does.
		{"NewScanner", func(l *listing) {
			l.wraps(0, "io.Reader", "Read")
			l.s.Results[0] = keeping(0)
		}},
		{"Scanner.Buffer", func(l *listing) {
			l.writes(0, at(l.operands[0].Underlying().(*types.Pointer).Elem()), "it sets the buffer")
			l.fills(1, "a scan fills it")
		}},
		{"Scanner.Split", func(l *listing) {
			l.writes(0, at(l.operands[0].Underlying().(*types.Pointer).Elem()), "it sets the function")
			l.function(1, whole(0))
		}},
		{"Scanner.Scan", func(l *listing) { l.wrapped("io.Reader", "Read") }},
	},

	// encoding/csv/reader.go: it reads through a bufio.Reader NewReader makes. A
	// record can share the memory of the last (see ReuseRecord).
	"encoding/csv": {
		{"Reader.Read Reader.ReadAll", func(l *listing) {
			l.wrapped("io.Reader", "Read")
			l.borrows(0)
		}},
	},

	// regexp/regexp.go and exec.go: the machine comes from a pool, and is
	// cleared. No text is written, and a result can be a part of it.
	"regexp": {
		{"Regexp.Match Regexp.MatchString Regexp.FindIndex Regexp.FindString Regexp.FindStringIndex Regexp.FindStringSubmatch Regexp.FindStringSubmatchIndex Regexp.FindSubmatchIndex Regexp.FindAllIndex Regexp.FindAllString Regexp.FindAllStringIndex Regexp.FindAllStringSubmatch Regexp.FindAllStringSubmatchIndex Regexp.FindAllSubmatchIndex Regexp.ReplaceAllString Regexp.ReplaceAllLiteralString Regexp.ReplaceAll Regexp.ReplaceAllLiteral", func(l *listing) { l.made(true) }},
		{"Regexp.Find Regexp.FindSubmatch Regexp.FindAll Regexp.FindAllSubmatch", func(l *listing) { l.borrows(1) }},
		{"Regexp.MatchReader Regexp.FindReaderIndex Regexp.FindReaderSubmatchIndex", func(l *listing) {
			l.calls(1, "io.RuneReader", "ReadRune")
			l.made(true)
		}},
	},

	// encoding/asn1/marshal.go: it reads through reflection and calls no method
	// of the value. A decoder reads with a parser of its own, so it is read.
	"encoding/asn1": {
		{"Marshal MarshalWithParams", func(l *listing) { l.made(true) }},
		// encoding/asn1/asn1.go: it fills val by reflection, where a RawValue or
		// a BitString keeps a part of the input, and gives back the rest.
		{"Unmarshal UnmarshalWithParams", func(l *listing) {
			// A pointer or a slice in it is replaced, and not followed.
			why := Why{What: "it fills what it is given"}
			put(l.s.writes, surface(1), AnyCell, why)
			l.s.keeps(0, 1, why)
			l.parses()
		}},
	},
	// crypto/aes/aes.go: it expands the key into a new cipher.
	"crypto/aes": {{"NewCipher", func(l *listing) { l.made(true) }}},
	// xxhash_asm.go and xxhash_other.go: they read b, the latter into the digest.
	"github.com/cespare/xxhash/v2": {
		{"Sum64", nothing},
		{"writeBlocks", func(l *listing) { l.moves(0) }},
	},
	// crypto/x509/x509.go: it reads the templates and the keys, has the private
	// key sign bytes of its own, and gives back new ones.
	"crypto/x509": {
		{"CreateCertificate", func(l *listing) {
			l.calls(0, "io.Reader", "Read")
			l.calls(4, "crypto.Signer", "Public", "Sign", "SignMessage", "Equal")
			l.made(true)
		}},
		// parser.go, sec1.go and pkcs8.go: they slice and copy the encoding, their
		// only operand. A certificate and an Ed25519 key keep a part of it.
		{"ParseCertificate ParsePKIXPublicKey ParseECPrivateKey ParsePKCS8PrivateKey", (*listing).parses},
	},
	// crypto/ecdsa/ecdsa.go: these compare the curve with those of the package,
	// and call nothing of another. What they keep of a private key is a copy, by
	// a weak pointer.
	"crypto/ecdsa": {
		{"PublicKey.Bytes PrivateKey.Bytes", func(l *listing) { l.made(true) }},
		{"PublicKey.Equal PrivateKey.Equal", nothing},
		// ecdsa_legacy.go: these call a curve of the caller's own. Verify gives
		// its ScalarMult the coordinates of the key, which no curve is known to
		// change. The reader is one GODEBUG=cryptocustomrand=1 has them read.
		{"GenerateKey", func(l *listing) {
			l.calls(0, "elliptic.Curve", "Params", "ScalarBaseMult")
			l.calls(1, "io.Reader", "Read")
			l.borrows(0)
		}},
		{"Sign SignASN1", func(l *listing) {
			l.calls(0, "io.Reader", "Read")
			l.calls(1, "elliptic.Curve", "Params", "ScalarBaseMult")
			l.made(true)
		}},
		{"PrivateKey.Sign", func(l *listing) {
			l.calls(0, "elliptic.Curve", "Params", "ScalarBaseMult")
			l.calls(1, "io.Reader", "Read")
			l.calls(3, "crypto.SignerOpts", "HashFunc")
			l.made(true)
		}},
		{"Verify VerifyASN1", func(l *listing) { l.calls(0, "elliptic.Curve", "Params", "Add", "ScalarMult", "ScalarBaseMult") }},
	},

	// database/sql/convert.go and sql.go. The list of arguments is read, and each
	// value goes to the driver, or to its own method Value first. What a driver
	// does with a []byte or a pointer, and with the context, nothing here says.
	"database/sql": {
		{`DB.Exec DB.ExecContext DB.Query DB.QueryContext DB.QueryRow DB.QueryRowContext Tx.Exec Tx.ExecContext Tx.Query
		Tx.QueryContext Tx.QueryRow Tx.QueryRowContext Conn.ExecContext Conn.QueryContext Conn.QueryRowContext Stmt.Exec
		Stmt.ExecContext Stmt.Query Stmt.QueryContext Stmt.QueryRow Stmt.QueryRowContext`, func(l *listing) {
			why := Why{What: "it gives it to the driver"}
			last := len(l.operands) - 1
			l.moves(0)
			l.calls(last, "driver.Valuer", "Value")
			l.s.unknown[deeper(last)] = why
			for o := 1; o < last; o++ {
				if refers(l.operands[o]) {
					l.s.unknown[surface(o)] = why
				}
			}
			l.s.GlobalWrites[AnyCell] = why
			l.made(false)
		}},
		// It fills each destination, or calls its method Scan.
		{"Row.Scan Rows.Scan", func(l *listing) {
			put(l.s.writes, deeper(1), AnyCell, Why{What: "it fills what it is given"})
			l.calls(1, "sql.Scanner", "Scan")
			l.moves(0)
			l.s.GlobalWrites[AnyCell] = Why{What: "it closes the rows of the driver"}
		}},
	},

	// net/http/internal/sniff.go: each signature only reads the bytes.
	"net/http/internal": {{"DetectContentType", nothing}},
	// net/http/transport.go and http2.go: CloseIdleConnections sets HTTP/2 up
	// where nothing did, in fields a caller sees, and closes connections.
	"net/http": {
		{"Transport.CloseIdleConnections", func(l *listing) {
			why := Why{What: "it may set up HTTP/2 in it"}
			for _, name := range []string{"TLSClientConfig", "HTTP2", "TLSNextProto"} {
				field, _ := l.fieldOf("net/http", "Transport", name)
				put(l.s.writes, surface(0), field, why)
			}
			_, protocols := l.fieldOf("net/http", "Transport", "TLSNextProto")
			put(l.s.writes, deeper(0), protocols, why)
			field, _ := l.fieldOf("crypto/tls", "Config", "NextProtos")
			put(l.s.writes, deeper(0), field, why)
			l.calls(0, "net.Conn", "Close", "CloseIdleConnections")
		}},
	},

	// runtime/map.go, by linkname: the copy shares what its keys and values
	// lead to.
	"maps": {{"clone", func(l *listing) { l.s.Results[0] = Result{Fresh: true, in: setOf(deeper(0))} }}},

	// errors/wrap.go: As sets its target to an error of the chain, or calls an As
	// method that does.
	"errors": {
		{"As", func(l *listing) {
			put(l.s.writes, surface(1), AnyCell, Why{What: "it sets the target"})
			l.calls(0, "error", "As", "Unwrap")
			// An As method gets the target, with what is there already.
			for _, on := range []part{surface(0), deeper(0)} {
				l.s.handed[hand{on: on, method: "As"}] = whole(1)
			}
			l.s.keeps(0, 1, Why{What: "it sets the target to the error"})
		}},
		{"AsType", func(l *listing) {
			l.calls(0, "error", "As", "Unwrap")
			l.borrows(0)
		}},
	},

	// context/context.go: a new context registers with its parent, in fields only
	// the package reads, and asks a parent of another type through its methods. A
	// CancelFunc ends the context, in such fields too.
	"context": {
		{"WithValue WithoutCancel", func(l *listing) { l.derives(0) }},
		{"WithCancel WithTimeout WithTimeoutCause WithDeadline WithDeadlineCause", func(l *listing) {
			l.derives(0)
			l.s.Results[1] = Result{inert: true}
		}},
		// A CancelCauseFunc also keeps the cause it is given.
		{"WithCancelCause", func(l *listing) {
			l.derives(0)
			l.s.Results[1] = Result{Fresh: true}
		}},
		// It calls the function on a goroutine of its own, once the context is
		// done.
		{"AfterFunc", func(l *listing) {
			l.derives(0)
			l.function(1)
			l.s.global[surface(1)] = Why{What: "it keeps the function until the context is done"}
			l.s.Results[0] = keeping(0, 1)
		}},
	},

	// syscall/env_*.go: it copies the environment once, by a function in a
	// variable, and looks the name up there.
	"syscall": {{"Getenv", nothing}},
	// internal/testlog/log.go: package testing alone sets the logger, which
	// records the name.
	"internal/testlog": {{"Getenv Open Stat", nothing}},

	// unique/handle.go: it keeps the value, with its strings copied, in a table
	// that no other code sees, and gives back a pointer to that.
	"unique": {{"Make", func(l *listing) {
		l.s.global[surface(0)] = Why{What: "it keeps it in a table"}
		l.s.global[deeper(0)] = l.s.global[surface(0)]
		l.made(false)
	}}},

	// time/sleep.go and tick.go: the runtime holds the state of a timer.
	"time": {
		{"Timer.Stop Timer.Reset Ticker.Stop Ticker.Reset", nothing},
		// time/zoneinfo_*.go: it loads the zone of the machine into localLoc.
		{"initLocal", nothing},
	},

	// sync/atomic/doc.go, type.go and value.go. A function works on the address
	// it is given first, and a method on its receiver.
	"sync/atomic": {
		{product(atomicNumbers+" Pointer", "", "Load", true) + " " + product(atomicNumbers+" Bool Pointer Value", ".", "Load", false), func(l *listing) { l.borrows(0) }},
		{product(atomicNumbers, "", "Add And Or", true) + " " + product(atomicNumbers+" Pointer", "", atomicWrites, true) + " " +
			product(atomicNumbers, ".", "Add And Or", false) + " " + product(atomicNumbers+" Bool Pointer Value", ".", atomicWrites, false), func(l *listing) {
			c := AnyCell
			if p, ok := l.operands[0].Underlying().(*types.Pointer); ok {
				c = at(p.Elem())
			}
			l.writes(0, c, "it stores atomically")
			l.borrows(0)
		}},
	},

	// sync/*.go and internal/sync. What a lock, a WaitGroup or a Once writes of
	// itself nothing else reads.
	"sync": {
		{"Mutex.Lock Mutex.TryLock Mutex.Unlock RWMutex.Lock RWMutex.TryLock RWMutex.Unlock RWMutex.RLock RWMutex.TryRLock RWMutex.RUnlock WaitGroup.Add WaitGroup.Done WaitGroup.Wait Cond.Signal Cond.Broadcast", nothing},
		{"RWMutex.RLocker", func(l *listing) { l.borrows(0) }},
		{"Once.Do", func(l *listing) { l.function(1) }},
		{"WaitGroup.Go", func(l *listing) {
			l.function(1)
			l.s.global[surface(1)] = Why{What: "it gives it to a goroutine"}
		}},
		{"NewCond", func(l *listing) { l.s.Results[0] = keeping(0) }},
		{"Cond.Wait", func(l *listing) { l.calls(0, "sync.Locker", "Lock", "Unlock") }},
		// Get calls New where the pool is empty.
		{"Pool.Get", func(l *listing) {
			l.holds(0)
			l.borrows(0)
			l.s.Results[0].Global = true
		}},
		{"Pool.Put", func(l *listing) {
			l.writes(0, at(l.operands[0].Underlying().(*types.Pointer).Elem()), "it keeps it in the pool")
			l.s.global[surface(1)] = Why{What: "it keeps it in a sync.Pool"}
		}},
		{"Map.Load", func(l *listing) { l.borrows(0) }},
		{"Map.Store Map.LoadOrStore Map.LoadAndDelete Map.Delete Map.Swap Map.CompareAndSwap Map.CompareAndDelete Map.Clear", func(l *listing) {
			l.writes(0, at(l.operands[0].Underlying().(*types.Pointer).Elem()), "it changes the sync.Map")
			l.gives()
		}},
		{"Map.Range", func(l *listing) { l.function(1, setOf(deeper(0)), setOf(deeper(0))) }},
	},

	// runtime/*.go.
	"runtime": {
		{"Caller GC GOMAXPROCS GOROOT Goexit Gosched KeepAlive LockOSThread NumCPU NumCgoCall NumGoroutine UnlockOSThread Version Func.Name", nothing},
		{"FuncForPC", func(l *listing) { l.made(false) }},
		// mprof.go, extern.go, mstats.go: each fills what it is given.
		{"Stack", func(l *listing) { l.fills(0, "it writes the trace into it") }},
		{"Callers", func(l *listing) {
			put(l.s.writes, surface(1), Cell{Type: "uintptr"}, Why{What: "it writes the callers into it"})
		}},
		{"ReadMemStats", func(l *listing) { l.writes(0, AnyCell, "it fills it") }},
		// symtab.go: the frames keep the slice, and move on over it.
		{"CallersFrames", func(l *listing) { l.s.Results[0] = keeping(0) }},
		{"Frames.Next", func(l *listing) {
			l.moves(0)
			l.borrows(0)
		}},
		// mfinal.go: the function runs on another goroutine, once nothing leads
		// to the object.
		{"SetFinalizer", func(l *listing) {
			l.s.global[surface(1)] = Why{What: "it keeps the function until it runs"}
		}},
	},
}

// keeping is a new object that keeps the operands.
func keeping(os ...int) Result {
	r := Result{Fresh: true}
	for _, o := range os {
		r.in.add(surface(o))
		r.in.add(deeper(o))
	}
	return r
}

func hashBlock(l *listing) {
	l.moves(0)
}

// derives gives a context that keeps the operands, made from operand o.
func (l *listing) derives(o int) {
	l.calls(o, "context.Context", "Deadline", "Done", "Err", "Value", "AfterFunc")
	var kept []int
	for o, t := range l.operands {
		if refers(t) {
			kept = append(kept, o)
		}
	}
	l.s.Results[0] = keeping(kept...)
}

// encodes has the function encode operand o: it reads it through reflection,
// and calls the methods that encode a value, at any depth. IsZero is one, for
// a field with the option omitzero.
func (l *listing) encodes(o int) {
	l.calls(o, "encoding", "MarshalJSON", "MarshalJSONTo", "MarshalText", "AppendText", "IsZero")
}

// decodes has the function fill operand o, and what a pointer or a map already
// there leads to as well. The methods that decode a value must not keep or
// change the text, which their documentation says.
func (l *listing) decodes(o int) {
	put(l.s.writes, surface(o), AnyCell, Why{What: "it fills what it is given"})
	put(l.s.writes, deeper(o), AnyCell, Why{What: "it fills what it is given"})
	l.calls(o, "encoding", "UnmarshalJSON", "UnmarshalJSONFrom", "UnmarshalText")
}

// options has the function call those the options, operand o, hold with the
// value, alone or after an encoder or a decoder.
func (l *listing) options(o, value int) { l.holds(o, whole(value), whole(value)) }

// typeMethod reports a method of reflect.Type, or of the same interface in
// internal/reflectlite. Both have methods that are not exported, so only the
// type descriptors of those packages have them all. Each method reads what the
// compiler and the runtime made, and gives a part of it.
func typeMethod(m *types.Func) bool {
	switch m.FullName() {
	case "(reflect.Type)." + m.Name(), "(internal/reflectlite.Type)." + m.Name():
		return true
	}
	return false
}

// promise is what the documentation of an interface says each of its
// implementations does with what a method is given. None keeps or changes
// it, but for a method that fills a []byte.
type promise struct {
	// fills is set for one that writes into the []byte it is given.
	fills bool
	// gives is set where a result may lead to what the method is given.
	gives bool
	// runs names the methods it may call on what it is given: the one of the
	// interface, and those package io looks for beside it.
	runs string
}

// promised gives the promise of an interface method, or false. A method is
// known by its name and signature, since each library declares io.Writer's
// method in interfaces of its own.
func promised(m *types.Func) (promise, bool) {
	sig := m.Signature()
	names := func(vs *types.Tuple) []string {
		var out []string
		for v := range vs.Variables() {
			out = append(out, typeString(v.Type()))
		}
		return out
	}
	params, results := names(sig.Params()), names(sig.Results())
	is := func(in, out []string) bool { return slices.Equal(params, in) && slices.Equal(results, out) }
	count := []string{"int", "error"}
	switch m.Name() {
	case "Write":
		// io.Writer: Write must not modify the slice data, even temporarily.
		// Implementations must not retain p.
		return promise{}, is([]string{"[]uint8"}, count)
	case "WriteAt":
		// io.WriterAt says the same of p.
		return promise{}, is([]string{"[]uint8", "int64"}, count)
	case "Read":
		// io.Reader: implementations must not retain p.
		return promise{fills: true}, is([]string{"[]uint8"}, count)
	case "ReadAt":
		return promise{fills: true}, is([]string{"[]uint8", "int64"}, count)
	case "ReadFrom":
		// io.ReaderFrom: ReadFrom reads data from r until EOF or error. Any error
		// except EOF encountered during the read is also returned.
		return promise{gives: true, runs: "Read WriteTo"}, is([]string{"io.Reader"}, []string{"int64", "error"})
	case "WriteTo":
		// io.WriterTo says the same of writes to w.
		return promise{gives: true, runs: "Write WriteString ReadFrom"}, is([]string{"io.Writer"}, []string{"int64", "error"})
	case "Sum":
		// hash.Hash: Sum appends the current hash to b and returns the
		// resulting slice.
		return promise{fills: true, gives: true}, is([]string{"[]uint8"}, []string{"[]uint8"})
	case "Is":
		// errors.Is: an Is method should only shallowly compare err and the
		// target.
		return promise{}, is([]string{"error"}, []string{"bool"})
	case "Value":
		// context.Context: Value returns the value for key.
		if len(params) == 1 && m.Pkg() != nil && m.Pkg().Path() == "context" {
			return promise{gives: true}, true
		}
	}
	// A reflect.Type describes a type, which nothing changes.
	if recv := sig.Recv(); recv != nil && m.Pkg() != nil && (m.Pkg().Path() == "reflect" || m.Pkg().Path() == "internal/reflectlite") && strings.HasSuffix(typeString(recv.Type()), ".Type") {
		return promise{}, true
	}
	// A method that is given nothing can change only its own receiver.
	return promise{}, len(params) == 0
}

// writesOut reports a Write or WriteAt method of io.Writer or io.WriterAt,
// which must not change or keep the slice, whichever type has it.
func writesOut(m *types.Func) bool {
	_, ok := promised(m)
	return ok && (m.Name() == "Write" || m.Name() == "WriteAt")
}

// Promised reports an interface method whose documentation says it changes
// and keeps nothing it is given.
func Promised(m *types.Func) bool {
	p, ok := promised(m)
	return ok && p == (promise{})
}
