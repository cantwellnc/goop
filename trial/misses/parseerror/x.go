// The adapter wraps a parse error, and time.ParseError quotes its input.
package parseerror

import (
	"io"
	"log/slog"

	trialingest "github.com/cantwellnc/goop/trial/ingest/trial"
)

func Leak(body io.Reader) {
	if _, err := trialingest.Decode(body); err != nil {
		slog.Warn("rejected patient resource", "err", err)
	}
}
