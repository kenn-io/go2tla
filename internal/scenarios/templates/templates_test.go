package templates

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func neverFails(p *page) bool  { return !p.done || !p.failed }
func alwaysFails(p *page) bool { return !p.done || p.failed }

// A template a package variable holds, made by template.Must of New and
// Parse of a constant, is read as a library object: Execute follows the
// outside call policy, so it may fail and may not.
func TestATemplateVariableIsRead(t *testing.T) {
	scenariotest.Breaks(t, fresh, (*page).render, "NeverFails", neverFails)
	scenariotest.Breaks(t, fresh, (*page).render, "AlwaysFails", alwaysFails)
}

// A writer that embeds io.Writer runs the Write of what that interface
// holds, which may be anything, so the outside call policy refuses it.
// The template's own check, which asks whose Write runs, lets it by.
func TestATemplateWritesThroughAnEmbeddedWriter(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*page).renderWrapped, "OK", neverFails),
		"templates.go:111:6: waiting.Execute (template.Template.Execute) is outside the package the check reads, and is given struct{io.Writer}{…}")
}

// A template declared another way is refused, and so is a read of its
// fields.
func TestATemplateTheCheckCannotReadIsRefused(t *testing.T) {
	files := modelcheck.SourceScenario{File: "testdata/files/files.go", Setup: "fresh", Actors: map[string]string{"a": "renderFiles"}}
	scenariotest.Refused(t, files,
		"fromFiles is a package variable of type *template.Template, which a scenario check reads only where it is declared as template.Must(template.New(name).Parse(text)) with text a constant")
	scenariotest.Refusals(t, fresh, "OK", neverFails, []scenariotest.Refusal[*page]{
		{(*page).tree, "waiting.Tree is a field of a *template.Template, which the model holds without its fields"},
		{(*page).promoted, "w.Tree is a field of a "},
		{(*page).dereferenced, "(*waiting).Tree is a field of a "},
		{(*page).renderVar, "fromVar is a package variable of type *template.Template, which a scenario check reads only where it is declared as"},
		{(*page).renderAdded, "added is a package variable of type *template.Template, which a scenario check reads only where it is declared as"},
		{(*page).renderVisit, "waiting.Execute gives the template visit{…}, of type visit, which has methods, which the template's text may call"},
		{(*page).lookup, "waiting.Lookup is a method of a template other than Execute and ExecuteTemplate, which a scenario check does not read"},
		{(*page).renderHooks, "a function, which {{call}} runs"},
		{(*page).renderToPage, "waiting.Execute writes to pageWriter{…}, whose Write, a method of the package, the template runs"},
	})
}
