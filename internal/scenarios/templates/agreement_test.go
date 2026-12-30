package templates

import (
	"fmt"
	"io"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func (p *page) field(s string) string {
	p.code += s
	return s
}

func TestTemplateArgumentsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*page){
		"a template alias evaluates its data once": func(p *page) {
			tmpl := waiting
			_ = tmpl.Execute(io.Discard, struct{ Code string }{p.field("data")})
		},
		"the template name is evaluated before its data": func(p *page) {
			_ = waiting.ExecuteTemplate(io.Discard, p.field("waiting"), p.field("data"))
		},
	}, func(p *page) string {
		return fmt.Sprintf(`Box["code"] = %q`, p.code)
	})
}
