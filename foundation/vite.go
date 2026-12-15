package foundation

import (
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/vite"
)

// Vite returns the application's Vite, which the @vite view directive
// uses: it reads the build manifest and the dev server's hot file from
// the public directory (see PublicPath) and prefixes built assets with
// app.asset_url. In production the hot file is not looked for.
//
// A provider that needs other options builds its own with vite.New and
// installs it with vite.SetDefault.
func (a *App) Vite() *vite.Vite { return a.vite }

// registerVite builds the application's Vite and makes it the package
// default. The manifest is read on first use. When a test installed a
// fake (vite.Fake) before booting the application, the application keeps
// the fake as its Vite.
func (a *App) registerVite() {
	if cur := vite.Default(); cur.IsFake() {
		a.vite = cur
	} else {
		a.vite = vite.New(vite.Config{
			PublicPath: a.PublicPath(),
			AssetURL:   config.Get(a.config, "app.asset_url", ""),
			NoHotFile:  a.envName == "production",
		})
		vite.SetDefault(a.vite)
	}
	container.Instance(a.container, a.vite)
}
