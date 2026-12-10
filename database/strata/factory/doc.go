// Package factory provides model factories for Strata models: the source
// framework's Eloquent factories (Illuminate\Database\Eloquent\Factories).
//
// A factory is built from a definition function that returns a new model,
// with fake data from gofakeit through *F:
//
//	var UserFactory = factory.New(func(f *factory.F) User {
//		return User{Name: f.Name(), Email: f.Email()}
//	}).Define("admin", func(u *User) { u.Role = RoleAdmin })
//
//	users, err := UserFactory.Count(3).State("admin").Create(ctx)
//	user, err := UserFactory.CreateOne(ctx, func(u *User) { u.Name = "Taylor" })
//
// Factories are immutable: every builder method returns a new factory, so
// package-level factories can be shared and extended freely.
//
// # States
//
// State, Make and Create accept states in any of these forms, applied in
// order after the definition:
//
//	func(m *T)                 change the model
//	func(f *F, m *T)           change it with fake data or the index
//	func(f *F, m *T) error     the same, failing the operation
//	map[string]any             set columns by name (strata.ForceFill)
//	string                     a state named with Define
//
// Sequence, ForEachSequence and CrossJoinSequence cycle through states as
// the source's Sequence and CrossJoinSequence do; their steps may also be
// func(s Seq, m *T).
//
// # Relationships
//
// Relationships use the generated relation descriptors, so they are typed:
//
//	UserFactory.Has(factory.Children(UserRel.Posts, PostFactory.Count(3)))
//	UserFactory.Has(factory.Attached(UserRel.Roles, RoleFactory.Count(2), map[string]any{"active": true}))
//	PostFactory.For(factory.Parent(PostRel.Author, UserFactory))
//	PostFactory.For(factory.Parent(PostRel.Author, &user))
//	CommentFactory.For(factory.MorphParent(CommentRel.Commentable, PostFactory))
//	PostFactory.Recycle(&user).For(factory.Parent(PostRel.Author, UserFactory))
//
// Parents are created before the model (once per top-level call, shared by
// every model it makes, as in the source) and children after it is saved.
// Recycle provides models that parent relationships use instead of
// creating new ones.
//
// # Fake data
//
// F embeds *gofakeit.Faker. Faker seeds come from a package-level source:
// Seed makes the data reproducible, and SeedT seeds it for a test and logs
// the seed when the test fails (set GOLARA_FAKER_SEED to replay it).
package factory
