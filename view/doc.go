// Package view is the app-facing side of Katana templates: the registry
// of compiled views (filled by the init functions golara gen views
// generates), rendering by name, view composers and creators, and data
// shared with every view (the source framework's View factory).
//
// Generated views register themselves:
//
//	func init() {
//		view.Register(view.Typed(view.Binding[PostsShowData]{
//			Name: "posts.show", Func: PostsShow, New: NewPostsShowData, FromMap: PostsShowDataFromMap,
//		}))
//	}
//
// and call [Compose] first thing, so composers run however a view is
// reached: by name, by calling its function, or as an include, layout or
// component. [Component] renders a component found by name at run time
// (<x-dynamic-component>).
package view
