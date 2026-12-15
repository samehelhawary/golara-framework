package dock

import (
	"strings"
)

// Command is what one "golara dock" invocation runs.
type Command struct {
	// Args are the arguments of the docker tool ("compose", "exec", ...).
	Args []string
	// Exec names the service the command runs in, which must be running
	// first; empty for compose commands that manage the services.
	Exec string
	// Open asks to open the application in the browser instead.
	Open bool
	// Help asks for the usage text instead.
	Help bool
}

// Usage lists the dock commands.
const Usage = `Usage: golara dock <command> [arguments]

Services:
  up [-d]              start the environment (-d in the background)
  down [-v]            stop and remove the containers (-v also the data volumes)
  stop, restart, ps, logs [-f], build, pull
                       the docker compose commands of the same name

In the application container:
  app <command>        a console command: app migrate, app queue:work, app list
  test [args]          go test ./... (or the packages given, like ./tests/feature/...)
  go <args>            the go tool: go mod tidy, go get ...
  golara <args>        the golara tool: golara make:model Post -m
  npm <args>           npm: npm run build, npm run dev (Vite on VITE_PORT)
  npx <args>, node     npx and node
  shell, root-shell    a shell, as your user or as root

In the service containers:
  psql, mysql, mariadb a database shell on the application's database
  redis                redis-cli

  open                 open the application in the browser

Any other command is passed to docker compose.
`

// Route turns the arguments of "golara dock" into a docker command line.
// tty says whether standard input is a terminal; without one, exec gets
// -T so piped input and CI work.
func Route(args []string, tty bool) Command {
	if len(args) == 0 {
		return Command{Help: true}
	}
	execIn := func(service string, user string, cmd ...string) Command {
		a := []string{"compose", "exec"}
		if !tty {
			a = append(a, "-T")
		}
		if user != "" {
			a = append(a, "-u", user)
		}
		return Command{Args: append(append(a, service), cmd...), Exec: service}
	}
	shellIn := func(service, script string, rest []string) Command {
		return execIn(service, "", append([]string{"sh", "-c", script, "sh"}, rest...)...)
	}
	name, rest := args[0], args[1:]
	switch name {
	case "help", "-h", "--help":
		return Command{Help: true}
	case "open":
		return Command{Open: true}
	case "app":
		return execIn("app", "", append([]string{"go", "run", "./cmd/app"}, rest...)...)
	case "test":
		cmd := []string{"go", "test"}
		if !hasPackage(rest) {
			cmd = append(cmd, "./...")
		}
		return execIn("app", "", append(cmd, rest...)...)
	case "go", "golara", "npm", "npx", "node":
		return execIn("app", "", append([]string{name}, rest...)...)
	case "shell", "bash":
		return execIn("app", "", append([]string{"bash"}, rest...)...)
	case "root-shell":
		return execIn("app", "root", append([]string{"bash"}, rest...)...)
	case "psql":
		return shellIn("pgsql", `PGPASSWORD="$POSTGRES_PASSWORD" exec psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" "$@"`, rest)
	case "mysql":
		return shellIn("mysql", `MYSQL_PWD="$MYSQL_PASSWORD" exec mysql -u "$MYSQL_USER" "$MYSQL_DATABASE" "$@"`, rest)
	case "mariadb":
		return shellIn("mariadb", `MYSQL_PWD="$MARIADB_PASSWORD" exec mariadb -u "$MARIADB_USER" "$MARIADB_DATABASE" "$@"`, rest)
	case "redis", "redis-cli":
		return execIn("redis", "", append([]string{"redis-cli"}, rest...)...)
	}
	return Command{Args: append([]string{"compose"}, args...)}
}

// hasPackage reports whether go test arguments name packages: relative
// paths. A flag value that starts with "./" counts too; name the
// packages then (golara dock test ./... -coverprofile ./c.out).
func hasPackage(args []string) bool {
	for _, a := range args {
		if a == "." || a == ".." || strings.HasPrefix(a, "./") || strings.HasPrefix(a, "../") {
			return true
		}
	}
	return false
}
