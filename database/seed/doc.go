// Package seed runs database seeders, the source framework's Seeder.
//
// A seeder is any value with a Run method. Applications register their
// seeders by name, usually from an init function in database/seeders (the
// files "golara make:seeder" writes):
//
//	func init() { seed.Register("UserSeeder", UserSeeder{}) }
//
//	type UserSeeder struct{}
//
//	func (UserSeeder) Run(ctx context.Context) error {
//		return seed.Call(ctx, "PostSeeder", "CommentSeeder")
//	}
//
// "golara db:seed" runs the seeder named "DatabaseSeeder" unless told
// otherwise. Names are matched with or without the source framework's
// "Database\Seeders\" namespace, so "Database\Seeders\UserSeeder" finds a
// seeder registered as "UserSeeder".
//
// The runner travels in the context: Call, CallSilent and CallOnce run
// nested seeders with the same output and once-per-run tracking, and
// Container and DB return what the command set up, where the source
// injects dependencies into run().
package seed
