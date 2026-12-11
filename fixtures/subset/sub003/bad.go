// Fixture: SUB003 (panic, unchecked assertion, raw division and modulo).
package sub003

func Run(x any, a, b int) int {
	if a < 0 {
		panic("negative")
	}
	n := x.(int)
	return n + a/b + a%b
}

func Fine(x any, a int) int { // not flagged
	if n, ok := x.(int); ok {
		return n / 2
	}
	switch v := x.(type) {
	case string:
		return len(v) % 3
	}
	return a
}
