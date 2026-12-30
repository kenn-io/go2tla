// Package files holds a template parsed from files, which would panic
// where the files are missing, so it is read and never built.
package files

import (
	"html/template"
	"io"
)

type page struct{ code string }

func fresh() *page { return &page{code: "ABCD"} }

// fromFiles is parsed from files, which the check does not read.
var fromFiles = template.Must(template.New("files").ParseFiles("page.html"))

func renderFiles(p *page) { _ = fromFiles.Execute(io.Discard, p.code) }
