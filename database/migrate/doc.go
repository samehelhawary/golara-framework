// Package migrate provides the migrator, the migrations repository table and
// the migration file creator, ports of the source framework's
// Database\Migrations.
//
// Migrations are Go code compiled into the binary. Each one registers itself
// from an init function, with a name that follows the source framework's
// file-naming convention so that ordering and the migrations table stay
// compatible:
//
//	func init() {
//		migrate.Register("2026_12_09_000000_create_posts_table",
//			func(ctx context.Context, s *schema.Builder) error {
//				return s.Create(ctx, "posts", func(t *schema.Blueprint) {
//					t.ID()
//					t.String("title")
//					t.Timestamps()
//				})
//			},
//			func(ctx context.Context, s *schema.Builder) error {
//				return s.DropIfExists(ctx, "posts")
//			})
//	}
//
// The application imports its migrations package for these side effects
// (import _ "example.com/app/database/migrations"); "golara make:migration"
// writes such files into database/migrations.
//
// SQL migrations are supported too: RegisterSQL takes the up and down SQL,
// and FS loads every "<name>.up.sql" / "<name>.down.sql" pair of a directory
// of an fs.FS (for example an embed.FS).
//
// The migrations table has the source framework's columns (id, migration,
// batch), so a database migrated by a PHP application keeps its history.
//
// The source framework selects migrations by file path (--path). Here every
// registered migration remembers the file that registered it (the Go file,
// or the SQL file's path in its fs.FS), and a path selects the migrations
// registered from that file or from files directly inside that directory;
// see Migration.MatchesPath.
package migrate
