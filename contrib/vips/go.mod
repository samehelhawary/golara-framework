module github.com/samehelhawary/golara-framework/contrib/vips

go 1.27

// Develop against the framework in this repository. Release tags pin a real version.
replace github.com/samehelhawary/golara-framework => ../..

require (
	github.com/davidbyttow/govips/v2 v2.20.0
	github.com/samehelhawary/golara-framework v0.0.0-00010101000000-000000000000
	golang.org/x/image v0.49.0
)

require (
	github.com/disintegration/imaging v1.6.2 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/oklog/ulid/v2 v2.1.2 // indirect
	github.com/yuin/goldmark v1.8.7 // indirect
	golang.org/x/net v0.55.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)
