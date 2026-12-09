// Package console provides console commands: the signature parser, command
// line binding, formatted output, components, prompts, the command registry
// and dispatcher, isolated commands and signal traps. It is the equivalent
// of the source framework's Console component (artisan).
//
// A command declares its arguments and options with the source framework's
// signature syntax:
//
//	type SendEmails struct{ Mailer *mail.Mailer }
//
//	func (*SendEmails) Signature() string {
//		return "mail:send {user : The ID of the user} {--queue : Queue the mail}"
//	}
//	func (*SendEmails) Description() string { return "Send a marketing email to a user" }
//
//	func (c *SendEmails) Handle(ctx context.Context, io *console.IO) error {
//		user := io.Argument("user")
//		if !io.OptionBool("queue") { ... }
//		io.Components().Info("Mail sent to [" + user + "]")
//		return nil
//	}
//
//	app := console.New("Golara", "1.0")
//	app.Register(&SendEmails{Mailer: m})
//	app.Closure("inspire", func(ctx context.Context, io *console.IO) error {
//		io.Comment("Simplicity is the ultimate sophistication.")
//		return nil
//	}).Describe("Display an inspiring quote")
//	os.Exit(app.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
//
// Tests run commands with Call and script prompts with FakePrompter:
//
//	app.SetPrompter(console.NewFakePrompter().ExpectConfirmation("Really?", true))
//	out, code, err := app.Call(ctx, "mail:send 42 --queue")
//
// Differences from the source framework:
//   - The command line parser is part of this package; there is no
//     dependency on a third-party CLI library.
//   - Dependencies are passed to the command when it is constructed (or by
//     generated injectors) instead of being injected into handle().
//   - Handle returns an error: nil, Exit(code), Fail(msg) or any error.
//   - Prompts are line based. Secret input is echoed and Anticipate does not
//     autocomplete, because the standard library has no terminal control.
//   - Isolated commands use a file lock (FileMutex); a cache-backed lock
//     arrives with the cache package.
package console
