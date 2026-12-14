// Package middleware provides the framework's built-in HTTP middleware.
//
// This file set holds the stateless middleware: trusted proxies and hosts,
// CORS, request size limits, input trimming, precognition, throttling,
// maintenance mode, the request's locale, security headers and request IDs. Each constructor takes its configuration once and
// returns an http.Middleware; nothing is read from global state per
// request.
//
//	cors, err := middleware.HandleCORS(middleware.DefaultCORSOptions())
//	router.Use(cors, middleware.TrimStrings(middleware.TrimOptions{}))
package middleware
