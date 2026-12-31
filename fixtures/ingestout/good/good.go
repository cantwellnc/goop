// Package good is an ingestion adapter whose errors, logs and prints carry only what
// PHI009 allows (TestIngestOutput checks it with -ingest naming fixtures/ingestout):
// it reports nothing. Each allowance is justified in checker/output.go.
package good

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// ErrDecode is a sentinel: its text is fixed when the program starts.
var ErrDecode = errors.New("decode failed")

// Error is this adapter's own error type. Its Error method is ingestion code that
// people review, so values of it may be wrapped and logged.
type Error struct{ Field string }

func (e *Error) Error() string { return "invalid " + e.Field }

const resourceType = "Appointment"

func get(ctx context.Context, c *http.Client, target string, page int) error {
	res, err := c.Get(target)
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("request failed: %w", ue.Err) // the transport error, without the URL
	}
	if err != nil {
		return errors.New("request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s search page %d: unexpected status %d (%s)", resourceType, page, res.StatusCode, http.StatusText(res.StatusCode))
	}
	if ctx.Err() != nil {
		return fmt.Errorf("%s search: %w", resourceType, ctx.Err())
	}
	if _, err := io.Copy(io.Discard, res.Body); err != nil {
		return fmt.Errorf("read: %T: %w", err, ErrDecode) // %T names the type only
	}
	return nil
}

func decode(raw string, logger *slog.Logger, took time.Duration) error {
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fmt.Errorf("%w: reference is not a number", ErrDecode)
	}
	if n < 0 {
		return &Error{Field: "reference"}
	}
	logger.Info("decoded", slog.Int("length", len(raw)), "took", took, slog.Bool("negative", n < 0))
	slog.DebugContext(context.Background(), "decoded", "ok", true)
	if n == 0 {
		return fmt.Errorf("decode: %w", &Error{Field: "reference"})
	}
	return fmt.Errorf("decode: %w", errors.Join(ErrDecode, context.Canceled))
}

// Sprintf for anything other than output is not this rule's business.
func query(base, id string) string { return fmt.Sprintf("%s/Patient?identifier=%s", base, id) }
