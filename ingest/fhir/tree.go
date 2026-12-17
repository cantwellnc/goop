package fhir

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

const (
	maxDepth = 12
	maxNodes = 4096
)

type nodeKind int

const (
	kString nodeKind = iota
	kObject
	kArray
	kOther // number, boolean or null
)

// node is a parsed JSON value held only inside this package, only while Read
// runs. It is never returned or stored.
type node struct {
	kind nodeKind
	str  string
	keys []string // object keys in input order
	obj  map[string]*node
	arr  []*node
	off  int64
}

type parser struct {
	dec   *json.Decoder
	src   *limitReader
	nodes int
}

// syntaxErr turns any decoder failure into a fixed error. The decoder's own
// text quotes the offending byte or the key, so it is never used.
func (p *parser) syntaxErr(err error) *Error {
	switch {
	case p.src.exceeded:
		return fail(ReasonTooLarge, "", int64(p.src.max))
	case p.src.rerr != nil:
		return fail(ReasonRead, "", -1)
	}
	return fail(ReasonSyntax, "", p.dec.InputOffset())
}

func (p *parser) value(depth int) (*node, *Error) {
	tok, err := p.dec.Token()
	if err != nil {
		return nil, p.syntaxErr(err)
	}
	p.nodes++
	if p.nodes > maxNodes {
		return nil, fail(ReasonComplex, "", p.dec.InputOffset())
	}
	n := &node{off: p.dec.InputOffset()}
	switch t := tok.(type) {
	case string:
		n.kind, n.str = kString, t
	case json.Delim:
		if depth >= maxDepth {
			return nil, fail(ReasonDepth, "", n.off)
		}
		if t == '{' {
			n.kind, n.obj = kObject, map[string]*node{}
			for p.dec.More() {
				kt, err := p.dec.Token()
				if err != nil {
					return nil, p.syntaxErr(err)
				}
				key, ok := kt.(string)
				if !ok {
					return nil, fail(ReasonSyntax, "", p.dec.InputOffset())
				}
				if _, dup := n.obj[key]; dup {
					return nil, fail(ReasonDuplicate, "", p.dec.InputOffset())
				}
				child, e := p.value(depth + 1)
				if e != nil {
					return nil, e
				}
				n.keys = append(n.keys, key)
				n.obj[key] = child
			}
		} else {
			n.kind = kArray
			for p.dec.More() {
				child, e := p.value(depth + 1)
				if e != nil {
					return nil, e
				}
				n.arr = append(n.arr, child)
			}
		}
		if _, err := p.dec.Token(); err != nil { // closing delimiter
			return nil, p.syntaxErr(err)
		}
	default:
		n.kind = kOther
	}
	return n, nil
}

// parse reads exactly one JSON value and nothing after it.
func parse(r io.Reader, max int) (*node, *Error) {
	src := &limitReader{r: r, max: max}
	p := &parser{dec: json.NewDecoder(src), src: src}
	root, e := p.value(0)
	if e != nil {
		return nil, e
	}
	if _, err := p.dec.Token(); !errors.Is(err, io.EOF) {
		if p.src.exceeded {
			return nil, fail(ReasonTooLarge, "", int64(max))
		}
		return nil, fail(ReasonTrailing, "", p.dec.InputOffset())
	}
	return root, nil
}

// limitReader fails once more than max bytes are read, so a handler needs no
// io.ReadAll of its own and a hostile body cannot grow memory without bound.
type limitReader struct {
	r        io.Reader
	max      int
	n        int
	exceeded bool
	rerr     error // non-EOF error from the underlying reader
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.exceeded {
		return 0, errTooLarge
	}
	if room := l.max - l.n + 1; len(p) > room {
		p = p[:room]
	}
	n, err := l.r.Read(p)
	l.n += n
	if l.n > l.max {
		l.exceeded = true
		return 0, errTooLarge
	}
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) { // http.MaxBytesReader tripped first: same condition
		l.exceeded = true
		return n, errTooLarge
	}
	if err != nil && err != io.EOF {
		l.rerr = err
		return n, errReadFailed
	}
	return n, err
}

var (
	errTooLarge   = errors.New("limit")
	errReadFailed = errors.New("read")
)
