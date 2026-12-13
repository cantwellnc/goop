package sub006

func Run(names map[string]int) []string {
	var out []string
	for k := range names { // random order: replay would diverge from history
		out = append(out, k)
	}
	for k, v := range names {
		_, _ = k, v
	}
	return out
}
