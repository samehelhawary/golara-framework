package dock

import (
	"errors"
	"flag"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden compose files in testdata")

// app writes a minimal application into a new directory.
func app(t *testing.T, gomod, env string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "My Shop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if gomod == "" {
		gomod = "module shop\n\ngo 1.27\n\nrequire " + FrameworkModule + " v1.2.4\n"
	}
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", gomod)
	if env != "" {
		write(".env", env)
	}
	return dir
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var goldenCases = map[string][]string{
	"sqlite":       nil,
	"default":      DefaultServices,
	"mysql":        {"mysql"},
	"mariadb_rest": {"meilisearch", "s3", "mariadb", "redis", "mailpit"},
	"ssr":          {"pgsql", "ssr"},
	"websockets":   {"redis", "websockets"},
}

func TestInstallGolden(t *testing.T) {
	for name, services := range goldenCases {
		t.Run(name, func(t *testing.T) {
			dir := app(t, "", "")
			if _, err := Install(Options{Dir: dir, Services: services}); err != nil {
				t.Fatal(err)
			}
			got := read(t, dir, ComposeFile)
			golden := filepath.Join("testdata", name+".yaml")
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
				t.Errorf("compose.yaml differs from %s:\n%s", golden, got)
			}
			if df := read(t, dir, DockerfileFile); !strings.Contains(df, "cmd/golara@\"$GOLARA_VERSION\"") {
				t.Errorf("Dockerfile:\n%s", df)
			}
		})
	}
}

func TestEveryServiceHasATemplate(t *testing.T) {
	for _, s := range Services {
		b := block(s)
		if !strings.HasPrefix(b, "  "+s.Name+":\n") || !strings.Contains(b, "healthcheck:") {
			t.Errorf("%s: block must start with its name and have a health check:\n%s", s.Name, b)
		}
		if s.Volume != "" && !strings.Contains(b, "- "+s.Volume+":") {
			t.Errorf("%s: block does not mount %s", s.Name, s.Volume)
		}
	}
}

// A temporary URL is signed for the host of AWS_ENDPOINT, so it opens in
// a browser only when that name works inside Docker and on the host.
func TestS3EndpointWorksInTheBrowser(t *testing.T) {
	s := mustLookup(t, "s3")
	var endpoint string
	for _, kv := range s.Env("shop") {
		if kv[0] == "AWS_ENDPOINT" {
			endpoint = kv[1]
		}
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(u.Hostname(), ".localhost") {
		t.Errorf("AWS_ENDPOINT %q: a browser on the host cannot resolve %q", endpoint, u.Hostname())
	}
	b := block(s)
	if !strings.Contains(b, "        aliases:\n          - "+u.Hostname()+"\n") {
		t.Errorf("no container is called %q inside Docker:\n%s", u.Hostname(), b)
	}
	if !strings.Contains(b, "${FORWARD_S3_PORT:-"+u.Port()+"}:"+u.Port()+"\"") {
		t.Errorf("port %s differs between Docker and the host:\n%s", u.Port(), b)
	}
}

func TestOptionalServicesAreNotWaitedFor(t *testing.T) {
	text, err := compose("shop", "v1.5.0", []Service{mustLookup(t, "pgsql"), mustLookup(t, "bridge-ssr")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "      pgsql:\n        condition: service_healthy") || strings.Contains(text, "      ssr:\n") {
		t.Errorf("app must wait for pgsql only:\n%s", text)
	}
}

// The websockets service runs the application, so it is built as app is,
// also when the user changed how.
func TestWebsocketsBuildsAsApp(t *testing.T) {
	dir := app(t, "", "BROADCAST_CONNECTION=log\n")
	if _, err := Install(Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ComposeFile)
	edit := func(old, repl string) {
		t.Helper()
		s := read(t, dir, ComposeFile)
		if !strings.Contains(s, old) {
			t.Fatalf("no %q in:\n%s", old, s)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(s, old, repl, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	edit("        GOLARA_VERSION: v1.2.4\n", "        GOLARA_VERSION: v1.2.4\n        EXTRA: mine\n")
	if _, err := Add(dir, []string{"ws"}); err != nil {
		t.Fatal(err)
	}
	c := read(t, dir, ComposeFile)
	if strings.Count(c, "        EXTRA: mine\n") != 2 || strings.Contains(c, "[[") {
		t.Errorf("websockets is not built as app is:\n%s", c)
	}
	if strings.Contains(c, "depends_on:") {
		t.Errorf("app must not wait for websockets:\n%s", c)
	}
	if env := read(t, dir, ".env"); !strings.Contains(env, "BROADCAST_CONNECTION=pusher\n") || !strings.Contains(env, "PUSHER_HOST=websockets\n") {
		t.Errorf(".env:\n%s", env)
	}

	// Without a build section there is nothing to copy.
	dir = app(t, "", "")
	if _, err := Install(Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, ComposeFile)
	edit("    build:\n", "    image: mine\n    x-build:\n")
	if _, err := Add(dir, []string{"websockets"}); !errors.Is(err, ErrLayout) {
		t.Errorf("no build section: err = %v, want ErrLayout", err)
	}
}

func mustLookup(t *testing.T, name string) Service {
	t.Helper()
	s, ok := lookup(name)
	if !ok {
		t.Fatalf("no service %s", name)
	}
	return s
}

func TestInstallVersion(t *testing.T) {
	dir := app(t, "", "")
	if _, err := Install(Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if c := read(t, dir, ComposeFile); !strings.Contains(c, "GOLARA_VERSION: v1.2.4\n") || !strings.Contains(c, "# The Docker development environment of My Shop,") {
		t.Errorf("compose.yaml:\n%s", c)
	}

	dir = app(t, "module shop\n\nrequire (\n\t"+FrameworkModule+" v1.3.0\n)\n\nreplace "+FrameworkModule+" => ../fw\n", "")
	r, err := Install(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, dir, ComposeFile), "GOLARA_VERSION: latest\n") || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "replace") {
		t.Errorf("a replaced framework: warnings %q", r.Warnings)
	}
}

func TestInstallRefuses(t *testing.T) {
	dir := app(t, "", "")
	for _, tc := range []struct {
		services []string
		want     string
	}{
		{[]string{"oracle"}, `unknown service "oracle"`},
		{[]string{"pgsql", "mysql"}, "choose one database, not pgsql and mysql"},
	} {
		if _, err := Install(Options{Dir: dir, Services: tc.services}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: err = %v, want %q", tc.services, err, tc.want)
		}
	}
	if _, err := Install(Options{Dir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Errorf("no go.mod: err = %v", err)
	}
	if _, err := Install(Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("second install: err = %v, want a --force hint", err)
	}
	if _, err := Install(Options{Dir: dir, Services: []string{"postgres", "minio"}, Force: true}); err != nil {
		t.Errorf("aliases with --force: %v", err)
	}
	if c := read(t, dir, ComposeFile); !hasService(c, "pgsql") || !hasService(c, "s3") {
		t.Errorf("aliases did not resolve:\n%s", c)
	}
}

func TestInstallSetsEnv(t *testing.T) {
	env := "APP_NAME=shop\nDB_CONNECTION=sqlite\n# DB_HOST=127.0.0.1\n# DB_DATABASE=golara\nREDIS_HOST=127.0.0.1\nMAIL_MAILER=log\n"
	dir := app(t, "", env)
	r, err := Install(Options{Dir: dir, Services: DefaultServices})
	if err != nil {
		t.Fatal(err)
	}
	want := "APP_NAME=shop\nDB_CONNECTION=pgsql\nDB_HOST=pgsql\nDB_DATABASE=my_shop\nREDIS_HOST=redis\nMAIL_MAILER=smtp\n" +
		"DB_PORT=5432\nDB_USERNAME=golara\nDB_PASSWORD=password\nMAIL_HOST=mailpit\nMAIL_PORT=1025\n"
	if got := read(t, dir, ".env"); got != want {
		t.Errorf(".env:\n%s\nwant:\n%s", got, want)
	}
	if !slices.Contains(r.Env, "DB_HOST") || !slices.Contains(r.Env, "MAIL_PORT") {
		t.Errorf("changed keys = %v", r.Env)
	}
}

// A clone of the repository starts from .env.example, so it must name
// the services too, and nothing of the developer's own .env.
func TestInstallAndAddSetEnvExample(t *testing.T) {
	dir := app(t, "", "APP_KEY=secret\nDB_CONNECTION=sqlite\nDB_PASSWORD=mine\n")
	example := filepath.Join(dir, ".env.example")
	if err := os.WriteFile(example, []byte("APP_KEY=\nDB_CONNECTION=sqlite\n# DB_HOST=127.0.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Install(Options{Dir: dir, Services: []string{"pgsql"}})
	if err != nil {
		t.Fatal(err)
	}
	want := "APP_KEY=\nDB_CONNECTION=pgsql\nDB_HOST=pgsql\nDB_PORT=5432\nDB_DATABASE=my_shop\nDB_USERNAME=golara\nDB_PASSWORD=password\n"
	if got := read(t, dir, ".env.example"); got != want {
		t.Errorf(".env.example:\n%s\nwant:\n%s", got, want)
	}
	if !slices.Contains(r.EnvExample, "DB_HOST") {
		t.Errorf("EnvExample = %v", r.EnvExample)
	}
	if r, err = Add(dir, []string{"redis"}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir, ".env.example"); got != want+"REDIS_HOST=redis\n" || !slices.Equal(r.EnvExample, []string{"REDIS_HOST"}) {
		t.Errorf("after dock:add, EnvExample = %v, .env.example:\n%s", r.EnvExample, got)
	}
}

func TestInstallCreatesNoEnvExample(t *testing.T) {
	dir := app(t, "", "APP_NAME=shop\n")
	r, err := Install(Options{Dir: dir, Services: DefaultServices})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".env.example")); !os.IsNotExist(err) || r.EnvExample != nil {
		t.Errorf("stat .env.example: %v, EnvExample = %v", err, r.EnvExample)
	}
}

func TestSetEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	src := "A=1\r\n#B=2\r\n# B=3\r\nexport C=x\r\n\r\nD=\"keep me\"\r\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := SetEnv(path, [][2]string{{"A", "1"}, {"B", "two"}, {"C", "y"}, {"E", "has space"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(changed, []string{"B", "C", "E"}) {
		t.Errorf("changed = %v", changed)
	}
	b, _ := os.ReadFile(path)
	want := "A=1\r\nB=two\r\n# B=3\r\nC=y\r\n\r\nD=\"keep me\"\r\nE=\"has space\"\r\n"
	if string(b) != want {
		t.Errorf("got %q\nwant %q", b, want)
	}

	// A missing file is created.
	path = filepath.Join(t.TempDir(), ".env")
	if _, err := SetEnv(path, [][2]string{{"REDIS_HOST", "redis"}}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "REDIS_HOST=redis\n" {
		t.Errorf("new file = %q", b)
	}
}

func TestDatabaseName(t *testing.T) {
	for in, want := range map[string]string{"My Shop": "my_shop", "blog": "blog", "2fa-app": "app_2fa_app", "---": "golara", "cafأ©": "caf"} {
		if got := databaseName(in); got != want {
			t.Errorf("databaseName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAddMatchesInstall(t *testing.T) {
	dir := app(t, "", "")
	if _, err := Install(Options{Dir: dir, Services: []string{"pgsql"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(dir, []string{"redis"}); err != nil {
		t.Fatal(err)
	}
	r, err := Add(dir, []string{"mailpit", "redis"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Warnings) != 1 || len(r.Services) != 1 {
		t.Errorf("adding redis twice: %+v", r)
	}
	fresh := app(t, "", "")
	if _, err := Install(Options{Dir: fresh, Services: []string{"pgsql", "redis", "mailpit"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, dir, ComposeFile), read(t, fresh, ComposeFile); got != want {
		t.Errorf("after Add:\n%s\nfresh install:\n%s", got, want)
	}

	// To an application with no services: app gets its first depends_on.
	dir = app(t, "", "")
	if _, err := Install(Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(dir, []string{"mysql"}); err != nil {
		t.Fatal(err)
	}
	fresh = app(t, "", "")
	if _, err := Install(Options{Dir: fresh, Services: []string{"mysql"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, dir, ComposeFile), read(t, fresh, ComposeFile); got != want {
		t.Errorf("after Add:\n%s\nfresh install:\n%s", got, want)
	}

	if _, err := Add(dir, []string{"pgsql"}); err == nil || !strings.Contains(err.Error(), "one database") {
		t.Errorf("a second database: err = %v", err)
	}
	if _, err := Add(t.TempDir(), []string{"redis"}); err == nil || !strings.Contains(err.Error(), "dock:install") {
		t.Errorf("no compose.yaml: err = %v", err)
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, ComposeFile), []byte("services:\n  web:\n    image: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(other, []string{"redis"}); !errors.Is(err, ErrLayout) {
		t.Errorf("a foreign compose.yaml: err = %v, want ErrLayout", err)
	}
}

func TestRoute(t *testing.T) {
	ex := []string{"compose", "exec"}
	cat := func(parts ...[]string) []string { return slices.Concat(parts...) }
	for _, tc := range []struct {
		args []string
		tty  bool
		want []string
		in   string
	}{
		{[]string{"up", "-d"}, true, []string{"compose", "up", "-d"}, ""},
		{[]string{"logs", "-f", "app"}, true, []string{"compose", "logs", "-f", "app"}, ""},
		{[]string{"app", "migrate", "--seed"}, true, cat(ex, []string{"app", "go", "run", "./cmd/app", "migrate", "--seed"}), "app"},
		{[]string{"app", "migrate"}, false, cat(ex, []string{"-T", "app", "go", "run", "./cmd/app", "migrate"}), "app"},
		{[]string{"test"}, true, cat(ex, []string{"app", "go", "test", "./..."}), "app"},
		{[]string{"test", "-run", "TestLogin/ok", "-v"}, true, cat(ex, []string{"app", "go", "test", "./...", "-run", "TestLogin/ok", "-v"}), "app"},
		{[]string{"test", "./tests/feature/...", "-v"}, true, cat(ex, []string{"app", "go", "test", "./tests/feature/...", "-v"}), "app"},
		{[]string{"go", "mod", "tidy"}, true, cat(ex, []string{"app", "go", "mod", "tidy"}), "app"},
		{[]string{"golara", "make:model", "Post"}, true, cat(ex, []string{"app", "golara", "make:model", "Post"}), "app"},
		{[]string{"npm", "run", "build"}, true, cat(ex, []string{"app", "npm", "run", "build"}), "app"},
		{[]string{"shell"}, true, cat(ex, []string{"app", "bash"}), "app"},
		{[]string{"root-shell"}, true, cat(ex, []string{"-u", "root", "app", "bash"}), "app"},
		{[]string{"redis", "keys", "*"}, true, cat(ex, []string{"redis", "redis-cli", "keys", "*"}), "redis"},
	} {
		c := Route(tc.args, tc.tty)
		if !slices.Equal(c.Args, tc.want) || c.Exec != tc.in {
			t.Errorf("Route(%q, tty=%v) = %q in %q, want %q in %q", tc.args, tc.tty, c.Args, c.Exec, tc.want, tc.in)
		}
	}
	psql := Route([]string{"psql", "-c", "select 1"}, true)
	if psql.Exec != "pgsql" || !slices.Equal(psql.Args[len(psql.Args)-3:], []string{"sh", "-c", "select 1"}) ||
		!strings.Contains(psql.Args[5], `psql -U "$POSTGRES_USER"`) {
		t.Errorf("psql = %q", psql.Args)
	}
	if !Route(nil, true).Help || !Route([]string{"help"}, true).Help || !Route([]string{"open"}, true).Open {
		t.Error("help and open are not routed")
	}
}

// TestComposeConfig checks every golden file with docker compose config,
// where Docker is installed.
func TestComposeConfig(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not installed")
	}
	if exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("docker compose is not available")
	}
	for name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			b, err := os.ReadFile(filepath.Join("testdata", name+".yaml"))
			if err != nil {
				t.Fatal(err)
			}
			env := "DB_DATABASE=shop\nDB_USERNAME=golara\nDB_PASSWORD=password\n"
			for f, s := range map[string]string{ComposeFile: string(b), ".env": env} {
				if err := os.WriteFile(filepath.Join(dir, f), []byte(s), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("docker", "compose", "config", "-q")
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("docker compose config: %v\n%s", err, out)
			}
		})
	}
}

// pg_dump refuses a server newer than itself, so "golara schema:dump" in
// the container needs the client of the pgsql service's major version.
func TestThePostgresClientMatchesThePgsqlService(t *testing.T) {
	df, err := templates.ReadFile("templates/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	svc, err := templates.ReadFile("templates/services/pgsql.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(svc), "image: postgres:")
	if !ok {
		t.Fatalf("no postgres image in:\n%s", svc)
	}
	major, _, _ := strings.Cut(after, "-")
	if want := "postgresql-client-" + major + " "; !strings.Contains(string(df), want) {
		t.Errorf("the Dockerfile does not install %q for postgres:%s", want, major)
	}
}
