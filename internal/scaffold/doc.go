// Package scaffold holds the code generators: the make:* commands and
// stub:publish, the source framework's GeneratorCommand family.
//
// Each generator renders an embedded stub (stubs/*.stub, with the source
// framework's {{ placeholder }} syntax) into the application: a Go file
// for a type, gofmt'ed, or a Katana template. A stub in the application's
// stubs directory replaces the built-in one of the same name; stub:publish
// copies the built-in stubs there to be customised.
//
// Commands returns the commands for a Target, the application's
// directories. The foundation package registers them in every
// application's console, and the golara tool runs them without booting an
// application, so both "go run . make:model Post" and
// "golara make:model Post" work.
//
// The generated code follows the framework's conventions: lower-case
// package directories (app/http/controllers, app/models, database/seeders),
// snake_case file names, and the package clause of the files already in a
// directory. Names may be nested (Admin/UserController goes to
// app/http/controllers/admin); a name Go reserves or that is not an
// identifier is refused, and a type that exists is only replaced with
// --force.
package scaffold
