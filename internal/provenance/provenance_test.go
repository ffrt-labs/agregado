package provenance

import (
	"strings"
	"testing"
)

func TestOnlyAFullCommitCounts(t *testing.T) {
	defer func(c string) { commit = c }(commit)
	full := strings.Repeat("0a", 20)
	for given, want := range map[string]string{
		full: full, "": "", "v1.2.3": "", full[:12]: "", strings.ToUpper(full): "", full + "\n": "", full + "-dirty": "",
	} {
		commit = given
		if got := Commit(); got != want {
			t.Errorf("built with %q: Commit() = %q, want %q", given, got, want)
		}
	}
}

func TestAMalformedInstallIDIsReportedAndCountsAsUnset(t *testing.T) {
	defer SetInstallID("")
	good := strings.Repeat("0a", 16)
	for _, c := range []struct {
		given, want string
		ok          bool
	}{
		{good, good, true},
		{"", "", true},
		{"home-server", "", false},
		{"0a0a0a0a-0a0a-0a0a-0a0a-0a0a0a0a0a0a", "", false}, // uuidgen's form
		{strings.ToUpper(good), "", false},
	} {
		if ok := SetInstallID(c.given); ok != c.ok || InstallID() != c.want {
			t.Errorf("SetInstallID(%q) = %v, InstallID() = %q; want %v, %q", c.given, ok, InstallID(), c.ok, c.want)
		}
	}
}
