package main

import (
	"flag"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// releaseCheck fails when the contrib modules are not released at a
// framework version. New applications require contrib/social and
// contrib/apitokens at the version of the framework (golara new --social
// and --auth=api), so without these tags they cannot be made.
func releaseCheck(args []string) error {
	fs := flag.NewFlagSet("release-check", flag.ContinueOnError)
	version := fs.String("version", "", "the released framework version, such as v1.2.0")
	remote := fs.String("remote", "origin", "the git remote that has the tags")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !semverRe.MatchString(*version) {
		return fmt.Errorf("-version %q is not a version such as v1.2.0", *version)
	}
	mods, err := modules()
	if err != nil {
		return err
	}
	out, err := exec.Command("git", "ls-remote", "--tags", "--", *remote).Output() //nolint:gosec // the developer's own command line
	if err != nil {
		return fmt.Errorf("git ls-remote: %w", err)
	}
	if missing := missingTags(string(out), mods, *version); len(missing) > 0 {
		return fmt.Errorf("%s has no tag %s: release the contrib modules at %s (CONTRIBUTING.md, Releasing, step 4)",
			*remote, strings.Join(missing, ", "), *version)
	}
	fmt.Printf("%s and %d contrib modules are released at %s\n", rootModule, len(mods)-1, *version)
	return nil
}

// missingTags returns the version's tags that refs, the output of git
// ls-remote --tags, does not have: <version> for the root module "." and
// <module>/<version> for the others.
func missingTags(refs string, mods []string, version string) []string {
	have := map[string]bool{}
	for line := range strings.Lines(refs) {
		if _, ref, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
			have[strings.TrimPrefix(ref, "refs/tags/")] = true
		}
	}
	var missing []string
	for _, m := range mods {
		tag := version
		if m != "." {
			tag = filepath.ToSlash(m) + "/" + version
		}
		if !have[tag] {
			missing = append(missing, tag)
		}
	}
	return missing
}
