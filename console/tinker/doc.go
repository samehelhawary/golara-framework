// Package tinker is the tinker console command: an interactive console
// over the booted application.
//
// Go cannot evaluate Go code at run time, so the console evaluates the
// expression language of runtime Katana templates (package katana/expr)
// instead, with functions that reach the application: configuration,
// the database, the cache and the routes. Each line is an expression;
// name = expr stores a session variable and _ holds the last result:
//
//	> users = sql("select id, email from users where active = ?", true)
//	> count(users)
//	2
//	> find("users", 1).email
//	ada@example.com
//
// Strata models are read by name, in their serialized form, so hidden
// fields stay hidden: model_find("User", 1), model_rows("User",
// {"active": true}), model_count("User").
//
// In a terminal, lines are read with a line editor (package
// internal/term): cursor keys, history kept in
// storage/framework/tinker_history and Tab completion.
//
// The framework registers the command, so it runs as "go run ./cmd/app
// tinker" in an application. With --execute (-e) it
// evaluates one expression and exits; with input that is not a terminal
// it runs it as a script, one expression per line, and exits with 1 when
// a line failed.
//
// Applications add functions by registering the command again with
// [WithFunc] or [WithFuncs], which replaces the framework's one:
//
//	app.Console().Register(tinker.Command(app, tinker.WithFunc("greet", greet, "greet(name): a greeting")))
//
// In production the command asks for confirmation (or needs --force),
// since it has full access to the database.
package tinker
