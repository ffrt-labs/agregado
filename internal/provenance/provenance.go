// Package provenance says where this process comes from: the commit it was
// built from and the install it runs as. It imports nothing of the apps', so
// logging can use it without either app's config. Both values are "" when
// unset, never guessed.
package provenance

// commit is set at link time by the Dockerfile's -ldflags "-X".
var commit string

// installID is set once by main, before anything else reads it.
var installID string

// Commit is the full SHA this binary was built from, or "" for a build that
// was not given one (go run, go test, make build).
func Commit() string { return commit }

// SetInstallID records the configured install ID. main calls it right after
// loading its config, before starting any goroutine.
func SetInstallID(id string) { installID = id }

// InstallID is the configured install ID, or "" when none is set or the
// config failed to load.
func InstallID() string { return installID }
