module github.com/cantwellnc/goop/examples/phi-journey

go 1.25

require github.com/cantwellnc/goop v0.0.0

require (
	golang.org/x/mod v0.33.0 // indirect
	golang.org/x/sync v0.19.0 // indirect
	golang.org/x/tools v0.42.0 // indirect
)

// Local development inside the goop repository. A service in its own repository
// points this at a goop checkout outside it (ci/phi-gate.sh refuses an in-repository
// replace); see docs/18-adoption.md and TRIAL.md.
replace github.com/cantwellnc/goop => ../..

// The checker runs at the version of the library the service uses.
tool github.com/cantwellnc/goop/cmd/phicheck
