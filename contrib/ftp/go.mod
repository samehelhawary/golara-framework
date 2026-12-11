module github.com/samehelhawary/golara-framework/contrib/ftp

go 1.27

// Develop against the framework in this repository. Release tags pin a real version.
replace github.com/samehelhawary/golara-framework => ../..

require (
	github.com/jlaffaye/ftp v0.2.4
	github.com/samehelhawary/golara-framework v0.0.0-00010101000000-000000000000
)

require (
	github.com/google/uuid v1.6.0 // indirect
	github.com/oklog/ulid/v2 v2.1.2 // indirect
	github.com/yuin/goldmark v1.8.7 // indirect
	golang.org/x/text v0.45.0 // indirect
)
