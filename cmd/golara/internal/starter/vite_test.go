package starter

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Docker does not report file changes in a folder shared from Windows, so
// the dev server polls in "golara dock", which sets VITE_HOST.
func TestTheDevServerPollsInDock(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	src, err := os.ReadFile(filepath.Join("skeleton", "auth", "vite", "vite.golara.js"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plugin.mjs"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, host, config, want string }{
		{"outside dock", "", "{}", "undefined"},
		{"in dock", "0.0.0.0", "{}", "true"},
		{"the application decides", "0.0.0.0", "{ server: { watch: { usePolling: false } } }", "false"},
	} {
		script := `import golara from './plugin.mjs';
const { server } = golara({ input: [] }).config(` + tt.config + `, { command: 'serve' });
console.log(String(server.watch?.usePolling));`
		cmd := exec.Command(node, "--input-type=module", "-e", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "VITE_HOST="+tt.host)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", tt.name, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != tt.want {
			t.Errorf("%s: usePolling = %s, want %s", tt.name, got, tt.want)
		}
	}
}
