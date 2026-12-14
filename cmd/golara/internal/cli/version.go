package cli

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
)

// Build metadata. Release builds set these with:
//
//	-ldflags "-X github.com/samehelhawary/golara-framework/cmd/golara/internal/cli.version=v1.2.3
//	          -X github.com/samehelhawary/golara-framework/cmd/golara/internal/cli.commit=abc123
//	          -X github.com/samehelhawary/golara-framework/cmd/golara/internal/cli.date=2026-12-09T00:00:00Z"
//
// When they are empty, the values come from the Go build info instead. A
// build made in a VCS checkout has all three there; `go install ...@version`
// builds from the module zip, which has no VCS data, so only the version is
// known and the commit and date are left out of the output.
var (
	version string
	commit  string
	date    string
)

// buildInfo is replaceable in tests.
var buildInfo = debug.ReadBuildInfo

// Info describes the running golara binary. Commit and Date are empty when
// the build does not record them.
type Info struct {
	Version   string
	Commit    string
	Date      string
	GoVersion string
	Platform  string
}

func currentInfo() Info {
	info := Info{
		Version:   version,
		Commit:    commit,
		Date:      date,
		GoVersion: runtime.Version(),
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
	}
	if bi, ok := buildInfo(); ok {
		if info.Version == "" && bi.Main.Version != "" {
			info.Version = bi.Main.Version
		}
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if info.Commit == "" {
					info.Commit = s.Value
				}
			case "vcs.time":
				if info.Date == "" {
					info.Date = s.Value
				}
			}
		}
	}
	if info.Version == "" {
		info.Version = "(devel)"
	}
	if len(info.Commit) > 12 {
		info.Commit = info.Commit[:12]
	}
	return info
}

func (i Info) String() string {
	var parts []string
	if i.Commit != "" {
		parts = append(parts, "commit "+i.Commit)
	}
	if i.Date != "" {
		parts = append(parts, "built "+i.Date)
	}
	parts = append(parts, i.Platform, i.GoVersion)
	return fmt.Sprintf("golara %s (%s)", i.Version, strings.Join(parts, ", "))
}

func newVersionCmd() *cobra.Command {
	var short bool
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print the golara version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			info := currentInfo()
			if short {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), info.Version)
				return err
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), info.String())
			return err
		},
	}
	cmd.Flags().BoolVar(&short, "short", false, "print only the version number")
	return cmd
}
