// Fixture: SUB004 (imports off the allowlist; non-type use of time).
package sub004

import (
	"os"
	"time"
)

func Run() (int, time.Time) {
	return os.Getpid(), time.Now()
}
