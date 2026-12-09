// Package resource provides API resources, the source framework's
// JsonResource and ResourceCollection: typed transformations of models
// (or any values) into JSON responses.
//
//	var PostResource = resource.Of(func(c *http.Ctx, p models.Post) resource.Map {
//		return resource.Map{
//			{"id", p.ID},
//			{"title", p.Title},
//			{"secret", resource.When(c.Query("admin") == "1", p.Secret)},
//			{"comments_count", resource.WhenCounted(&p, "comments", nil)},
//			resource.MergeWhen(p.Published, resource.Map{{"published_at", p.PublishedAt}}),
//		}
//	})
//
//	return PostResource.Make(post).Respond(c)              // {"data": {...}}
//	return PostResource.Collection(posts).Respond(c)       // {"data": [...]}
//	return PostResource.Paginate(page).Respond(c)          // {"data": [...], "links": {...}, "meta": {...}}
//
// A Map keeps its fields in the order written. When, WhenLoaded and the
// other conditional helpers return Missing when their condition fails,
// which leaves the field out; MergeWhen merges a Map (or a list into a
// list). Items and collections nested in a Map are written unwrapped,
// with the enclosing request.
//
// Responses follow the source framework's JSON: the data wrapped in
// "data" (Wrap, WithoutWrapping, ForceWrapping, per resource or
// globally) unless it already has that key, the With and Additional
// fields merged in, status 201 for a model that was just created, and the
// pagination links and meta of each paginator type.
package resource
