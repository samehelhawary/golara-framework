// Package appdefault lets framework packages outside foundation replace the
// default application without foundation exporting a setter. The testing
// package uses it to restore the previous default after a test.
package appdefault

// Set replaces the default application with app, a *foundation.App or nil.
// foundation installs it when it is initialised.
var Set func(app any)
