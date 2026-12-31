// Package bad is an ingestion adapter (TestIngestOutput checks it with -ingest naming
// fixtures/ingestout) that leaks raw input through its errors, logs and prints. Each
// case is one the phi-journey trial missed (docs/15-phi-journey-trial.md, mutants
// 15-18) or a close variant. Every line marked `want PHI009` must be reported.
package bad

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"
)

type wire struct {
	Reference string
	Start     time.Time
}

// Mutant 15: the next-page URL goes into an error.
func nextPage(next string, u *url.URL, err error) error {
	if next == "" {
		return fmt.Errorf("search %s: failed", next) // want PHI009
	}
	if u.Path == "" {
		return fmt.Errorf("search %v", u) // want PHI009
	}
	return fmt.Errorf("search %s: %w", u.String(), err) // want PHI009 PHI009
}

// Mutant 16 and seed/main.go: an upstream response body echoed into an error.
func status(res *http.Response) error {
	msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	if res.StatusCode == http.StatusBadGateway {
		return errors.New(string(msg)) // want PHI009
	}
	return fmt.Errorf("unexpected status %d: %s", res.StatusCode, msg) // want PHI009
}

// Mutant 17: the raw reference logged while parsing.
func parse(raw string, logger *slog.Logger) {
	slog.Debug("parsing reference", "raw", raw)                // want PHI009
	logger.Info("parsing", slog.String("raw", raw))            // want PHI009
	slog.DebugContext(context.Background(), "parsing "+raw)    // want PHI009
	log.Printf("reference %q", raw)                            // want PHI009
	fmt.Fprintln(os.Stderr, "reference", raw)                  // want PHI009
	fmt.Println(raw)                                           // want PHI009
	log.New(os.Stderr, "", 0).Print("reference ", []byte(raw)) // want PHI009
}

// Mutant 18: a decode error quoting the reference, and %v of string and struct fields.
func decode(w wire) error {
	if w.Reference == "" {
		return fmt.Errorf("bad actor %q", w.Reference) // want PHI009
	}
	if w.Start.IsZero() {
		return fmt.Errorf("bad appointment %v", w) // want PHI009
	}
	if _, err := strconv.Atoi(w.Reference); err != nil {
		return fmt.Errorf("decode: %w", err) // want PHI009
	}
	return errors.New("unsupported reference " + w.Reference) // want PHI009
}

// A *url.Error's own text includes the request URL; only its Err field is allowed.
func get(c *http.Client, target string) error {
	_, err := c.Get(target)
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("request failed: %w", ue) // want PHI009
	}
	return errors.Join(errors.New("request failed"), err) // want PHI009
}

// A message built elsewhere is still non-constant here.
func built(id string, w http.ResponseWriter) {
	msg := fmt.Sprintf("patient %s", id)
	http.Error(w, msg, http.StatusBadRequest) // want PHI009
	panic(msg)                                // want PHI009
}

// Arguments spread from a slice cannot be judged one by one.
func spread(args []any) error { return fmt.Errorf("x %v %v", args...) } // want PHI009
