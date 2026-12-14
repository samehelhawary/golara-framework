#!/bin/sh
# Adds the bench routes and the optional security middleware to the new
# application, then builds it.
set -eu
# /hello and /api/posts outside the middleware groups (global middleware
# only), as in the other stacks.
sed -i 's#^\(\s*\)r.Group(routes.Web#\1routes.Bench(r)\n\1r.Group(routes.Web#' bootstrap/app.go
grep -q 'routes.Bench(r)' bootstrap/app.go
# BENCH_MIDDLEWARE=1 at run time turns on the security headers and
# request ID middleware.
sed -i \
  -e 's|^\t\t\t//$|\t\t\tif os.Getenv("BENCH_MIDDLEWARE") != "" {\n\t\t\t\tm.Prepend(middleware.RequestID(middleware.RequestIDOptions{}))\n\t\t\t\tm.Append(middleware.SecurityHeaders(middleware.DefaultSecurityHeaders()))\n\t\t\t}|' \
  -e 's|^\t"github.com/samehelhawary/golara-framework/foundation"$|\t"github.com/samehelhawary/golara-framework/foundation"\n\t"github.com/samehelhawary/golara-framework/http/middleware"|' \
  bootstrap/app.go
grep -q 'BENCH_MIDDLEWARE' bootstrap/app.go
golara gen models app/models
golara gen views
CGO_ENABLED=0 go build -trimpath -o /out/server ./cmd/app
