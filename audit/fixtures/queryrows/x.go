// W2/W3: accepted by phicheck (exit 0). QueryRows hands back *sql.Rows; a PHI column is
// scanned into a plain string and printed.
package queryrows

import (
	"context"
	"fmt"

	"goop/trusted/sinklib"
)

func Leak(ctx context.Context, db sinklib.DB) error {
	rows, err := db.QueryRows(ctx, "SELECT name FROM patients")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		fmt.Println(name)
	}
	return rows.Err()
}
