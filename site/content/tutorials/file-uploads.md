# Tutorial: file uploads

This tutorial adds two kinds of upload to an application with sign-in. Users upload an avatar from their profile page: the application cuts it to a square, stores it on the `public` disk and shows it to everyone. Users also upload documents that only they can download: those go to a private disk and leave it through a handler that checks the owner. Old files are deleted when they are replaced and when the account is deleted, and tests cover all of it without writing to the real disks.

You need Go 1.27 and the `golara` CLI ([Installation](../getting-started/installation.md)). This page is replayed automatically from its own commands and listings on every change, so what it shows is what runs. The [authentication tutorial](auth.md) explains the starter this page begins with.

## 1. Create the application

<!-- tutorial-step -->
```sh
golara new locker --auth=plain --module=example.com/locker
cd locker
```

`--auth=plain` gives the application registration, login and a profile page (`/profile`), with the controllers, views and tests in your own module. Generate the files this tutorial fills in:

<!-- tutorial-step -->
```sh
golara make:migration add_avatar_to_users_table
golara make:model Document -m
golara make:controller AvatarController
golara make:controller DocumentController
```

## 2. The migrations

A user has at most one avatar, so the path of its file is a column of `users`. Edit the two functions of the `add_avatar_to_users_table` file in `database/migrations`:

<!-- tutorial-patch database/migrations/*_add_avatar_to_users_table.go
<<<<
				//
			})
		},
		// Reverse the migrations.
====
				t.String("avatar_path").Nullable()
			})
		},
		// Reverse the migrations.
>>>>
<<<<
				//
====
				t.DropColumn("avatar_path")
>>>>
-->
```go ignore
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				t.String("avatar_path").Nullable()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				t.DropColumn("avatar_path")
			})
		},
```

A document belongs to a user. The table keeps where the file is stored (`path`) and what the user called it (`name`), because the stored name is random. Edit the `create_documents_table` file:

<!-- tutorial-patch database/migrations/*_create_documents_table.go
<<<<
				t.ID()
				t.Timestamps()
====
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("name")
				t.String("path")
				t.String("mime_type")
				t.UnsignedBigInteger("size")
				t.Timestamps()
>>>>
-->
```go ignore
			return s.Create(ctx, "documents", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("name")
				t.String("path")
				t.String("mime_type")
				t.UnsignedBigInteger("size")
				t.Timestamps()
			})
```

## 3. The models

In `app/models/user.go`, add the `AvatarPath` field to the `User` struct:

<!-- tutorial-patch app/models/user.go
<<<<
	Remember        *string    `db:"remember_token" hidden:""`
}
====
	Remember        *string    `db:"remember_token" hidden:""`
	AvatarPath      *string    `db:"avatar_path"`
}
>>>>
-->
```go ignore
type User struct {
	strata.IDModel
	Name            string     `db:"name" fillable:""`
	Email           string     `db:"email" fillable:""`
	EmailVerifiedAt *time.Time `db:"email_verified_at"`
	Password        string     `db:"password" fillable:"" hidden:""`
	Remember        *string    `db:"remember_token" hidden:""`
	AvatarPath      *string    `db:"avatar_path"`
}
```

Replace `app/models/document.go`:

<!-- tutorial-file app/models/document.go -->
```go ignore
package models

import (
	"github.com/samehelhawary/golara-framework/database/strata"
)

// Document is a file a user uploaded. The file is on the private
// "local" disk at Path; Name is the name it had on the user's computer.
//
//golara:model
type Document struct {
	strata.IDModel
	UserID   int64  `db:"user_id"`
	Name     string `db:"name"`
	Path     string `db:"path" hidden:""`
	MimeType string `db:"mime_type"`
	Size     int64  `db:"size"`
}
```

None of the fields is `fillable`: the controller sets each one from the upload and the signed-in user, never from the request's other fields. `Path` is `hidden`, so it stays out of the model's JSON. Generate the model code and run the migrations:

<!-- tutorial-step -->
```sh
golara gen models app/models
go run ./cmd/app migrate
```

## 4. Where the files go

The application has three [disks](../deeper/filesystem.md) without any configuration. Two of them are local directories:

| Disk | Root | Meant for |
|---|---|---|
| `local` (the default) | `storage/app/private` | Files that only the application reads |
| `public` | `storage/app/public` | Files anyone may see; their URLs start with `APP_URL/storage` |

Avatars go on `public` and documents on `local`. The Go server does not serve `public/` or `storage/` on its own, though, and a fresh application gives `/storage/...` to the `local` disk instead: that disk has `serve` on, which makes `/storage/{path}` a route that sends `local` files to links signed with `TemporaryURL`. A request for an avatar there is answered 403 (404 in production), because it carries no signature.

Swap the two. In `config/config.go`, change the end of `Configure`:

<!-- tutorial-patch config/config.go
<<<<
	return r.Set("auth", map[string]any{
====
	if err := r.Set("auth", map[string]any{
>>>>
<<<<
		"password_timeout": 10800,
	})
}
====
		"password_timeout": 10800,
	}); err != nil {
		return err
	}

	// Serve the public disk at /storage, so the avatars stored on it can
	// be shown. The private "local" disk is no longer served: its files
	// are sent by the application's own handlers.
	if err := r.Set("filesystems.disks.public.serve", true); err != nil {
		return err
	}
	return r.Set("filesystems.disks.local.serve", false)
}
>>>>
-->
```go ignore
	if err := r.Set("auth", map[string]any{
		// ...
		"password_timeout": 10800,
	}); err != nil {
		return err
	}

	// Serve the public disk at /storage, so the avatars stored on it can
	// be shown. The private "local" disk is no longer served: its files
	// are sent by the application's own handlers.
	if err := r.Set("filesystems.disks.public.serve", true); err != nil {
		return err
	}
	return r.Set("filesystems.disks.local.serve", false)
}
```

Now `GET /storage/{path}` sends files of the `public` disk. The disk's visibility is `public`, so the route asks for no signature. Nothing on the `local` disk has a URL any more: a document leaves the application only through the controller of step 7, which checks who is asking on every request.

In production you can let a reverse proxy serve the public files instead. `go run ./cmd/app storage:link` creates the link `public/storage` → `storage/app/public` that such a server expects (on Windows, creating a symbolic link needs Developer Mode or an elevated prompt). The application itself never reads that link.

## 5. Helpers on the user

The views need the avatar's URL and the controllers need a directory per user. Create `app/models/user_files.go`:

<!-- tutorial-file app/models/user_files.go -->
```go ignore
package models

import (
	"fmt"

	"github.com/samehelhawary/golara-framework/filesystem"
)

// AvatarURL is the public URL of the user's avatar, or "" without one.
func (u *User) AvatarURL() string {
	if u.AvatarPath == nil {
		return ""
	}
	disk, err := filesystem.Drive("public")
	if err != nil {
		return ""
	}
	url, err := disk.URL(*u.AvatarPath)
	if err != nil {
		return ""
	}
	return url
}

// DocumentsDir is the directory of the user's documents on the private
// "local" disk.
func (u *User) DocumentsDir() string {
	return fmt.Sprintf("documents/%d", u.ID)
}
```

`filesystem.Drive` returns a disk of the application's storage manager; `app.Storage().Disk` is the same thing when you hold the application. `URL` joins the disk's `url` setting and the path: `http://localhost:8000/storage/avatars/<name>.jpg` with the default `APP_URL`.

## 6. The avatar

### The form

A form that sends files needs `enctype="multipart/form-data"`; without it the browser sends only the file's name. The form still needs `@csrf`: the token travels as one more part of the multipart body. In `resources/views/profile/edit.katana.html`, add `avatarURL` to the props and a section at the top of the page:

<!-- tutorial-patch resources/views/profile/edit.katana.html
<<<<
@props(name string, email string, verified bool)
====
@props(name string, email string, verified bool, avatarURL string)
>>>>
<<<<
@section("content")
====
@section("content")
<section class="panel">
<h3>Avatar</h3>
@if(avatarURL != "")
<img src="{{ avatarURL }}" alt="Your avatar" width="128" height="128">
@else
<p class="muted">You have no avatar yet.</p>
@endif
<form method="POST" action="{{ route("avatar.update") }}" enctype="multipart/form-data">
@csrf
<label for="avatar">Image</label>
<input id="avatar" type="file" name="avatar" accept="image/*" required>
@error("avatar", "updateAvatar")<p class="error">{{ message }}</p>@enderror
<div class="actions">
@if(session("status") == "avatar-updated")<span class="muted">Saved.</span>@endif
<button type="submit">Upload</button>
</div>
</form>
@if(avatarURL != "")
<form method="POST" action="{{ route("avatar.destroy") }}">
@csrf
@method("DELETE")
<button type="submit" class="link">Remove the avatar</button>
</form>
@endif
</section>
>>>>
-->
```html
@props(name string, email string, verified bool, avatarURL string)
@extends("layouts.app", {title: "Profile"})
@section("content")
<section class="panel">
<h3>Avatar</h3>
@if(avatarURL != "")
<img src="{{ avatarURL }}" alt="Your avatar" width="128" height="128">
@else
<p class="muted">You have no avatar yet.</p>
@endif
<form method="POST" action="{{ route("avatar.update") }}" enctype="multipart/form-data">
@csrf
<label for="avatar">Image</label>
<input id="avatar" type="file" name="avatar" accept="image/*" required>
@error("avatar", "updateAvatar")<p class="error">{{ message }}</p>@enderror
<div class="actions">
@if(session("status") == "avatar-updated")<span class="muted">Saved.</span>@endif
<button type="submit">Upload</button>
</div>
</form>
@if(avatarURL != "")
<form method="POST" action="{{ route("avatar.destroy") }}">
@csrf
@method("DELETE")
<button type="submit" class="link">Remove the avatar</button>
</form>
@endif
</section>
```

The page already has three forms, and the other two report errors into named bags. The avatar form does the same (`updateAvatar`), so a bad image shows its message under this form only. `accept="image/*"` only filters the browser's file picker; the server checks the file again.

In `app/http/controllers/profile_controller.go`, pass the URL to the view:

<!-- tutorial-patch app/http/controllers/profile_controller.go
<<<<
views.ProfileEditData{Name: u.Name, Email: u.Email, Verified: u.HasVerifiedEmail()}
====
views.ProfileEditData{
		Name:      u.Name,
		Email:     u.Email,
		Verified:  u.HasVerifiedEmail(),
		AvatarURL: u.AvatarURL(),
	}
>>>>
-->
```go ignore
	return http.RenderView(c, 200, views.ProfileEdit, views.ProfileEditData{
		Name:      u.Name,
		Email:     u.Email,
		Verified:  u.HasVerifiedEmail(),
		AvatarURL: u.AvatarURL(),
	})
```

### The controller

Replace `app/http/controllers/avatar_controller.go`:

<!-- tutorial-file app/http/controllers/avatar_controller.go -->
```go ignore
package controllers

import (
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/image"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/validation"
	"github.com/samehelhawary/golara-framework/validation/rule"
)

// AvatarController sets and removes the signed-in user's avatar.
type AvatarController struct{ Controller }

// avatarRules accept a JPEG, PNG, GIF, BMP or WebP image of at most
// 2 MB and at least 100 by 100 pixels.
var avatarRules = validation.Rules{
	"avatar": []any{"required", rule.ImageFile().
		Max("2mb").
		Dimensions(rule.Dimensions().MinWidth(100).MinHeight(100))},
}.MustCompile()

// Update stores a new avatar: a 256 by 256 JPEG cut from the middle of
// the upload. The old avatar's file is deleted.
func (AvatarController) Update(c *http.Ctx) error {
	u, err := currentUser(c)
	if err != nil {
		return err
	}
	if _, err := validation.ValidateRequest(c, avatarRules, validation.WithErrorBag("updateAvatar")); err != nil {
		return err
	}
	file, err := c.FormFile("avatar")
	if err != nil {
		return err
	}

	path, err := image.FromUpload(file).
		Orient().
		Cover(256, 256).
		ToJpg().
		Quality(85).
		Store(c, "avatars", "public")
	if err != nil {
		return err
	}

	old := u.AvatarPath
	u.AvatarPath = &path
	if err := strata.Save(c, u); err != nil {
		return err
	}
	if err := deleteAvatarFile(c, old); err != nil {
		return err
	}
	return routing.Redirect(c).Route("profile.edit").With("status", "avatar-updated").Send()
}

// Destroy removes the avatar.
func (AvatarController) Destroy(c *http.Ctx) error {
	u, err := currentUser(c)
	if err != nil {
		return err
	}
	old := u.AvatarPath
	u.AvatarPath = nil
	if err := strata.Save(c, u); err != nil {
		return err
	}
	if err := deleteAvatarFile(c, old); err != nil {
		return err
	}
	return routing.Redirect(c).Route("profile.edit").Send()
}

// deleteAvatarFile deletes an avatar's file from the public disk; a nil
// path is no file.
func deleteAvatarFile(c *http.Ctx, path *string) error {
	if path == nil {
		return nil
	}
	disk, err := filesystem.Drive("public")
	if err != nil {
		return err
	}
	return disk.Delete(c, *path)
}
```

The rules come first. `rule.ImageFile()` is `file|image`: the file's content, not its name or the type the browser claims, must be a JPEG, PNG, GIF, BMP, WebP, AVIF, HEIC or HEIF image. `Max("2mb")` is the `max` rule in kilobytes, and like the source framework it counts a megabyte as 1000 kilobytes, so the message says "2000 kilobytes". `rule.Dimensions()` reads the image's size and rejects avatars smaller than 100 by 100 pixels. The other file rules are `file`, `mimes`, `mimetypes`, `extensions` and `dimensions`; see [Validation](../basics/validation.md).

`c.FormFile("avatar")` returns the upload as an `*http.UploadedFile` (`c.HasFile` and `c.FormFiles` are its siblings). The [image package](../deeper/images.md) reads it with `image.FromUpload`, and each method adds a step:

- `Orient` turns photos from phones upright, using their EXIF orientation.
- `Cover(256, 256)` scales the image until it covers 256 by 256 pixels and cuts the middle out of it, so a portrait photo loses its top and bottom.
- `ToJpg().Quality(85)` encodes the result as a JPEG, whatever the upload was.
- `Store(c, "avatars", "public")` writes it to the `public` disk under a random name and returns the path, such as `avatars/gxwhaRmAfXAkkb98ou9ZMhiNMSscmQipEg8Ybe4F.jpg`.

Nothing is decoded until `Store` runs. The default driver is pure Go and needs nothing installed. For large images or WebP and AVIF output there is a libvips driver, `contrib/vips`, which needs cgo; see [Drivers](../deeper/images.md#drivers).

The old file is deleted after the new path is saved, never before: if the save fails, the user keeps a working avatar. `Delete` does not complain about a file that is already gone.

Register the routes. In `routes/web.go`, add them to the group that has the `auth` middleware:

<!-- tutorial-patch routes/web.go
<<<<
		r.Delete("/profile", controllers.ProfileController{}.Destroy).As("profile.destroy")
====
		r.Delete("/profile", controllers.ProfileController{}.Destroy).As("profile.destroy")

		r.Post("/profile/avatar", controllers.AvatarController{}.Update).As("avatar.update")
		r.Delete("/profile/avatar", controllers.AvatarController{}.Destroy).As("avatar.destroy")
>>>>
-->
```go ignore
	r.Group(func(r *routing.Router) {
		r.Get("/profile", controllers.ProfileController{}.Edit).As("profile.edit")
		r.Patch("/profile", controllers.ProfileController{}.Update).As("profile.update")
		r.Delete("/profile", controllers.ProfileController{}.Destroy).As("profile.destroy")

		r.Post("/profile/avatar", controllers.AvatarController{}.Update).As("avatar.update")
		r.Delete("/profile/avatar", controllers.AvatarController{}.Destroy).As("avatar.destroy")
	}, routing.Middleware("auth"))
```

## 7. Documents

### The controller

Replace `app/http/controllers/document_controller.go`:

<!-- tutorial-file app/http/controllers/document_controller.go -->
```go ignore
package controllers

import (
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/validation"
	"github.com/samehelhawary/golara-framework/validation/rule"

	"example.com/locker/app/models"
	"example.com/locker/resources/views"
)

// DocumentController lists, receives, sends and deletes the signed-in
// user's documents.
type DocumentController struct{ Controller }

// documentRules accept a PDF or a plain text file of at most
// 10 MB. The file's content decides its type, not its name.
var documentRules = validation.Rules{
	"document": []any{"required", rule.File().
		Types("pdf", "txt").
		Max("10mb")},
}.MustCompile()

// Index lists the user's documents.
func (DocumentController) Index(c *http.Ctx) error {
	u, err := currentUser(c)
	if err != nil {
		return err
	}
	docs, err := strata.Query[*models.Document](c).
		Where(models.DocumentColUserID, u.ID).
		OrderByDesc(models.DocumentColID).
		Get(c)
	if err != nil {
		return err
	}
	return http.RenderView(c, 200, views.DocumentsIndex, views.DocumentsIndexData{Documents: docs})
}

// Store saves an uploaded document on the private disk, under a random
// name in the user's own directory.
func (DocumentController) Store(c *http.Ctx) error {
	u, err := currentUser(c)
	if err != nil {
		return err
	}
	if _, err := validation.ValidateRequest(c, documentRules); err != nil {
		return err
	}
	file, err := c.FormFile("document")
	if err != nil {
		return err
	}
	disk, err := filesystem.Drive("local")
	if err != nil {
		return err
	}
	path, err := disk.PutFile(c, u.DocumentsDir(), file)
	if err != nil {
		return err
	}

	doc := &models.Document{
		UserID:   u.ID,
		Name:     file.ClientName(),
		Path:     path,
		MimeType: file.MimeType(),
		Size:     file.Size(),
	}
	if err := strata.Save(c, doc); err != nil {
		_ = disk.Delete(c, path)
		return err
	}
	return routing.Redirect(c).Route("documents.index").With("status", "document-uploaded").Send()
}

// Show sends a document as a download, under the name it was uploaded
// with.
func (DocumentController) Show(c *http.Ctx) error {
	doc, err := ownDocument(c)
	if err != nil {
		return err
	}
	disk, err := filesystem.Drive("local")
	if err != nil {
		return err
	}
	return disk.Download(c, doc.Path, doc.Name, nil)
}

// Destroy deletes a document and its file.
func (DocumentController) Destroy(c *http.Ctx) error {
	doc, err := ownDocument(c)
	if err != nil {
		return err
	}
	if err := strata.Delete(c, doc); err != nil {
		return err
	}
	disk, err := filesystem.Drive("local")
	if err != nil {
		return err
	}
	if err := disk.Delete(c, doc.Path); err != nil {
		return err
	}
	return routing.Redirect(c).Route("documents.index").Send()
}

// ownDocument finds the document of the route among the signed-in
// user's documents. Another user's document is not found: the answer
// is 404, so nobody learns which ids exist.
func ownDocument(c *http.Ctx) (*models.Document, error) {
	u, err := currentUser(c)
	if err != nil {
		return nil, err
	}
	return strata.Query[*models.Document](c).
		Where(models.DocumentColUserID, u.ID).
		FindOrFail(c, c.Param("document"))
}
```

- `rule.File().Types("pdf", "txt")` is `file|mimes:pdf,txt`. Like `image`, `mimes` looks at the content: a text file renamed `report.pdf` is refused.
- `disk.PutFile` copies the upload to the user's directory under a random name with the extension of its content, and returns the path. The name the user chose is kept in the `name` column only, so it never becomes part of a path on the server.
- `disk.Download` sends the file with `Content-Disposition: attachment` and the original name. `disk.Serve` would show it in the browser instead.
- `ownDocument` looks the document up among the signed-in user's documents only. Another user's id is not found, and `FindOrFail`'s error becomes a 404. The answer is the same whether the document exists or not.

If you need a link that works without a session, such as one in an email, a disk can sign one that expires: `disk.TemporaryURL(ctx, path, expires)`. For a local disk that needs `serve` on, which step 4 turned off for `local`. Anyone who holds such a link can download the file until it expires, so the handler above is the safer default.

### The view

Create `resources/views/documents/index.katana.html`:

<!-- tutorial-file resources/views/documents/index.katana.html -->
```html
@use("example.com/locker/app/models")
@use("github.com/samehelhawary/golara-framework/support/number")
@props(documents []*models.Document)
@extends("layouts.app", {title: "Documents"})
@section("content")
<section class="panel">
<h3>Upload a document</h3>
<p class="muted">PDF or text files of up to 10 MB. Only you can download them.</p>
<form method="POST" action="{{ route("documents.store") }}" enctype="multipart/form-data">
@csrf
<label for="document">File</label>
<input id="document" type="file" name="document" required>
@error("document")<p class="error">{{ message }}</p>@enderror
<div class="actions">
@if(session("status") == "document-uploaded")<span class="muted">Uploaded.</span>@endif
<button type="submit">Upload</button>
</div>
</form>
</section>

<section class="panel">
<h3>Your documents</h3>
@forelse(documents as doc)
<div class="actions">
<a href="{{ route("documents.show", doc.ID) }}">{{ doc.Name }}</a>
<span class="muted">{{ number.FileSize(doc.Size) }}</span>
<form method="POST" action="{{ route("documents.destroy", doc.ID) }}">
@csrf
@method("DELETE")
<button type="submit" class="link">Delete</button>
</form>
</div>
@empty
<p class="muted">No documents yet.</p>
@endforelse
</section>
@endsection
```

`number.FileSize` formats the byte count ("19 B", "1 KB"). `@use` imports a package into the view, as an import does in Go.

### Routes, navigation and the body limit

In `routes/web.go`, add the document routes after the avatar routes:

<!-- tutorial-patch routes/web.go
<<<<
		r.Delete("/profile/avatar", controllers.AvatarController{}.Destroy).As("avatar.destroy")
====
		r.Delete("/profile/avatar", controllers.AvatarController{}.Destroy).As("avatar.destroy")

		r.Get("/documents", controllers.DocumentController{}.Index).As("documents.index")
		r.Post("/documents", controllers.DocumentController{}.Store).As("documents.store")
		r.Get("/documents/{document}", controllers.DocumentController{}.Show).As("documents.show")
		r.Delete("/documents/{document}", controllers.DocumentController{}.Destroy).As("documents.destroy")
>>>>
-->
```go ignore
		r.Get("/documents", controllers.DocumentController{}.Index).As("documents.index")
		r.Post("/documents", controllers.DocumentController{}.Store).As("documents.store")
		r.Get("/documents/{document}", controllers.DocumentController{}.Show).As("documents.show")
		r.Delete("/documents/{document}", controllers.DocumentController{}.Destroy).As("documents.destroy")
```

In `resources/views/layouts/app.katana.html`, link the page from the navigation bar, after the dashboard link (inside `@auth`, so guests do not see it):

<!-- tutorial-patch resources/views/layouts/app.katana.html
<<<<
<a href="{{ route("dashboard") }}" @class(["active" => routeIs(w, "dashboard")])>Dashboard</a>
====
<a href="{{ route("dashboard") }}" @class(["active" => routeIs(w, "dashboard")])>Dashboard</a>
<a href="{{ route("documents.index") }}" @class(["active" => routeIs(w, "documents.*")])>Documents</a>
>>>>
-->
```html
<a href="{{ route("dashboard") }}" @class(["active" => routeIs(w, "dashboard")])>Dashboard</a>
<a href="{{ route("documents.index") }}" @class(["active" => routeIs(w, "documents.*")])>Documents</a>
```

One more limit applies before any rule runs. The global middleware refuses request bodies over 8 MiB with a 413 response, the default of `foundation.DefaultMaxPostSize`. A 9 MB document would never reach `Max("10mb")`; the user would get the 413 error page instead of a message under the form. Raise the limit in `bootstrap/app.go`:

<!-- tutorial-patch bootstrap/app.go
<<<<
		WithMiddleware(func(m *foundation.Middleware) {
			//
		}).
====
		WithMiddleware(func(m *foundation.Middleware) {
			// Documents may be 10 MB; leave room for the rest of the form.
			m.MaxPostSize(12 << 20)
		}).
>>>>
-->
```go ignore
		WithMiddleware(func(m *foundation.Middleware) {
			// Documents may be 10 MB; leave room for the rest of the form.
			m.MaxPostSize(12 << 20)
		}).
```

The limit covers the whole body, so it must be larger than the largest file the rules accept. It is also what keeps a client from sending a gigabyte before validation can say no.

## 8. Deleting the account

When a user deletes their account, the foreign key removes their documents' rows, but not the files. A [model hook](../strata/events.md) can: `Deleted` runs after the user's row is gone, whichever code deleted it. Add it to `app/models/user_files.go`:

<!-- tutorial-patch app/models/user_files.go
<<<<
import (
	"fmt"
====
import (
	"context"
	"fmt"
>>>>
<<<<
====

// Deleted runs after the user's row is deleted. The documents' rows go
// with it (the foreign key cascades); the files go here.
func (u *User) Deleted(ctx context.Context) error {
	if u.AvatarPath != nil {
		public, err := filesystem.Drive("public")
		if err != nil {
			return err
		}
		if err := public.Delete(ctx, *u.AvatarPath); err != nil {
			return err
		}
	}
	private, err := filesystem.Drive("local")
	if err != nil {
		return err
	}
	return private.DeleteDirectory(ctx, u.DocumentsDir())
}
>>>>
-->
```go ignore
// Deleted runs after the user's row is deleted. The documents' rows go
// with it (the foreign key cascades); the files go here.
func (u *User) Deleted(ctx context.Context) error {
	if u.AvatarPath != nil {
		public, err := filesystem.Drive("public")
		if err != nil {
			return err
		}
		if err := public.Delete(ctx, *u.AvatarPath); err != nil {
			return err
		}
	}
	private, err := filesystem.Drive("local")
	if err != nil {
		return err
	}
	return private.DeleteDirectory(ctx, u.DocumentsDir())
}
```

Keeping each user's documents in a directory of their own is what makes this one call. The hook runs for `strata.Delete` on a user, which is what the profile page's "Delete Account" form does; a query that deletes rows directly fires no events.

Compile the views and build:

<!-- tutorial-step -->
```sh
golara gen views resources/views
go build ./...
go vet ./...
```

## 9. Try it

Start the server:

<!-- tutorial-step -->
```sh
go run ./cmd/app
```

Open http://localhost:8000/register, create an account, and upload an avatar from the profile page and a PDF from the Documents page. A visitor who is not signed in is sent to the login page:

<!-- tutorial-step -->
```sh
curl -i http://localhost:8000/documents
```

```text
HTTP/1.1 302 Found
Content-Type: text/html; charset=utf-8
Location: http://localhost:8000/login
```

The responses on this page leave out some headers.

The other routes need a session and a CSRF token, so to try them with curl, keep the cookies in a jar and read the token from each form first. In a POSIX shell, with a `photo.jpg` and a `notes.txt` in the current directory:

```sh
token() { curl -s -b jar.txt -c jar.txt "http://localhost:8000$1" | sed -n 's/.*name="_token" value="\([^"]*\)".*/\1/p' | head -n 1; }

curl -s -b jar.txt -c jar.txt -o /dev/null -w '%{http_code} %{redirect_url}\n' http://localhost:8000/register \
  -d "_token=$(token /register)" -d name=Ada -d email=ada@example.com \
  -d password=password -d password_confirmation=password
```

```text
302 http://localhost:8000/dashboard
```

`-F` sends a multipart body, as the form does; `@photo.jpg` attaches the file:

```sh
curl -s -b jar.txt -c jar.txt -o /dev/null -w '%{http_code} %{redirect_url}\n' http://localhost:8000/profile/avatar \
  -F "_token=$(token /profile)" -F avatar=@photo.jpg
curl -s -b jar.txt http://localhost:8000/profile | grep '<img'
```

```text
302 http://localhost:8000/profile
<img src="http://localhost:8000/storage/avatars/gxwhaRmAfXAkkb98ou9ZMhiNMSscmQipEg8Ybe4F.jpg" alt="Your avatar" width="128" height="128">
```

The avatar's URL works without a session:

```sh
curl -I http://localhost:8000/storage/avatars/gxwhaRmAfXAkkb98ou9ZMhiNMSscmQipEg8Ybe4F.jpg
```

```text
HTTP/1.1 200 OK
Cache-Control: no-store, no-cache, must-revalidate, max-age=0
Content-Length: 1619
Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'; sandbox
Content-Type: image/jpeg
```

A text file is not an image; the error is flashed and shown under the avatar form:

```sh
curl -s -b jar.txt -c jar.txt -o /dev/null http://localhost:8000/profile/avatar \
  -F "_token=$(token /profile)" -F avatar=@notes.txt
curl -s -b jar.txt http://localhost:8000/profile | grep 'class="error"'
```

```text
<p class="error">The avatar field must be an image.</p><div class="actions">
```

The same file is a valid document, and its owner can download it:

```sh
curl -s -b jar.txt -c jar.txt -o /dev/null http://localhost:8000/documents \
  -F "_token=$(token /documents)" -F document=@notes.txt
curl -i -b jar.txt http://localhost:8000/documents/1
```

```text
HTTP/1.1 200 OK
Content-Disposition: attachment; filename=notes.txt
Content-Length: 19
Content-Type: text/plain

Remember the milk.
```

Register a second account with another jar (`-b other.txt -c other.txt`) and ask for the same document: the answer is `404`. Stop the server with Ctrl+C.

## 10. Tests

The tests replace both disks with empty temporary ones, so they never touch `storage/app`. `gtest.FakeStorage(app, "public")` swaps the disk inside the application: the controllers, the image pipeline's `Store` and the model hook all write to the fake, and the test checks it with `AssertExists`, `AssertMissing` and `AssertCount`.

Uploads are `*gtest.File` values in the form data, which makes the request multipart. `gtest.FakeFile` holds the bytes you give it and `gtest.FakeFileSized` holds that many kilobytes of zeros. The avatar must decode as an image, so the tests build a real PNG with the standard library. Create `tests/feature/uploads_test.go`:

<!-- tutorial-file tests/feature/uploads_test.go -->
```go ignore
package feature

import (
	"bytes"
	stdimage "image"
	"image/color"
	"image/png"
	"strconv"
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata"
	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/locker/app/models"
	"example.com/locker/database/factories"
)

// fakePNG returns an upload holding a real PNG image of w by h pixels.
func fakePNG(t *testing.T, name string, w, h int) *gtest.File {
	t.Helper()
	img := stdimage.NewRGBA(stdimage.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return gtest.FakeFile(name, buf.Bytes())
}

// avatarPath returns the avatar path saved for the user.
func avatarPath(t *testing.T, app *gtest.App, id int64) string {
	t.Helper()
	u, _ := findUser(t, app, id)
	if u.AvatarPath == nil {
		t.Fatal("the user has no avatar")
	}
	return *u.AvatarPath
}

func TestAnAvatarIsResizedAndStoredOnThePublicDisk(t *testing.T) {
	app, user := newProfileApp(t)
	public := gtest.FakeStorage(app, "public")

	app.ActingAs(user).Post("/profile/avatar", map[string]any{
		"avatar": fakePNG(t, "me.png", 400, 300),
	}).AssertSessionHasNoErrors().AssertRedirect("/profile")

	path := avatarPath(t, app, user.ID)
	public.AssertExists(t, path)
	public.AssertCount(t, "avatars", 1)

	stored, err := public.Get(app.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	img, format, err := stdimage.Decode(bytes.NewReader(stored))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); format != "jpeg" || b.Dx() != 256 || b.Dy() != 256 {
		t.Errorf("stored a %s of %dx%d, want a 256x256 jpeg", format, b.Dx(), b.Dy())
	}

	app.ActingAs(user).Get("/profile").AssertOk().AssertSee(path)
}

func TestANewAvatarReplacesTheOldFile(t *testing.T) {
	app, user := newProfileApp(t)
	public := gtest.FakeStorage(app, "public")

	app.ActingAs(user).Post("/profile/avatar", map[string]any{"avatar": fakePNG(t, "one.png", 200, 200)})
	first := avatarPath(t, app, user.ID)

	app.ActingAs(user).Post("/profile/avatar", map[string]any{"avatar": fakePNG(t, "two.png", 200, 200)})
	second := avatarPath(t, app, user.ID)

	if first == second {
		t.Fatal("the second avatar was stored under the name of the first")
	}
	public.AssertMissing(t, first)
	public.AssertExists(t, second)
	public.AssertCount(t, "avatars", 1)
}

func TestTheAvatarMustBeAnImageOfTheRightSize(t *testing.T) {
	app, user := newProfileApp(t)
	public := gtest.FakeStorage(app, "public")

	cases := map[string]struct {
		file    *gtest.File
		message string
	}{
		"not an image": {
			gtest.FakeFile("notes.png", []byte("just some text")),
			"The avatar field must be an image.",
		},
		"too small": {
			fakePNG(t, "tiny.png", 50, 50),
			"The avatar field has invalid image dimensions.",
		},
		"too heavy": {
			gtest.FakeFileSized("huge.png", 3*1024, "image/png"),
			"The avatar field must not be greater than 2000 kilobytes.",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			app.ActingAs(user).Post("/profile/avatar", map[string]any{"avatar": tc.file}).
				AssertSessionHasErrorsIn("updateAvatar", map[string]string{"avatar": tc.message})
		})
	}
	public.AssertDirectoryEmpty(t, "avatars")
}

func TestTheAvatarCanBeRemoved(t *testing.T) {
	app, user := newProfileApp(t)
	public := gtest.FakeStorage(app, "public")

	app.ActingAs(user).Post("/profile/avatar", map[string]any{"avatar": fakePNG(t, "me.png", 200, 200)})
	path := avatarPath(t, app, user.ID)

	app.ActingAs(user).Delete("/profile/avatar", nil).AssertRedirect("/profile")

	public.AssertMissing(t, path)
	app.AssertDatabaseHas("users", map[string]any{"id": user.ID, "avatar_path": nil})
}

func TestADocumentIsStoredOnThePrivateDisk(t *testing.T) {
	app, user := newProfileApp(t)
	private := gtest.FakeStorage(app, "local")

	app.ActingAs(user).Post("/documents", map[string]any{
		"document": gtest.FakeFile("notes.txt", []byte("Remember the milk.\n")),
	}).AssertSessionHasNoErrors().AssertRedirect("/documents")

	doc, err := strata.Query[*models.Document](app.Context()).Where(models.DocumentColUserID, user.ID).FirstOrFail(app.Context())
	if err != nil {
		t.Fatal(err)
	}
	if doc.Name != "notes.txt" {
		t.Errorf("name = %q, want notes.txt", doc.Name)
	}
	private.AssertExists(t, doc.Path, "Remember the milk.\n")
	private.AssertCount(t, user.DocumentsDir(), 1)

	app.ActingAs(user).Get("/documents").AssertOk().AssertSee("notes.txt")
}

func TestOnlyAllowedDocumentsAreAccepted(t *testing.T) {
	app, user := newProfileApp(t)
	private := gtest.FakeStorage(app, "local")

	app.ActingAs(user).Post("/documents", map[string]any{
		"document": fakePNG(t, "photo.png", 10, 10),
	}).AssertSessionHasErrors(map[string]string{
		"document": "The document field must be a file of type: pdf, txt.",
	})

	app.ActingAs(user).Post("/documents", map[string]any{
		"document": gtest.FakeFileSized("big.txt", 11*1024, "text/plain"),
	}).AssertSessionHasErrors(map[string]string{
		"document": "The document field must not be greater than 10000 kilobytes.",
	})

	private.AssertEmpty(t)
	app.AssertDatabaseCount("documents", 0)
}

func TestARequestOverTheBodyLimitIsRefused(t *testing.T) {
	app, user := newProfileApp(t)
	gtest.FakeStorage(app, "local")

	app.ActingAs(user).Post("/documents", map[string]any{
		"document": gtest.FakeFileSized("huge.pdf", 13*1024, "application/pdf"),
	}).AssertStatus(413)
}

func TestTheOwnerDownloadsADocument(t *testing.T) {
	app, user := newProfileApp(t)
	gtest.FakeStorage(app, "local")

	app.ActingAs(user).Post("/documents", map[string]any{
		"document": gtest.FakeFile("notes.txt", []byte("Remember the milk.\n")),
	})
	doc, err := strata.Query[*models.Document](app.Context()).FirstOrFail(app.Context())
	if err != nil {
		t.Fatal(err)
	}

	app.ActingAs(user).Get(documentURL(doc)).
		AssertOk().
		AssertDownload("notes.txt").
		AssertContent("Remember the milk.\n")
}

func TestAnotherUserCannotDownloadOrDeleteADocument(t *testing.T) {
	app, owner := newProfileApp(t)
	private := gtest.FakeStorage(app, "local")
	other, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}

	app.ActingAs(owner).Post("/documents", map[string]any{
		"document": gtest.FakeFile("secret.txt", []byte("for my eyes only")),
	})
	doc, err := strata.Query[*models.Document](app.Context()).FirstOrFail(app.Context())
	if err != nil {
		t.Fatal(err)
	}

	app.ActingAs(other).Get(documentURL(doc)).AssertNotFound()
	app.ActingAs(other).Delete(documentURL(doc), nil).AssertNotFound()

	private.AssertExists(t, doc.Path)
	app.AssertDatabaseHas("documents", map[string]any{"id": doc.ID})
}

func TestDeletingTheAccountDeletesTheFiles(t *testing.T) {
	app, user := newProfileApp(t)
	public := gtest.FakeStorage(app, "public")
	private := gtest.FakeStorage(app, "local")

	app.ActingAs(user).Post("/profile/avatar", map[string]any{"avatar": fakePNG(t, "me.png", 200, 200)})
	app.ActingAs(user).Post("/documents", map[string]any{"document": gtest.FakeFile("a.txt", []byte("a"))})
	app.ActingAs(user).Post("/documents", map[string]any{"document": gtest.FakeFile("b.txt", []byte("b"))})
	private.AssertCount(t, user.DocumentsDir(), 2)

	app.ActingAs(user).Delete("/profile", map[string]any{"password": "password"}).
		AssertSessionHasNoErrors().
		AssertRedirect("/")

	public.AssertDirectoryEmpty(t, "avatars")
	private.AssertMissing(t, user.DocumentsDir())
	app.AssertDatabaseCount("documents", 0)
}

func documentURL(doc *models.Document) string {
	return "/documents/" + strconv.FormatInt(doc.ID, 10)
}
```

`newProfileApp` and `findUser` come from the starter's `tests/feature/profile_test.go`, in the same package. Each test asks the database for the saved path instead of reading `user.AvatarPath`: `ActingAs(user)` signs in that very value, so the controller changes it in place.

<!-- tutorial-step -->
```sh
go test ./...
```

- The avatar test decodes the stored file and checks that it is a 256 by 256 JPEG, so a change to the image steps is caught.
- The validation tests check the message of each rule, not only that something failed: "too heavy" also fails the `image` rule, and only its message shows that `max` ran.
- `TestARequestOverTheBodyLimitIsRefused` sends 13 MB: the middleware answers 413 before the handler runs.
- `TestAnotherUserCannotDownloadOrDeleteADocument` is the test that keeps the documents private. It fails if `ownDocument` stops filtering by user.
- `TestDeletingTheAccountDeletesTheFiles` fails if the `Deleted` hook is removed.

## Where next

- [File storage](../deeper/filesystem.md): S3 and the other drivers, streams, visibility and temporary URLs.
- [Images](../deeper/images.md): every operation, output formats and the libvips driver.
- [Validation](../basics/validation.md): the rules and their messages.
- [Model events](../strata/events.md): hooks, listeners and observers.
- [Mocking](../testing/mocking.md#storage) and [HTTP tests](../testing/http.md#file-uploads): the fakes and assertions used above.
- [Queues](../deeper/queues.md): move slow image work out of the request.
