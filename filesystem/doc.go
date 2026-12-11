// Package filesystem provides disks: the source framework's Filesystem
// component (Storage, FilesystemManager, FilesystemAdapter).
//
// A Disk is the small contract a driver implements, streaming first: Put
// takes an io.Reader and List is a lazy iterator. The core drivers are
// local (sandboxed by os.Root, atomic writes), memory, scoped (a path
// prefix), read-only and read-through; s3, ftp and sftp live in contrib
// modules and register with Manager.Extend.
//
//	disk, err := app.Storage().Disk("public")
//	err = disk.PutString(ctx, "notes/a.txt", "hello")
//	path, err := disk.PutFile(c, "avatars", upload)   // a hashed name
//	url, err := disk.URL(path)
//	return disk.Download(c, path, "avatar.png", nil)
//
// Manager.Disk returns an *Adapter: the configured disk with the
// convenience API of the source's FilesystemAdapter (json, append,
// files, url, temporaryUrl, response, the test assertions...). Drivers
// may implement the optional URLProvider, TemporaryURLProvider,
// TemporaryUploadURLProvider and Checksummer interfaces, which the
// Adapter uses when present, as the source does with method_exists.
//
// A local disk with "serve" gets GET and PUT routes (named
// "storage.<disk>" and "storage.<disk>.upload") that serve and receive
// files through signed temporary URLs; the application registers them.
//
// Manager.Fake replaces a disk with an empty local one for tests, as
// Storage::fake does. Package disktest has the contract tests every
// driver should pass.
//
// Errors are always returned: the source's "throw" and "report" keys
// have no effect, and a missing file is an error wrapping fs.ErrNotExist.
package filesystem
