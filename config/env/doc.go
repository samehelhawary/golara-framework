// Package env loads environment files and reads environment variables.
//
// It replaces the source framework's Env class and its .env loading
// bootstrapper. The file parser is built in and follows the phpdotenv syntax:
// comments, "export", single and double quotes, escapes, multi-line quoted
// values and ${NAME} interpolation. See Parse.
//
// Load returns an immutable *Env. File values never overwrite variables that
// are already set in the process, and the process environment is not
// modified:
//
//	e, err := env.Load(env.Options{Dir: basePath})
//	debug := e.Bool("APP_DEBUG", false)
//
// Getters apply the source framework's special values: "true"/"(true)",
// "false"/"(false)", "empty"/"(empty)" and "null"/"(null)", where null counts
// as unset so the default applies.
//
// The application installs its Env with SetDefault at boot. The
// package-level helpers (env.String, env.Bool, ...) read that default.
package env
