// Package dock writes and drives the Docker development environment of a
// Golara application, the equivalent of the source framework's Docker
// development environment: a compose.yaml with the application and the
// services it uses (a database, Redis, a mail catcher, S3 storage, a
// search server, a WebSocket server) and a development image with Go and the golara tool.
//
// Install writes the files and points .env at the services; Add adds
// services to a compose.yaml written by Install; Route turns the
// arguments of "golara dock" into a docker compose command line.
package dock

import (
	"embed"
	"fmt"
	"slices"
	"strings"
)

//go:embed templates
var templates embed.FS

// Service is one service Install can add next to the application.
type Service struct {
	// Name is the compose service name and the --with value.
	Name string
	// Database marks a database server; an application has at most one.
	Database bool
	// Volume is the named volume holding the service's data, if any.
	Volume string
	// Env lists the .env values that point the application at the
	// service, in order.
	Env func(db string) [][2]string
	// Note is printed after the service is installed.
	Note string
	// Optional marks a service the application works without: app does
	// not wait for it.
	Optional bool
}

func dbEnv(conn, port string) func(string) [][2]string {
	return func(db string) [][2]string {
		return [][2]string{
			{"DB_CONNECTION", conn}, {"DB_HOST", conn}, {"DB_PORT", port},
			{"DB_DATABASE", db}, {"DB_USERNAME", "golara"}, {"DB_PASSWORD", "password"},
		}
	}
}

// s3Endpoint is the S3 server's address for the application and for the
// browser. A temporary URL is signed for its host, so both must use the
// same one: compose gives the container this name inside Docker, and
// browsers resolve every *.localhost name to this machine.
const s3Endpoint = "http://s3.localhost:9000"

// Services are the services Install knows, in the order they are written.
var Services = []Service{
	{Name: "pgsql", Database: true, Volume: "dock-pgsql", Env: dbEnv("pgsql", "5432")},
	{Name: "mysql", Database: true, Volume: "dock-mysql", Env: dbEnv("mysql", "3306")},
	{Name: "mariadb", Database: true, Volume: "dock-mariadb", Env: dbEnv("mariadb", "3306")},
	{Name: "redis", Volume: "dock-redis", Env: func(string) [][2]string {
		return [][2]string{{"REDIS_HOST", "redis"}}
	}},
	{Name: "mailpit", Env: func(string) [][2]string {
		return [][2]string{{"MAIL_MAILER", "smtp"}, {"MAIL_HOST", "mailpit"}, {"MAIL_PORT", "1025"}}
	}, Note: "mailpit: read the mail the application sends at http://localhost:8025"},
	{Name: "s3", Volume: "dock-s3", Env: func(string) [][2]string {
		return [][2]string{
			{"AWS_ACCESS_KEY_ID", "golara"}, {"AWS_SECRET_ACCESS_KEY", "password"},
			{"AWS_DEFAULT_REGION", "us-east-1"}, {"AWS_BUCKET", "local"},
			{"AWS_ENDPOINT", s3Endpoint}, {"AWS_USE_PATH_STYLE_ENDPOINT", "true"},
			{"AWS_URL", "http://localhost:9000/local"},
		}
	}, Note: "s3: an S3-compatible server (RustFS); the s3 disk needs the contrib/aws/s3 module, " +
		"it creates the bucket \"local\"; its console is at http://localhost:9001/rustfs/console/ (golara / password)"},
	{Name: "jaeger", Env: func(string) [][2]string {
		return [][2]string{{"OTEL_EXPORTER_OTLP_ENDPOINT", "http://jaeger:4318"}}
	}, Note: "jaeger: with the contrib/otel module, see the application's traces at http://localhost:16686"},
	{Name: "ssr", Optional: true, Env: func(string) [][2]string {
		return [][2]string{{"BRIDGE_SSR_ENABLED", "true"}, {"BRIDGE_SSR_URL", "http://ssr:13714"}}
	}, Note: "ssr: renders the Bridge pages on the server from bootstrap/ssr/ssr.js; run \"golara dock npm run build\", " +
		"then \"golara dock restart ssr\" after each build"},
	{Name: "websockets", Optional: true, Env: func(string) [][2]string {
		return [][2]string{
			{"BROADCAST_CONNECTION", "pusher"},
			{"PUSHER_APP_ID", "1"}, {"PUSHER_APP_KEY", "golara"}, {"PUSHER_APP_SECRET", "password"},
			{"PUSHER_HOST", "websockets"}, {"PUSHER_PORT", "8080"}, {"PUSHER_SCHEME", "http"},
			{"VITE_PUSHER_APP_KEY", "golara"}, {"VITE_PUSHER_HOST", "localhost"}, {"VITE_PUSHER_PORT", "8080"},
		}
	}, Note: "websockets: runs the application's ws:start command; add the contrib/wsserver and contrib/pusher modules and " +
		"register both in bootstrap/app.go (see \"golara docs deeper/websockets\"), then run " +
		"\"golara dock up -d\"; browsers connect to localhost:8080"},
	{Name: "meilisearch", Volume: "dock-meilisearch", Env: func(string) [][2]string {
		return [][2]string{{"MEILISEARCH_HOST", "http://meilisearch:7700"}, {"MEILISEARCH_KEY", "masterKey"}}
	}, Note: "meilisearch: Golara has no search package; use the Meilisearch Go client with MEILISEARCH_HOST and MEILISEARCH_KEY"},
}

// aliases are other names --with accepts.
var aliases = map[string]string{"postgres": "pgsql", "postgresql": "pgsql", "minio": "s3", "mail": "mailpit", "otel": "jaeger", "bridge-ssr": "ssr",
	"ws": "websockets", "websocket": "websockets", "wsserver": "websockets"}

// DefaultServices are installed when none are named.
var DefaultServices = []string{"pgsql", "redis", "mailpit"}

// lookup returns the service called name (or one of its aliases).
func lookup(name string) (Service, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if a, ok := aliases[name]; ok {
		name = a
	}
	i := slices.IndexFunc(Services, func(s Service) bool { return s.Name == name })
	if i < 0 {
		return Service{}, false
	}
	return Services[i], true
}

// resolve checks names and returns their services in the order of
// Services, without duplicates.
func resolve(names []string) ([]Service, error) {
	seen := map[string]bool{}
	for _, n := range names {
		if strings.TrimSpace(n) == "" {
			continue
		}
		s, ok := lookup(n)
		if !ok {
			return nil, fmt.Errorf("dock: unknown service %q; choose from %s", n, strings.Join(Names(), ", "))
		}
		seen[s.Name] = true
	}
	var out []Service
	for _, s := range Services {
		if seen[s.Name] {
			out = append(out, s)
		}
	}
	if dbs := databases(out); len(dbs) > 1 {
		return nil, fmt.Errorf("dock: choose one database, not %s", strings.Join(dbs, " and "))
	}
	return out, nil
}

func databases(ss []Service) []string {
	var dbs []string
	for _, s := range ss {
		if s.Database {
			dbs = append(dbs, s.Name)
		}
	}
	return dbs
}

// Names returns the names of Services.
func Names() []string {
	names := make([]string, len(Services))
	for i, s := range Services {
		names[i] = s.Name
	}
	return names
}

// SplitList splits a --with value ("pgsql,redis" or "pgsql redis").
func SplitList(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
}

func block(s Service) string {
	b, err := templates.ReadFile("templates/services/" + s.Name + ".yaml")
	if err != nil {
		panic("dock: no template for " + s.Name) // every service has one; a test checks it
	}
	return string(b)
}
