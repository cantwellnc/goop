package funcleak

import (
	"os"
	"text/template"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }

// External code (text/template) calls the func and prints its result with fmt.
// containsPHI does not look through func types.
func a(p P) {
	t := template.Must(template.New("t").Funcs(template.FuncMap{"get": func() P { return p }}).Parse("{{get}}")) // MISSED
	_ = t.Execute(os.Stdout, nil)
}
func b(p P) {
	t := template.Must(template.New("t").Parse("{{call .}}"))
	_ = t.Execute(os.Stdout, func() P { return p }) // MISSED
}
