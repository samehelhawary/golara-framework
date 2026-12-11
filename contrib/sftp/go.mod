module github.com/samehelhawary/golara-framework/contrib/sftp

go 1.27

// Develop against the framework in this repository. Release tags pin a real version.
replace github.com/samehelhawary/golara-framework => ../..

require (
	github.com/pkg/sftp v1.13.13
	github.com/samehelhawary/golara-framework v0.0.0-00010101000000-000000000000
	golang.org/x/crypto v0.61.0
)

require (
	github.com/google/uuid v1.6.0 // indirect
	github.com/kr/fs v0.1.0 // indirect
	github.com/oklog/ulid/v2 v2.1.2 // indirect
	github.com/yuin/goldmark v1.8.7 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)
