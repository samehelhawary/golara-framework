# File storage

The `filesystem` package gives every storage backend the same API: the local disk, S3, FTP and SFTP. Code written against a disk works unchanged when the disk moves to the cloud.

## Configuration

The `filesystems` section defines the disks. The defaults are:

| Disk | Driver | Root |
|---|---|---|
| `local` | `local` | `storage/app/private` |
| `public` | `local` | `storage/app/public`, served at `/storage` |
| `s3` | `s3` | The `AWS_*` variables |

`FILESYSTEM_DISK` selects the default disk (`local`). The S3, FTP and SFTP drivers are separate modules; register the ones you use at boot:

```go ignore
import "github.com/samehelhawary/golara-framework/contrib/aws/s3"

b.Booting(func(app *foundation.App) error {
	s3.Register(app.Storage())
	return nil
})
```

### The public disk

Files on the `public` disk are meant to be reachable from the web. Link `public/storage` to `storage/app/public`:

```sh
go run ./cmd/app storage:link
```

That link is for a web server or reverse proxy in front of the application: the Go server does not serve `public/` itself ([Static files](../getting-started/serving.md#static-files)). To have the application serve the public disk, turn `serve` on for it. Its route then answers `/storage/{path}` without a signature, because the disk's visibility is public. In a fresh application that path belongs to the private `local` disk, whose `serve` is on for [temporary URLs](#downloads-and-temporary-urls), so give one of the two another `url`, or turn `serve` off on `local`:

```go ignore
	if err := r.Set("filesystems.disks.public.serve", true); err != nil {
		return err
	}
	return r.Set("filesystems.disks.local.serve", false)
```

The [file uploads tutorial](../tutorials/file-uploads.md) does this.

## Using disks

`app.Storage()` returns the manager; `Disk()` returns the default disk, `Disk("public")` a named one.

```go
func storageExamples(ctx context.Context, app *foundation.App) error {
	disk, err := app.Storage().Disk("public")
	if err != nil {
		return err
	}

	if err := disk.PutString(ctx, "notes/hello.txt", "Hello"); err != nil {
		return err
	}
	content, err := disk.GetString(ctx, "notes/hello.txt")
	if err != nil {
		return err
	}
	exists, err := disk.FileExists(ctx, "notes/hello.txt")
	if err != nil {
		return err
	}
	if err := disk.Append(ctx, "notes/hello.txt", "World"); err != nil {
		return err
	}
	if err := disk.Copy(ctx, "notes/hello.txt", "notes/copy.txt"); err != nil {
		return err
	}
	if err := disk.Move(ctx, "notes/copy.txt", "archive/copy.txt"); err != nil {
		return err
	}
	if err := disk.Delete(ctx, "archive/copy.txt"); err != nil {
		return err
	}
	files, err := disk.Files(ctx, "notes")
	if err != nil {
		return err
	}
	url, err := disk.URL("notes/hello.txt") // https://example.com/storage/notes/hello.txt
	if err != nil {
		return err
	}
	log.Info(ctx, "stored", "content", content, "exists", exists, "files", files, "url", url)
	return nil
}
```

Other methods: `Get` and `PutBytes` for bytes, `ReadStream` and `Put` for `io.Reader` streams, `JSON` (decode a file), `Size`, `LastModified`, `MimeType`, `Checksum`, `AllFiles`, `Directories`, `MakeDirectory`, `DeleteDirectory`, `Visibility` and `SetVisibility`. A missing file is an error wrapping `fs.ErrNotExist`.

### Uploaded files

```go
func avatar(c *http.Ctx) error {
	file, err := c.FormFile("avatar")
	if err != nil {
		return err
	}
	disk, err := app.Storage().Disk("public")
	if err != nil {
		return err
	}
	path, err := disk.PutFile(c, "avatars", file)          // a unique hashed name
	if err != nil {
		return err
	}
	named, err := disk.PutFileAs(c, "avatars", file, "1.jpg") // a name you choose
	if err != nil {
		return err
	}
	return c.JSON(201, map[string]string{"path": path, "named": named})
}
```

Validate uploads first with the `file`, `image`, `mimes` and `max` rules ([Validation](../basics/validation.md)).

### Downloads and temporary URLs

```go
func download(c *http.Ctx) error {
	disk, err := app.Storage().Disk()
	if err != nil {
		return err
	}
	return disk.Download(c, "invoices/42.pdf", "invoice.pdf", nil)
}
```

`disk.Serve(c, path, name, headers)` shows the file inline. `TemporaryURL(ctx, path, expires)` gives a link that expires; for local disks with `serve: true`, the application serves it through a signed route.

## Testing

`app.Storage().Fake("public")` replaces a disk with a temporary one; the returned disk has `AssertExists`, `AssertMissing` and `AssertCount`. See [Mocking](../testing/mocking.md#storage).

API reference: [`filesystem`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/filesystem).
