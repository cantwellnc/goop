package phi

// SinkAPIResponse is an HTTP response body sent to a caller of the service
// (JSON or HTML). It is a separate sink from SinkClinicianUI on purpose: a
// field a clinician may see on screen is not thereby fit for every API client.
const SinkAPIResponse Sink = "api-response"

// Admitted reports whether the policy admits sink to. It exists so a response
// sink can tell the developer which fields were withheld (Jeeves' default
// fallback is otherwise silent).
//
// It reveals one bit about the policy, never the value. RESTRICTED: it must
// be added to phicheck's restricted table next to Reveal and Concretize
// (see docs/11-http-sinks.md), so that only trusted packages call it.
func Admitted[T any](s Sensitive[T], to Sink) bool { return s.allow != nil && s.allow(to) }
