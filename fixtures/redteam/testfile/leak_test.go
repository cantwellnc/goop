package testfile

import "fmt"

// Never run (no Test funcs) but a real test file would run in CI.
// phicheck skips _test.go files, so this is not flagged. // MISSED
func helper(p P) { fmt.Println(p) } // MISSED
