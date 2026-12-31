package checker

import (
	"go/ast"
	"go/constant"
	"go/types"
	"strings"
)

// Rules for text that leaves through errors, logs and prints. They run on non-test
// files of packages that are not trusted:
//
//	PHI009 in an ingestion package, an argument of an error constructor, logger or print
//	       call is non-constant data. Ingestion code holds raw input as plain strings and
//	       bytes before sealing it, so any such value may be PHI: a next-page URL, an
//	       upstream response body, a raw reference, an input-quoting decode error.
//	PHI010 outside ingestion packages, such an argument is a URL (url.URL, url.Values,
//	       http.Header), is built from an incoming request's URL, query, headers, form
//	       or path values, or is raw bytes printed as text. A query string or path segment
//	       can carry a patient identifier; bytes in a message are usually a body.
//
// Both look at each argument's type and syntax, not where its value came from. A value
// copied into a local variable first is judged by its type alone: for PHI009 that is
// still enough, because every non-constant string is reported; for PHI010 a request
// value laundered through a variable of type string is missed (see docs/18-adoption.md).
func init() { extraRules = append(extraRules, outputRules) }

// inIngest reports whether path is at or below one of the ingestion paths.
func (c *checker) inIngest(path string) bool {
	for _, p := range c.ingest {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

// output describes one call whose arguments become error text, log text or printed text.
type output struct {
	name   string // for messages
	format int    // index of the printf format argument, or -1
	first  int    // index of the first argument that is output (Fprint's writer is not)
	only   int    // if >= 0, the only argument that is output (http.Error's message)
}

// outputOf classifies a call. It returns ok=false for calls that do not emit text.
func (c *checker) outputOf(call *ast.CallExpr) (output, bool) {
	if id, ok := unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := c.info.Uses[id].(*types.Builtin); ok {
			switch b.Name() {
			case "panic", "print", "println":
				return output{name: "builtin " + b.Name(), format: -1, only: -1}, true
			}
			return output{}, false
		}
	}
	fn := c.callee(call.Fun)
	if fn == nil || fn.Pkg() == nil {
		return output{}, false
	}
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil {
		return output{}, false
	}
	name, pkg := fn.Name(), fn.Pkg().Path()
	recv := ""
	if sig.Recv() != nil {
		t := sig.Recv().Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		if n, ok := t.(*types.Named); ok {
			recv = n.Obj().Name()
		}
	}
	o := output{name: fn.FullName(), format: -1, only: -1}
	printf := strings.HasSuffix(name, "f")
	switch {
	case pkg == "fmt" && recv == "":
		switch name {
		case "Print", "Println", "Printf", "Errorf":
		case "Fprint", "Fprintln", "Fprintf":
			o.first = 1
		default: // Sprint* builds strings for other uses; its result is judged where it lands
			return output{}, false
		}
		if printf {
			o.format = o.first
		}
	case pkg == "errors" && recv == "" && (name == "New" || name == "Join"):
	case pkg == "log" && (recv == "" || recv == "Logger"):
		if !(strings.HasPrefix(name, "Print") || strings.HasPrefix(name, "Fatal") || strings.HasPrefix(name, "Panic") || name == "Output") {
			return output{}, false
		}
		if name == "Output" {
			o.first = 1 // calldepth
		}
		if printf {
			o.format = 0
		}
	case pkg == "log/slog" && (recv == "" || recv == "Logger"):
		switch name {
		case "New", "Default", "SetDefault", "SetLogLoggerLevel", "NewTextHandler", "NewJSONHandler", "NewLogLogger", "Handler", "Enabled":
			return output{}, false
		}
	case pkg == "net/http" && recv == "" && name == "Error":
		o.only = 1
	default:
		return output{}, false
	}
	return o, true
}

// args returns the output arguments of a call with the fmt verb each one fills
// (0 when there is no constant format, or for the format itself).
func (c *checker) outputArgs(call *ast.CallExpr, o output) (args []ast.Expr, verbs []rune) {
	if o.only >= 0 {
		if o.only < len(call.Args) {
			return []ast.Expr{call.Args[o.only]}, []rune{0}
		}
		return nil, nil
	}
	var fv []rune
	if o.format >= 0 && o.format < len(call.Args) {
		if tv, ok := c.info.Types[call.Args[o.format]]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
			fv = formatVerbs(constant.StringVal(tv.Value))
		}
	}
	for i := o.first; i < len(call.Args); i++ {
		args = append(args, call.Args[i])
		v := rune(0)
		if o.format >= 0 && i > o.format && fv != nil && i-o.format-1 < len(fv) {
			v = fv[i-o.format-1]
		}
		verbs = append(verbs, v)
	}
	return args, verbs
}

// formatVerbs lists the verb that consumes each operand of a printf format, with '*'
// for a width or precision operand. It returns nil for explicit argument indexes,
// which it does not follow; every operand is then judged by its type alone.
func formatVerbs(f string) []rune {
	var out []rune
	for i := 0; i < len(f); i++ {
		if f[i] != '%' {
			continue
		}
		if i+1 < len(f) && f[i+1] == '%' {
			i++
			continue
		}
		for i++; i < len(f); i++ {
			ch := f[i]
			if ch == '[' {
				return nil
			}
			if ch == '*' {
				out = append(out, '*')
				continue
			}
			if strings.IndexByte("+-# 0.123456789", ch) < 0 {
				out = append(out, rune(ch))
				break
			}
		}
	}
	return out
}

func outputRules(c *checker, path string, files []*ast.File) {
	if c.trusted[path] {
		return
	}
	ingest := c.inIngest(path)
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			o, ok := c.outputOf(call)
			if !ok {
				return true
			}
			args, verbs := c.outputArgs(call, o)
			for i, a := range args {
				switch {
				case ingest:
					c.ingestArg(a, verbs[i], o)
				case o.only < 0:
					// http.Error answers the client that sent the request, so echoing its
					// own path value back is not a disclosure; PHI010 leaves it alone.
					c.requestArg(a, verbs[i], o)
				}
			}
			return true
		})
	}
}

// ingestArg reports PHI009 for an output argument in an ingestion package unless it is
// one of the shapes that cannot carry input text.
func (c *checker) ingestArg(e ast.Expr, verb rune, o output) {
	tv, ok := c.info.Types[e]
	if !ok || tv.Type == nil {
		return
	}
	t := tv.Type
	switch {
	case tv.Value != nil: // a constant is in the source, not the input
		return
	case tv.IsNil():
		return
	case verb == 'T': // %T prints the type's name only
		return
	case c.containsPHI(t): // PHI001 and PHI002 report Sensitive values
		return
	case numeric(t): // counts, sizes, positions, status codes, durations, levels
		return
	case namedIs(t, "context", "Context"): // slog's ...Context functions take one; it is not printed
		return
	case namedIs(t, "log/slog", "Attr"), namedIs(t, "log/slog", "Value"):
		// Built through slog.String, slog.Any and so on, whose arguments this rule checks.
		return
	}
	if c.safeError(e) || c.fixedText(e) {
		return
	}
	what := c.ts(t) + " value"
	if b, ok := t.Underlying().(*types.Basic); ok && b.Info()&types.IsString != 0 {
		what = "non-constant " + c.ts(t)
	}
	why := "ingestion code holds raw input as plain values before sealing it, so this may be PHI"
	switch {
	case urlish(t):
		why = "a URL's path and query can carry patient identifiers"
	case isBytes(t):
		why = "bytes read in an adapter (for example an upstream response body) may be PHI"
	case types.Implements(t, errorType):
		what = "error value of type " + c.ts(t)
		why = "errors from parsers, decoders and clients can quote their input (strconv, encoding/json, *url.Error)"
	}
	c.report(e, "PHI009", "%s passed to %s in an ingestion package: %s. Use a constant message, numbers, %%T, a sentinel error, or (*url.Error).Err", what, o.name, why)
}

var errorType = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)

// safeError reports error expressions whose text cannot come from input:
//   - a package-level error variable (a sentinel such as io.EOF or ErrNotFound): its
//     text is fixed when the program starts;
//   - the Err field of a *url.Error: url.Error's own text includes the request URL, but
//     Err is the transport's failure (dial, TLS, timeout, context), which names hosts
//     and ports, not paths or queries;
//   - ctx.Err() and context.Cause(ctx) on a context with no custom cause: a context error;
//   - a call to errors.New, fmt.Errorf or errors.Join, whose own arguments this rule checks;
//   - a value of a concrete error type declared in an ingestion package, whose Error
//     method is ingestion code that people review (fhir.Error, sqlrow.Error).
func (c *checker) safeError(e ast.Expr) bool {
	e = unparen(e)
	switch e := e.(type) {
	case *ast.Ident:
		return c.sentinel(c.info.Uses[e])
	case *ast.SelectorExpr:
		if s := c.info.Selections[e]; s != nil {
			return s.Kind() == types.FieldVal && e.Sel.Name == "Err" && namedIs(receiverType(s), "net/url", "Error")
		}
		return c.sentinel(c.info.Uses[e.Sel]) // a qualified identifier such as io.EOF
	case *ast.CallExpr:
		fn := c.callee(e.Fun)
		if fn == nil || fn.Pkg() == nil {
			return false
		}
		sig, _ := fn.Type().(*types.Signature)
		switch p := fn.Pkg().Path(); {
		case p == "context" && fn.Name() == "Err" && sig != nil && sig.Recv() != nil:
			return true
		case p == "context" && fn.Name() == "Cause":
			return true
		case p == "errors" && (fn.Name() == "New" || fn.Name() == "Join"), p == "fmt" && fn.Name() == "Errorf":
			return true
		}
	}
	t := c.info.TypeOf(e)
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil && !types.IsInterface(n) && c.inIngest(n.Obj().Pkg().Path()) {
		return types.Implements(c.info.TypeOf(e), errorType)
	}
	return false
}

// fixedText reports calls that return one of a fixed set of strings: http.StatusText
// maps a status code to the standard reason phrase.
func (c *checker) fixedText(e ast.Expr) bool {
	call, ok := unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	fn := c.callee(call.Fun)
	return fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "net/http" && fn.Name() == "StatusText"
}

// sentinel reports a package-level variable of type error.
func (c *checker) sentinel(o types.Object) bool {
	v, ok := o.(*types.Var)
	if !ok || v.Pkg() == nil || v.Parent() != v.Pkg().Scope() {
		return false
	}
	return types.Identical(v.Type(), types.Universe.Lookup("error").Type())
}

func numeric(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&(types.IsNumeric|types.IsBoolean) != 0
}

func isBytes(t types.Type) bool {
	s, ok := t.Underlying().(*types.Slice)
	if !ok {
		return false
	}
	b, ok := s.Elem().Underlying().(*types.Basic)
	return ok && (b.Kind() == types.Byte || b.Kind() == types.Rune)
}

// urlish reports the net/url and net/http types that print a URL, a query or headers.
func urlish(t types.Type) bool {
	return namedIs(t, "net/url", "URL") || namedIs(t, "net/url", "Values") || namedIs(t, "net/url", "Userinfo") || namedIs(t, "net/http", "Header")
}

// requestFields and requestMethods of net/http.Request hold or return what the client
// put in the URL, the headers or the form. Request.Pattern (the matched route) and
// Method are not here: they come from the server's own route table. The body-only
// accessors (PostForm, MultipartForm, PostFormValue) are PHI008's, wherever they appear.
var requestFields = map[string]bool{"URL": true, "Header": true, "Form": true, "RequestURI": true, "Trailer": true}
var requestMethods = map[string]bool{"FormValue": true, "PathValue": true, "Referer": true, "Cookie": true, "Cookies": true, "CookiesNamed": true}

// requestArg reports PHI010 for an output argument outside ingestion packages that is a
// URL or is built from request input.
func (c *checker) requestArg(e ast.Expr, verb rune, o output) {
	t := c.info.TypeOf(e)
	if t == nil || numeric(t) || c.containsPHI(t) || verb == 'T' {
		return
	}
	if isBytes(t) && verb != 'x' && verb != 'X' {
		// Raw bytes in a message are almost always a body: an upstream response echoed
		// into an error (io.ReadAll(res.Body)). %x of a digest is allowed.
		c.report(e, "PHI010", "%s passed to %s: raw bytes, such as an upstream response body, can carry PHI. Report the status code or a constant instead", c.ts(t), o.name)
		return
	}
	if call, ok := unparen(e).(*ast.CallExpr); ok {
		if _, ok := c.outputOf(call); ok {
			return // checked as a call of its own (slog.String inside slog.Info)
		}
	}
	if urlish(t) {
		c.report(e, "PHI010", "%s passed to %s: a URL's path and query, or a request's headers, can carry patient identifiers. Log the route (r.Pattern) or a constant instead", c.ts(t), o.name)
		return
	}
	var found string
	ast.Inspect(e, func(n ast.Node) bool {
		if found != "" {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			if _, ok := c.outputOf(n); ok {
				return false // reported at that call (slog.String inside slog.Info)
			}
		case *ast.SelectorExpr:
			s := c.info.Selections[n]
			if s == nil || !namedIs(receiverType(s), "net/http", "Request") {
				return true
			}
			if s.Kind() == types.FieldVal && requestFields[n.Sel.Name] || s.Kind() == types.MethodVal && requestMethods[n.Sel.Name] {
				found = "http.Request." + n.Sel.Name
			}
		}
		return true
	})
	if found != "" {
		c.report(e, "PHI010", "%s reaches %s: the request's URL, query, headers, form and path values can carry patient identifiers. Log the route (r.Pattern) or a constant instead", found, o.name)
	}
}
