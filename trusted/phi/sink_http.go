package phi

// SinkAPIResponse is an HTTP response body sent to a caller of the service
// (JSON or HTML). It is a separate sink from SinkClinicianUI on purpose: a
// field a clinician may see on screen is not thereby fit for every API client.
const SinkAPIResponse Sink = "api-response"
