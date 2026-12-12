package foundation

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support/omap"
	"github.com/samehelhawary/golara-framework/support/str"
)

// AboutItem is one line of the about command. Value is shown in the console
// and may contain style tags. JSON, when not nil, replaces Value in --json
// output (the equivalent of the source framework's AboutCommand::format
// json callback).
type AboutItem struct {
	Label string
	Value string
	JSON  any
}

type aboutSection struct {
	name  string
	items func() []AboutItem
}

// AddAbout adds lines to a section of the about command, the equivalent of
// the source framework's AboutCommand::add. items is called each time the
// command runs. Sections other than Environment are sorted by label.
func (a *App) AddAbout(section string, items func() []AboutItem) {
	a.aboutMu.Lock()
	a.abouts = append(a.abouts, aboutSection{name: section, items: items})
	a.aboutMu.Unlock()
}

type aboutCommand struct{ app *App }

func (*aboutCommand) Signature() string {
	return `about {--only= : The section to display}
		{--json : Output the information as JSON}`
}

func (*aboutCommand) Description() string {
	return "Display basic information about your application"
}

func (c *aboutCommand) Handle(_ context.Context, io *console.IO) error {
	sections := c.gather()

	if only := io.Option("only"); only != "" {
		var keep []string
		for part := range strings.SplitSeq(only, ",") {
			if part = strings.TrimSpace(part); part != "" {
				keep = append(keep, searchKeyword(part))
			}
		}
		for _, name := range sections.Keys() {
			if !slices.Contains(keep, searchKeyword(name)) {
				sections.Delete(name)
			}
		}
	}

	if io.OptionBool("json") {
		out := omap.New[string, *omap.Map[string, any]](sections.Len())
		for name, items := range sections.All() {
			m := omap.New[string, any](len(items))
			for _, it := range items {
				var v any = console.StripTags(it.Value)
				if it.JSON != nil {
					v = it.JSON
				}
				m.Set(searchKeyword(it.Label), v)
			}
			out.Set(str.Snake(name), m)
		}
		data, err := json.Marshal(out)
		if err != nil {
			return err
		}
		io.Writeln(console.Escape(string(data)))
		return nil
	}

	comps := io.Components()
	for name, items := range sections.All() {
		io.NewLine()
		comps.TwoColumnDetail("  <fg=green;options=bold>"+name+"</>", "")
		for _, it := range items {
			comps.TwoColumnDetail(it.Label, it.Value)
		}
	}
	io.NewLine()
	return nil
}

// searchKeyword is the source's toSearchKeyword: lower case, then snake case.
func searchKeyword(s string) string {
	return str.Snake(strings.ToLower(s))
}

// gather collects the sections in display order: Environment, Cache-like
// sections are not shown (Golara has no configuration or route cache
// files), then Drivers, Storage and the custom sections.
func (c *aboutCommand) gather() *omap.Map[string, []AboutItem] {
	a := c.app
	cfg := a.config
	sections := omap.New[string, []AboutItem](4)
	add := func(section string, items ...AboutItem) {
		cur, _ := sections.Get(section)
		sections.Set(section, append(cur, items...))
	}

	debug := a.IsDebug()
	down := a.IsDownForMaintenance()
	add("Environment",
		AboutItem{Label: "Application Name", Value: config.Get[string](cfg, "app.name")},
		AboutItem{Label: "Golara Version", Value: frameworkVersion()},
		AboutItem{Label: "Go Version", Value: strings.TrimPrefix(runtime.Version(), "go")},
		AboutItem{Label: "Environment", Value: a.Environment()},
		AboutItem{Label: "Debug Mode", Value: enabledStatus(debug), JSON: debug},
		AboutItem{Label: "URL", Value: strings.NewReplacer("http://", "", "https://", "").Replace(config.Get[string](cfg, "app.url"))},
		AboutItem{Label: "Maintenance Mode", Value: enabledStatus(down), JSON: down},
		AboutItem{Label: "Timezone", Value: config.Get[string](cfg, "app.timezone")},
		AboutItem{Label: "Locale", Value: config.Get[string](cfg, "app.locale")},
	)

	var drivers []AboutItem
	for _, d := range []struct{ label, key string }{
		{"Broadcasting", "broadcasting.default"},
		{"Cache", "cache.default"},
		{"Database", "database.default"},
		{"Mail", "mail.default"},
		{"Queue", "queue.default"},
		{"Session", "session.driver"},
	} {
		if v := config.Get[string](cfg, d.key); v != "" {
			drivers = append(drivers, AboutItem{Label: d.label, Value: v})
		}
	}
	if item, ok := logsItem(cfg); ok {
		drivers = append(drivers, item)
	}
	if len(drivers) > 0 {
		add("Drivers", drivers...)
	}

	if links, ok := cfg.Get("filesystems.links").(map[string]any); ok && len(links) > 0 {
		var items []AboutItem
		for link := range links {
			_, err := os.Lstat(link)
			items = append(items, AboutItem{Label: link, Value: linkedStatus(err == nil), JSON: err == nil})
		}
		add("Storage", items...)
	}

	a.aboutMu.Lock()
	custom := slices.Clone(a.abouts)
	a.aboutMu.Unlock()
	for _, s := range custom {
		add(s.name, s.items()...)
	}

	for name, items := range sections.All() {
		if name != "Environment" {
			slices.SortStableFunc(items, func(x, y AboutItem) int { return strings.Compare(x.Label, y.Label) })
		}
	}
	return sections
}

// logsItem describes the default log channel; a stack shows its channels.
func logsItem(cfg *config.Repository) (AboutItem, bool) {
	channel := config.Get[string](cfg, "logging.default")
	if channel == "" {
		return AboutItem{}, false
	}
	if config.Get[string](cfg, "logging.channels."+channel+".driver") == "stack" {
		var names []string
		var list []any
		if chans, ok := cfg.Get("logging.channels." + channel + ".channels").([]any); ok {
			for _, ch := range chans {
				if s, ok := ch.(string); ok {
					names = append(names, s)
					list = append(list, s)
				}
			}
		}
		return AboutItem{
			Label: "Logs",
			Value: "<fg=yellow;options=bold>" + channel + "</> <fg=gray;options=bold>/</> " + strings.Join(names, ", "),
			JSON:  list,
		}, true
	}
	return AboutItem{Label: "Logs", Value: channel}, true
}

func enabledStatus(on bool) string {
	if on {
		return "<fg=yellow;options=bold>ENABLED</>"
	}
	return "OFF"
}

func linkedStatus(on bool) string {
	if on {
		return "<fg=green;options=bold>LINKED</>"
	}
	return "<fg=yellow;options=bold>NOT LINKED</>"
}
