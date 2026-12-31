// W2/W3 (fixed). QueryRows used to hand back *sql.Rows, and phicheck accepted a PHI
// column scanned into a plain string and printed. QueryRows now returns *sinklib.Rows,
// whose errors are sanitised, and phicheck reports QueryRows and Rows.Scan outside
// ingest and trusted packages (PHI007).
package queryrows

import (
	"context"
	"fmt"

	"github.com/cantwellnc/goop/trusted/sinklib"
)

func Leak(ctx context.Context, db sinklib.DB) error {
	rows, err := db.QueryRows(ctx, "SELECT name FROM patients") // want PHI007
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil { // want PHI007
			return err
		}
		fmt.Println(name)
	}
	return rows.Err()
}
