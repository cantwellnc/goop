package phi

// SinkDatabase is the sink for writing a value to a SQL database through
// sinklib's database sink. A policy must name it explicitly (AllowOnly(SinkDatabase));
// a policy that admits only the log or the clinician UI does not admit the database.
const SinkDatabase Sink = "database"

// Admits reports whether the value's policy admits sink to. It answers one bit and
// never the value. A zero Sensitive (nil policy) admits nothing.
//
// Concretize cannot answer this: it returns the default when the policy denies, and
// a default can be a legitimate value. A database must not store the default in place
// of the data, so the database sink asks first and refuses.
func Admits[T any](s Sensitive[T], to Sink) bool {
	o := s.open()
	return o.allow != nil && o.allow(to)
}
