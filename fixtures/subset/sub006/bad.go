package sub006

import "goop/trusted/wf"

type State struct{ Names map[string]int }

func Step(s State, ev wf.Event) (State, []wf.Effect) {
	var out []wf.Effect
	for k := range s.Names { // random order: replay would key effects differently
		out = append(out, wf.Log{Msg: k})
	}
	for k, v := range s.Names {
		_, _ = k, v
	}
	return s, out
}
