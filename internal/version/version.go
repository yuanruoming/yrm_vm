// Package version describes the running build. Values are set at build time with
// -ldflags "-X yrm_vm/internal/version.Version=… -X …Commit=…".
package version

var (
	Version = "dev" // latest release tag, e.g. v1.0.0
	Commit  = ""    // short git commit
)

// Short is what people see: the release, or the commit while there is none.
func Short() string {
	if Version == "dev" && Commit != "" {
		return "dev " + Commit
	}
	return Version
}

// Build tells two builds apart, so that an open page notices an update.
func Build() string { return Version + "+" + Commit }
