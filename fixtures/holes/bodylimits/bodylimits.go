// Package bodylimits is what PHI008 does not report (exit 0). Each function reads
// request data that may be PHI. TestHoles asserts the silence so that the limit is a
// tested fact in docs/14-closing-holes.md, not a hope.
package bodylimits

import (
	"io"
	"net"
	"net/http"
	"os"
)

// FormValue and ParseForm read the body for POST, but also the URL query, so naming them
// would reject query-only handlers. They are not matched.
func Form(r *http.Request) string {
	_ = r.ParseForm()
	return r.FormValue("name") + r.Form.Get("x")
}

// The query string and path are not the body.
func Query(r *http.Request) string { return r.URL.Query().Get("name") + r.URL.RawQuery }

// Any other input: sockets, files, stdin.
func Conn(c net.Conn) ([]byte, error) { return io.ReadAll(c) }

func Stdin() ([]byte, error) { return io.ReadAll(os.Stdin) }
