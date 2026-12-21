package dock

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// FrameworkModule is the module path of the framework.
const FrameworkModule = "github.com/samehelhawary/golara-framework"

// Files Install writes, relative to the application.
const (
	ComposeFile    = "compose.yaml"
	DockerfileFile = "docker/dev/Dockerfile"
)

// Options configure Install.
type Options struct {
	// Dir is the application: the directory holding go.mod.
	Dir string
	// Services are the services to install, by name.
	Services []string
	// Force overwrites an existing compose.yaml and Dockerfile.
	Force bool
}

// Result is what Install or Add did.
type Result struct {
	Files      []string  // files written, relative to Dir
	Services   []Service // services added
	Env        []string  // .env keys changed
	EnvExample []string  // .env.example keys changed
	Warnings   []string
}

// Install writes compose.yaml and docker/dev/Dockerfile into the
// application and points its .env, and .env.example if it has one, at
// the services.
func Install(o Options) (Result, error) {
	var r Result
	services, err := resolve(o.Services)
	if err != nil {
		return r, err
	}
	dir, err := filepath.Abs(o.Dir)
	if err != nil {
		return r, err
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return r, fmt.Errorf("dock: %s is not a Go module (no go.mod); run dock:install in the application", dir)
	}
	if !o.Force {
		for _, f := range []string{ComposeFile, DockerfileFile} {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
				return r, fmt.Errorf("dock: %s exists; use --force to overwrite it, or dock:add to add services", f)
			}
		}
	}
	version, warn := frameworkVersion(dir)
	if warn != "" {
		r.Warnings = append(r.Warnings, warn)
	}
	text, err := compose(filepath.Base(dir), version, services)
	if err != nil {
		return r, err
	}
	dockerfile, err := templates.ReadFile("templates/Dockerfile")
	if err != nil {
		return r, err
	}
	if err := write(dir, ComposeFile, []byte(text)); err != nil {
		return r, err
	}
	if err := write(dir, DockerfileFile, dockerfile); err != nil {
		return r, err
	}
	r.Files = []string{ComposeFile, DockerfileFile}
	r.Services = services
	err = r.setEnv(dir, services)
	return r, err
}

// Add adds services to the compose.yaml Install wrote and points .env, and
// .env.example if there is one, at them. Services already in the file are skipped.
func Add(dir string, names []string) (Result, error) {
	var r Result
	asked, err := resolve(names)
	if err != nil {
		return r, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return r, err
	}
	path := filepath.Join(dir, ComposeFile)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return r, fmt.Errorf("dock: no %s; run dock:install first", ComposeFile)
	}
	if err != nil {
		return r, err
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	have := present(text)
	var add []Service
	for _, s := range asked {
		if hasService(text, s.Name) {
			r.Warnings = append(r.Warnings, s.Name+" is already in "+ComposeFile)
			continue
		}
		add = append(add, s)
	}
	if dbs := databases(append(have, add...)); len(dbs) > 1 {
		return r, fmt.Errorf("dock: choose one database, not %s", strings.Join(dbs, " and "))
	}
	if len(add) == 0 {
		return r, nil
	}
	for _, s := range add {
		if text, err = addService(text, s); err != nil {
			return r, err
		}
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil { //nolint:gosec // a project file
		return r, err
	}
	r.Files = []string{ComposeFile}
	r.Services = add
	err = r.setEnv(dir, add)
	return r, err
}

// setEnv points the application at the services. A clone of its
// repository has no .env and starts from .env.example, so that gets the
// same values: they are the development defaults, not secrets.
func (r *Result) setEnv(dir string, services []Service) error {
	db := databaseName(filepath.Base(dir))
	var values [][2]string
	for _, s := range services {
		values = append(values, s.Env(db)...)
	}
	if len(values) == 0 {
		return nil
	}
	var err error
	if r.Env, err = SetEnv(filepath.Join(dir, ".env"), values); err != nil {
		return err
	}
	example := filepath.Join(dir, ".env.example")
	if _, err := os.Stat(example); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	r.EnvExample, err = SetEnv(example, values)
	return err
}

func write(dir, name string, b []byte) error {
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644) //nolint:gosec // project files are meant to be readable
}

// databaseName makes a database name from the application's directory:
// lower case letters, digits and underscores, not starting with a digit.
func databaseName(base string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(base) {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	name := strings.TrimSuffix(b.String(), "_")
	if name == "" {
		return "golara"
	}
	if name[0] >= '0' && name[0] <= '9' {
		name = "app_" + name
	}
	return name
}

var (
	requireRe = regexp.MustCompile(`(?m)^\s*(?:require\s+)?` + regexp.QuoteMeta(FrameworkModule) + `\s+(v\S+)`)
	replaceRe = regexp.MustCompile(`(?m)^\s*(?:replace\s+)?` + regexp.QuoteMeta(FrameworkModule) + `(?:\s+v\S+)?\s+=>`)
)

// FrameworkVersion returns the framework version the go.mod in dir
// requires, or "latest" when it names none (or replaces the framework).
func FrameworkVersion(dir string) string {
	v, _ := frameworkVersion(dir)
	return v
}

// frameworkVersion returns the framework version the application's
// go.mod requires, for the golara tool in the image, and a warning when
// it cannot be used.
func frameworkVersion(dir string) (version, warning string) {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "latest", ""
	}
	if replaceRe.Match(b) {
		return "latest", "go.mod replaces the framework with a local directory, which the container cannot see: " +
			"the image installs the latest golara tool, and builds in the container fail until the replace is removed"
	}
	m := requireRe.FindSubmatch(b)
	if m == nil || string(m[1]) == "v0.0.0" {
		return "latest", ""
	}
	return string(m[1]), ""
}
