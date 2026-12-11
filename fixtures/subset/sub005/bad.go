// Fixture: SUB005 (recursion, general for loops, range over int).
package sub005

func Fact(n int) int {
	if n <= 1 {
		return 1
	}
	return n * Fact(n-1)
}

func Sum(xs []int) int {
	t := 0
	for i := 0; i < len(xs); i++ {
		t += xs[i]
	}
	for {
		break
	}
	for range 3 {
		t++
	}
	return t
}
