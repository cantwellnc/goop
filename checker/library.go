package checker

// Entries for the library API of docs/16-library-api.md. They extend the tables in
// checker.go from init(), so this file is the whole checker change.
func init() {
	// DecodeJSON gives each decoded Sensitive the policy its struct tag names: it
	// mints PHI like New, so only ingest and trusted packages may call it (PHI005).
	ingestOnly["DecodeJSON"] = true
	// Whoever sets the key can link or forge pseudonyms; the first call wins.
	startupOnly["trusted/phi.SetPseudonymKey"] = "it chooses the key behind every pseudonym, and its holder can link or forge them"
}
