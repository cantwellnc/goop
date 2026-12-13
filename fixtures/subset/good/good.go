// Fixture: passes every subset rule.
package good

import (
	"strconv"
	"strings"
	"time"

	"goop/trusted/comb"
	"goop/trusted/phi"
)

const limit = 10

type State struct {
	Name  phi.Sensitive[string]
	Wait  time.Duration
	Count int
}

func Run(s State, m map[string]int) (State, string) {
	total := 0
	for _, r := range "abc" {
		total += int(r) % 7
	}
	for _, e := range comb.Entries(m) {
		total += e.Value / 2
	}
	var x any = total
	if n, ok := x.(int); ok {
		total = n % limit
	}
	s.Count++
	return s, strings.ToUpper("n=" + strconv.Itoa(total))
}
