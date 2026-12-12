package scaffold

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/samehelhawary/golara-framework/database/migrate"
)

// Stubs returns the built-in stubs stub:publish copies, by file name: the
// generators' stubs and the migration stubs.
func Stubs() map[string][]byte {
	out := map[string][]byte{}
	entries, _ := stubFS.ReadDir("stubs")
	for _, e := range entries {
		b, err := stubFS.ReadFile("stubs/" + e.Name())
		if err == nil {
			out[e.Name()] = b
		}
	}
	_ = fs.WalkDir(migrate.StubFS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(migrate.StubFS(), p)
		if err == nil {
			out[p] = b
		}
		return nil
	})
	return out
}

func stubPublishCommand(b base) *gen {
	return &gen{
		base: b,
		signature: `stub:publish
			{--existing : Publish and overwrite only the files that have already been published}
			{--force : Overwrite any existing files}`,
		description: "Publish all stubs that are available for customization",
		typ:         "Stubs",
		handle:      publishStubs,
	}
}

// publishStubs copies the built-in stubs to the application's stubs
// directory, where the generators read them first. Existing files are kept
// unless --force; --existing refreshes only the files already there.
func publishStubs(r *run) error {
	dir := r.t.Path("stubs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	stubs := Stubs()
	names := make([]string, 0, len(stubs))
	for n := range stubs {
		names = append(names, n)
	}
	slices.Sort(names)
	existing, force := r.io.OptionBool("existing"), r.io.OptionBool("force")
	for _, n := range names {
		to := filepath.Join(dir, n)
		there := exists(to)
		if (!existing && (!there || force)) || (existing && there) {
			if err := os.WriteFile(to, stubs[n], 0o644); err != nil { //nolint:gosec // stubs are meant to be readable
				return err
			}
		}
	}
	r.io.Components().Info("Stubs published successfully.")
	return nil
}
