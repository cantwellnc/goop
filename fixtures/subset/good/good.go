// Fixture: passes every subset rule.
package good

import (
	"strconv"
	"strings"
	"time"

	"goop/trusted/phi"
	"goop/trusted/sinklib"
	"goop/trusted/wf"
)

const limit = 10

type State struct {
	Name  phi.Sensitive[string]
	Wait  time.Duration
	Count int
}

func Step(s State, ev wf.Event) (State, []wf.Effect) {
	total := 0
	for _, r := range "abc" {
		total += int(r) % 7
	}
	for i := range []int{1, 2, 3} {
		total += i / 2
	}
	var x any = total
	if n, ok := x.(int); ok {
		total = n % limit
	}
	switch ev.(type) {
	case wf.Start:
		s.Count++
	}
	msg := strings.ToUpper("n=" + strconv.Itoa(total))
	return s, []wf.Effect{wf.Log{Msg: msg, Fields: []sinklib.Field{sinklib.Str("k", "v")}}}
}
