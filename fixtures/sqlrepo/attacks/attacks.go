// Things a caller might try with the database sink's types. Each line marked
// `want` must be reported by phicheck; the unmarked ones are accepted because they
// cannot expose a value (see docs/10-database-sink.md for what is accepted but
// still a limit).
package attacks

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

func attempts(ctx context.Context, db sinklib.DB, v phi.Sensitive[string]) {
	a := sinklib.ArgPHI(v)

	fmt.Println(a)                 // want PHI001
	slog.Info("binding", "arg", a) // want PHI001
	var hidden any = a             // want PHI002
	_ = hidden
	args := []sinklib.Arg{a}
	_ = fmt.Sprintf("%v", args)                      // want PHI001
	fmt.Println(phi.Concretize(v, phi.SinkDatabase)) // want PHI003

	_, _ = db.Exec(ctx, "INSERT INTO t (c) VALUES (?)", a) // fine: the intended use
	_, _ = db.Exec(ctx, "INSERT INTO t (c) VALUES (?)", args...)
}
