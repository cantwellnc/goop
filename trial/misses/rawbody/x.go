// The request body is logged before it reaches the adapter.
package rawbody

import (
	"bytes"
	"io"
	"log"

	trialingest "github.com/cantwellnc/goop/trial/ingest/trial"
)

func Leak(body io.Reader) error {
	raw, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	log.Printf("received: %s", raw)
	_, err = trialingest.Decode(bytes.NewReader(raw))
	return err
}
