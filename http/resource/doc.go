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
//
// # JSON:API
//
// JSONAPI resources write JSON:API documents (the source framework's
// JsonApiResource): resource objects with an id, a type, attributes cut
// to the request's sparse fieldset (fields[posts]=title), the
// identifiers of the relationships the request includes
// (include=author,comments.commenter), links and meta, with the included
// resource objects in "included", once per type and id, and the
// application/vnd.api+json content type. Relationships are declared with
// Strata relations, so what a request includes is loaded with one query
// per relation:
//
//	var PostResource = resource.JSONAPI[models.Post](nil).AttributeNames("title", "content")
//
//	func init() {
//		PostResource.Relationships(resource.Rel(models.PostRel.Author, AuthorResource))
//	}
//
//	return PostResource.Paginate(page).Respond(c)
package resource
