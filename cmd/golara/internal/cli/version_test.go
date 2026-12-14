package cli

import (
	"bytes"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

// setBuild overrides the ldflags variables and the build info for one test.
func setBuild(t *testing.T, v, c, d string, bi *debug.BuildInfo) {
	t.Helper()
	oldV, oldC, oldD, oldBI := version, commit, date, buildInfo
	version, commit, date = v, c, d
	buildInfo = func() (*debug.BuildInfo, bool) { return bi, bi != nil }
	t.Cleanup(func() { version, commit, date, buildInfo = oldV, oldC, oldD, oldBI })
}

func run(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	root := NewRootCmd(&out)
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		t.Fatalf("golara %v: %v", args, err)
	}
	return strings.TrimSpace(out.String())
}

func TestVersion(t *testing.T) {
	platform := runtime.GOOS + "/" + runtime.GOARCH
	tests := []struct {
		name       string
		v, c, d    string
		bi         *debug.BuildInfo
		args       []string
		want       string
		wantPrefix bool
	}{
		{
			name: "ldflags win over build info",
			v:    "v0.0.1", c: "0123456789abcdef", d: "2026-12-09T00:00:00Z",
			bi:   &debug.BuildInfo{Main: debug.Module{Version: "v9.9.9"}},
			args: []string{"version"},
			want: "golara v0.0.1 (commit 0123456789ab, built 2026-12-09T00:00:00Z, " + platform + ", " + runtime.Version() + ")",
		},
		{
			name: "falls back to build info",
			bi: &debug.BuildInfo{
				Main: debug.Module{Version: "v1.2.3"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "feedface"},
					{Key: "vcs.time", Value: "2026-01-02T03:04:05Z"},
				},
			},
			args: []string{"version"},
			want: "golara v1.2.3 (commit feedface, built 2026-01-02T03:04:05Z, " + platform + ", " + runtime.Version() + ")",
		},
		{
			name: "no metadata at all",
			args: []string{"version"},
			want: "golara (devel) (" + platform + ", " + runtime.Version() + ")",
		},
		{
			name: "go install at a version: no VCS data",
			bi:   &debug.BuildInfo{Main: debug.Module{Version: "v1.3.0"}},
			args: []string{"version"},
			want: "golara v1.3.0 (" + platform + ", " + runtime.Version() + ")",
		},
		{
			name: "a commit without a time",
			bi: &debug.BuildInfo{
				Main:     debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "feedface"}},
			},
			args: []string{"version"},
			want: "golara (devel) (commit feedface, " + platform + ", " + runtime.Version() + ")",
		},
		{
			name: "short flag",
			v:    "v0.0.1",
			args: []string{"version", "--short"},
			want: "v0.0.1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setBuild(t, tt.v, tt.c, tt.d, tt.bi)
			if got := run(t, tt.args...); got != tt.want {
				t.Errorf("output mismatch\n got: %s\nwant: %s", got, tt.want)
			}
		})
	}
}

func TestVersionRejectsArgs(t *testing.T) {
	var out bytes.Buffer
	root := NewRootCmd(&out)
	root.SetArgs([]string{"version", "extra"})
	if err := root.Execute(); err == nil {
		t.Fatal("expected an error for unexpected arguments")
	}
}
