// Package provenance says where this process comes from: the commit it was
// built from and the install it runs as. It imports nothing of the apps', so
// logging can use it without either app's config. Both values are "" when
// unset or malformed, never guessed; an Evidence record then says "unset"
// (evidence/v1/README.md).
package provenance

import "regexp"

var (
	commitPattern  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	installPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// commit is set at link time by the Dockerfile's -ldflags "-X".
var commit string

// installID is set once by main, before anything else reads it.
var installID string

// Commit is the full SHA this binary was built from, or "" for a build that
// was not given one (go run, go test, make build).
func Commit() string {
	if !commitPattern.MatchString(commit) {
		return ""
	}
	return commit
}

// SetInstallID records the configured install ID, 32 lower-case hex digits,
// and reports whether it is usable: a blank one is, a malformed one is not
// and counts as unset. main calls it right after loading its config, before
// starting any goroutine.
func SetInstallID(id string) bool {
	if !installPattern.MatchString(id) {
		installID = ""
		return id == ""
	}
	installID = id
	return true
}

// InstallID is the configured install ID, or "" when there is no usable one
// or the config failed to load.
func InstallID() string { return installID }
