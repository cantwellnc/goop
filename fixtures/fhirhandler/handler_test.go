package fhirhandler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

const body = `{"resourceType":"Patient","id":"pat-001","ward":"4W",
 "name":[{"family":"Zxqvy","given":["Quimbleton"]}],
 "identifier":[{"type":{"coding":[{"code":"MR"}]},"value":"MRN-7731905"}],
 "birthDate":"1987-03-09"}`

func do(h http.Handler, method, path, ct, b string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(b))
	if ct != "" {
		r.Header.Set("Content-Type", ct)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestCreateAndSummary(t *testing.T) {
	s := &Server{Repo: NewRepo()}
	h := s.Routes()
	if w := do(h, "POST", "/patients", "application/fhir+json", body); w.Code != 201 {
		t.Fatalf("create: %d", w.Code)
	}
	w := do(h, "GET", "/patients/pat-001", "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ward":"4W"`) {
		t.Fatalf("summary: %d %s", w.Code, w.Body)
	}
	for _, s := range []string{"Zxqvy", "Quimbleton", "MRN-7731905", "1987"} {
		if strings.Contains(w.Body.String(), s) {
			t.Errorf("summary leaked %q", s)
		}
	}
}

func TestRejectionEchoesNothing(t *testing.T) {
	h := (&Server{Repo: NewRepo()}).Routes()
	for _, bad := range []string{
		strings.Replace(body, "1987-03-09", "1987-13-45", 1),
		strings.Replace(body, `"family"`, `"Zxqvy"`, 1),
		`{"resourceType":"Patient","id":"Quimbleton MRN-7731905"}`,
		body + "Zxqvy",
	} {
		w := do(h, "POST", "/patients", "application/json", bad)
		if w.Code != 400 {
			t.Fatalf("want 400, got %d", w.Code)
		}
		for _, s := range []string{"Zxqvy", "Quimbleton", "MRN-7731905", "1987-13", "13-45"} {
			if strings.Contains(w.Body.String(), s) {
				t.Errorf("response echoed %q: %s", s, w.Body)
			}
		}
	}
}

// ---- the one thing in the design that pushes against reading the body ----

// rawBodyUses finds selector expressions named Body or calls to ReadAll in the
// non-test Go files of dir. It is a convention check on syntax, not a proof:
// it is defeated by aliasing (b := r.Header; reflect; a helper in another
// package). It exists so that the easy mistake fails a test run.
func rawBodyUses(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	var found []string
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			return nil, err
		}
		ast.Inspect(af, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok && (s.Sel.Name == "Body" || s.Sel.Name == "ReadAll") {
				found = append(found, fset.Position(s.Pos()).String())
			}
			return true
		})
	}
	return found, nil
}

func TestNoRawBodyAccessInHandlers(t *testing.T) {
	found, err := rawBodyUses(".")
	if err != nil || len(found) != 0 {
		t.Fatalf("handler package reads the raw body: %v %v", found, err)
	}
}

func TestRawBodyLintCatchesTheBadVersion(t *testing.T) {
	found, err := rawBodyUses("rawbody")
	if err != nil || len(found) != 2 {
		t.Fatalf("lint should flag r.Body and io.ReadAll in rawbody: %v %v", found, err)
	}
}
