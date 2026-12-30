// Package templates holds the fixtures for package variables that hold a
// template, which a scenario reads as a library object.
package templates

import (
	"html/template"
	"io"
)

type page struct {
	code   string
	failed bool
	done   bool
}

func fresh() *page { return &page{code: "ABCD"} }

// waiting is parsed once from text the package holds.
var waiting = template.Must(template.New("waiting").Parse(`<p>Code {{.}}</p>`))

// render executes the template, which follows the outside call policy:
// it may fail or not.
func (p *page) render() {
	if err := waiting.Execute(io.Discard, p.code); err != nil {
		p.failed = true
	}
	p.done = true
}

// tree reads the template's parse tree, a field the check does not look
// into.
func (p *page) tree() {
	p.failed = waiting.Tree == nil
	p.done = true
}

// text is a variable, so a template parsed from it is not read.
var text = `<p>{{.}}</p>`

var fromVar = template.Must(template.New("var").Parse(text))

func (p *page) renderVar() {
	_ = fromVar.Execute(io.Discard, p.code)
	p.done = true
}

// added is made by waiting's New method, which adds a template to one made
// before, not by the package's New.
var added = template.Must(waiting.New("added").Parse(`<p>added</p>`))

func (p *page) renderAdded() {
	_ = added.Execute(io.Discard, p.code)
	p.done = true
}

// wrapped embeds a template, whose Tree it promotes.
type wrapped struct{ *template.Template }

func (p *page) promoted() {
	w := wrapped{waiting}
	p.failed = w.Tree == nil
	p.done = true
}

func (p *page) dereferenced() {
	p.failed = (*waiting).Tree == nil
	p.done = true
}

// visit has a method a template's text may call, as {{.Touch}}.
type visit struct{ n int }

func (v visit) Touch() string { return "touched" }

func (p *page) renderVisit() {
	_ = waiting.Execute(io.Discard, visit{n: 1})
	p.done = true
}

// lookup asks the template for one of its templates, which may be one the
// program holds.
func (p *page) lookup() {
	p.failed = waiting.Lookup("waiting") == waiting
	p.done = true
}

// hooks holds a function a template's {{call .F}} runs.
type hooks struct{ F func() string }

func (p *page) renderHooks() {
	_ = waiting.Execute(io.Discard, hooks{F: func() string { p.failed = true; return "" }})
	p.done = true
}

// pageWriter is a writer of the package, whose Write a template runs.
type pageWriter struct{ p *page }

func (w pageWriter) Write(b []byte) (int, error) {
	w.p.failed = true
	return len(b), nil
}

func (p *page) renderToPage() {
	_ = waiting.Execute(pageWriter{p}, p.code)
	p.done = true
}

// renderWrapped writes through a struct that embeds io.Writer, whose Write
// is that of what the interface holds.
func (p *page) renderWrapped() {
	_ = waiting.Execute(struct{ io.Writer }{io.Discard}, p.code)
	p.done = true
}
