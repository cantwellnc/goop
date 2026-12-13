package testfile

import "fmt"

// Never run (no Test funcs) but a real test file would run in CI.
// phicheck checks _test.go files too, since CI runs them.
func helper(p P) { fmt.Println(p) } // want PHI001
