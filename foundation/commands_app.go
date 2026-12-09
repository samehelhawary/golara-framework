package foundation

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support/arr"
)

// confirmToProceed is the source framework's ConfirmableTrait: in production
// it asks for confirmation unless --force is given. Without interaction the
// answer is the default, no.
func confirmToProceed(app *App, io *console.IO) (bool, error) {
	if !app.IsProduction() || io.OptionBool("force") {
		return true, nil
	}
	io.Components().Alert("Application In Production")
	ok, err := io.Confirm("Are you sure you want to run this command?", false)
	if err != nil {
		return false, err
	}
	if !ok {
		io.Components().Warn("Command cancelled.")
	}
	return ok, nil
}

type keyGenerateCommand struct{ app *App }

func (*keyGenerateCommand) Signature() string {
	return `key:generate
		{--show : Display a new key instead of modifying files}
		{--force : Force the operation to run when in production}`
}

func (*keyGenerateCommand) Description() string { return "Set the application key" }

// GenerateKey returns a new application key: "base64:" and 32 random bytes,
// the format of the source framework's key:generate for AES-256.
func GenerateKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read never returns an error
	return "base64:" + base64.StdEncoding.EncodeToString(b)
}

func (c *keyGenerateCommand) Handle(_ context.Context, io *console.IO) error {
	key := GenerateKey()
	if io.OptionBool("show") {
		io.Line("<comment>" + key + "</comment>")
		return nil
	}

	current := config.Get[string](c.app.config, "app.key")
	if current != "" {
		ok, err := confirmToProceed(c.app, io)
		if err != nil || !ok {
			return err
		}
	}

	path := c.app.EnvironmentFilePath()
	input, err := os.ReadFile(path)
	if err != nil && !stderrors.Is(err, os.ErrNotExist) {
		return err
	}
	pattern := regexp.MustCompile(`(?m)^APP_KEY=` + regexp.QuoteMeta(current) + `$`)
	if !pattern.Match(input) {
		if _, fromProcess := os.LookupEnv("APP_KEY"); fromProcess && current != "" {
			return console.Fail("Unable to set application key. APP_KEY is already present in the environment.")
		}
		return console.Fail("Unable to set application key. No APP_KEY variable was found in the .env file.")
	}
	replaced := pattern.ReplaceAllLiteral(input, []byte("APP_KEY="+key))
	if err := os.WriteFile(path, replaced, 0o644); err != nil {
		return err
	}
	// The configuration is frozen after boot, so the new key takes effect
	// the next time the application starts.
	io.Components().Info("Application key set successfully.")
	return nil
}

type storageLinkCommand struct{ app *App }

func (*storageLinkCommand) Signature() string {
	return `storage:link
		{--relative : Create the symbolic link using relative paths}
		{--force : Recreate existing symbolic links}`
}

func (*storageLinkCommand) Description() string {
	return "Create the symbolic links configured for the application"
}

// links returns filesystems.links, or public/storage -> storage/app/public.
func (c *storageLinkCommand) links() [][2]string {
	if m, ok := c.app.config.Get("filesystems.links").(map[string]any); ok && len(m) > 0 {
		out := make([][2]string, 0, len(m))
		for link, target := range m {
			if t, ok := target.(string); ok {
				out = append(out, [2]string{link, t})
			}
		}
		slices.SortFunc(out, func(a, b [2]string) int { return strings.Compare(a[0], b[0]) })
		return out
	}
	return [][2]string{{c.app.PublicPath("storage"), c.app.StoragePath("app", "public")}}
}

func (c *storageLinkCommand) Handle(_ context.Context, io *console.IO) error {
	relative, force := io.OptionBool("relative"), io.OptionBool("force")
	failed := false
	for _, l := range c.links() {
		link, target := l[0], l[1]
		if fi, err := os.Lstat(link); err == nil {
			isLink := fi.Mode()&os.ModeSymlink != 0
			if !isLink || !force {
				io.Components().Error(fmt.Sprintf("The [%s] link already exists.", link))
				continue
			}
			if err := os.Remove(link); err != nil {
				return err
			}
		}
		dest := target
		if relative {
			rel, err := filepath.Rel(filepath.Dir(link), target)
			if err != nil {
				return err
			}
			dest = rel
		}
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(dest, link); err != nil {
			failed = true
			msg := fmt.Sprintf("Unable to create the [%s] link: %v.", link, err)
			if runtime.GOOS == "windows" {
				msg += " On Windows, creating symbolic links needs Developer Mode or an elevated prompt."
			}
			io.Components().Error(msg)
			continue
		}
		io.Components().Info(fmt.Sprintf("The [%s] link has been connected to [%s].", link, target))
	}
	if failed {
		return console.Exit(1)
	}
	return nil
}

type configShowCommand struct{ app *App }

func (*configShowCommand) Signature() string {
	return "config:show {config : The configuration file or key to show}"
}

func (*configShowCommand) Description() string {
	return "Display all of the values for a given configuration file or key"
}

func (c *configShowCommand) Handle(_ context.Context, io *console.IO) error {
	name := io.Argument("config")
	data, ok := c.lookup(name)
	if !ok {
		return console.Fail("Configuration file or key <comment>%s</comment> does not exist.", name)
	}

	comps := io.Components()
	title := "<fg=green;options=bold>" + name + "</>"
	io.NewLine()
	if !isContainer(data) {
		comps.TwoColumnDetail(title, formatConfigValue(data))
		io.NewLine()
		return nil
	}
	comps.TwoColumnDetail(title, "")
	flat := arr.Dot(data)
	keys := make([]string, 0, len(flat))
	for k := range flat {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		comps.TwoColumnDetail(formatConfigKey(k), formatConfigValue(flat[k]))
	}
	io.NewLine()
	return nil
}

// lookup finds name as a dot path, or as a typed section registered with
// config.Register, which is shown through its JSON form.
func (c *configShowCommand) lookup(name string) (any, bool) {
	r := c.app.config
	if v, ok := r.Lookup(name); ok {
		return v, true
	}
	if sec, ok := r.Section(name); ok {
		raw, err := json.Marshal(sec)
		if err != nil {
			return fmt.Sprintf("%T", sec), true
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return string(raw), true
		}
		return v, true
	}
	return nil, false
}

func isContainer(v any) bool {
	switch v.(type) {
	case map[string]any, []any:
		return true
	}
	return false
}

// formatConfigKey is the source's formatKey: "a.b.c" becomes
// "<fg=gray>a ⇁ b ⇁</> c".
func formatConfigKey(key string) string {
	i := strings.LastIndexByte(key, '.')
	if i < 0 {
		return key
	}
	return "<fg=gray>" + strings.ReplaceAll(key[:i], ".", " ⇁ ") + " ⇁</> " + key[i+1:]
}

const valueStyle = "<fg=yellow;options=bold>"

// formatConfigValue is the source's formatValue.
func formatConfigValue(v any) string {
	switch t := v.(type) {
	case nil:
		return valueStyle + "null</>"
	case bool:
		return valueStyle + strconv.FormatBool(t) + "</>"
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return valueStyle + fmt.Sprint(t) + "</>"
	case float32:
		return valueStyle + strconv.FormatFloat(float64(t), 'f', -1, 32) + "</>"
	case float64:
		return valueStyle + strconv.FormatFloat(t, 'f', -1, 64) + "</>"
	case string:
		return console.Escape(t)
	case map[string]any, []any:
		return "[]"
	default:
		return fmt.Sprintf("%T", t)
	}
}

type envCommand struct{ app *App }

func (*envCommand) Signature() string   { return "env" }
func (*envCommand) Description() string { return "Display the current framework environment" }

func (c *envCommand) Handle(_ context.Context, io *console.IO) error {
	io.Components().Info(fmt.Sprintf("The application environment is [%s].", c.app.Environment()))
	return nil
}
