package starter

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Stack is one way to build the authentication scaffolding: the source
// framework's starter kit offers the same choice.
type Stack struct {
	// Name is the stack's name on the command line.
	Name string
	// Description is shown when the stack is asked for.
	Description string
	// Layers are the skeleton layers, under skeleton/auth, it adds.
	Layers []string
	// Node marks a stack with frontend assets that npm installs and
	// Vite builds.
	Node bool
	// Dark marks a stack whose templates carry dark mode classes.
	Dark bool
	// API marks the stack of API-only applications: token
	// authentication, no views. The other stacks need the web stack.
	API bool
	// Bridge marks a single-page application stack: its pages are
	// frontend components that the controllers render with Golara
	// Bridge instead of Katana views.
	Bridge bool
	// SocialLayer is the layer, under skeleton/auth, of the stack's
	// sign-in buttons for other services (Options.Social), when it has
	// its own; the auth/social layer is added in any case.
	SocialLayer string
}

// Stacks are the authentication stacks, the default first.
var Stacks = []Stack{
	{Name: "katana", Description: "Katana views with Tailwind and Alpine", Layers: []string{"web", "vite", "katana"}, Node: true, Dark: true, SocialLayer: "social-katana"},
	{Name: "react", Description: "React with Golara Bridge", Layers: []string{"web", "vite", "bridge", "react"}, Node: true, Dark: true, Bridge: true, SocialLayer: "social-react"},
	{Name: "vue", Description: "Vue with Golara Bridge", Layers: []string{"web", "vite", "bridge", "vue"}, Node: true, Dark: true, Bridge: true, SocialLayer: "social-vue"},
	{Name: "svelte", Description: "Svelte with Golara Bridge", Layers: []string{"web", "vite", "bridge", "svelte"}, Node: true, Dark: true, Bridge: true, SocialLayer: "social-svelte"},
	{Name: "api", Description: "JSON API with tokens, for an SPA or a mobile app", Layers: []string{"api"}, API: true},
	{Name: "plain", Description: "Katana views with plain CSS, no Node needed", Layers: []string{"web", "plain"}},
}

// DefaultStack is the stack of "golara new --auth" without a name.
const DefaultStack = "katana"

// LookupStack returns the stack called name.
func LookupStack(name string) (Stack, error) {
	for _, s := range Stacks {
		if s.Name == name {
			return s, nil
		}
	}
	return Stack{}, fmt.Errorf("starter: unknown stack %q; choose one of %s", name, strings.Join(StackNames(), ", "))
}

// StackNames returns the names of Stacks.
func StackNames() []string {
	names := make([]string, len(Stacks))
	for i, s := range Stacks {
		names[i] = s.Name
	}
	return names
}

// darkClassRe matches a dark mode class and the space before it.
var darkClassRe = regexp.MustCompile(`[ \t]*\bdark:[^\s"'<>]+`)

// stripDark removes the dark mode classes from a template, as the
// source framework's starter kit does without its dark option.
func stripDark(b []byte) []byte {
	return darkClassRe.ReplaceAll(b, nil)
}

// renderStack renders the layers of a stack, and its social sign-in
// layers when d.Social, without the dark mode classes unless d.Dark.
func renderStack(s Stack, d data) (map[string][]byte, error) {
	d.Stack, d.Node, d.Bridge = s.Name, s.Node, s.Bridge
	d.Social = d.Social && !s.API
	layers := s.Layers
	if d.Social {
		layers = append(slices.Clone(layers), "social")
		if s.SocialLayer != "" {
			layers = append(layers, s.SocialLayer)
		}
	}
	files := map[string][]byte{}
	for _, l := range layers {
		layer := map[string][]byte{}
		if err := render("auth/"+l, d, layer); err != nil {
			return nil, err
		}
		for name, b := range layer {
			if s.Dark && !d.Dark && !strings.HasSuffix(name, ".go") {
				b = stripDark(b)
			}
			files[name] = b
		}
	}
	return files, nil
}

// nodeIgnores are the .gitignore lines of a stack with frontend assets:
// the packages, what npm run build and npm run dev write, and the
// server-side rendering bundle, which a Katana application writes too
// once it has Golara Bridge pages.
var nodeIgnores = []string{"/node_modules", "/public/build", "/public/hot", "/bootstrap/ssr"}

// bridgeEnv are the .env lines of a Golara Bridge stack: the
// application name the pages' titles end with, and server-side
// rendering, off until the server runs ("golara bridge:start-ssr").
var bridgeEnv = []string{`VITE_APP_NAME="${APP_NAME}"`, "BRIDGE_SSR_ENABLED=false"}

// addLines appends the lines that text does not have yet.
func addLines(text []byte, lines []string) []byte {
	have := map[string]bool{}
	for _, l := range strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n") {
		have[strings.TrimSpace(l)] = true
	}
	out := string(text)
	for _, l := range lines {
		if have[l] {
			continue
		}
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += l + "\n"
	}
	return []byte(out)
}

// APIStack is the stack of API-only applications.
const APIStack = "api"

// tokensModule is the module of API tokens, which the api stack uses.
const tokensModule = FrameworkModule + "/contrib/apitokens"

var (
	requireFrameworkRe = regexp.MustCompile(`(?m)^require\s+` + regexp.QuoteMeta(FrameworkModule) + `\s+(\S+)|^\s+` + regexp.QuoteMeta(FrameworkModule) + `\s+(v\S+)`)
	replaceFrameworkRe = regexp.MustCompile(`(?m)^replace\s+` + regexp.QuoteMeta(FrameworkModule) + `\s+=>\s+(\S+)\s*$|^\s+` + regexp.QuoteMeta(FrameworkModule) + `\s+=>\s+(\S+)\s*$`)
)

// socialModule is the module of social sign-in (Options.Social).
const socialModule = FrameworkModule + "/contrib/social"

// addTokensModule makes go.mod require the API tokens module.
func addTokensModule(mod []byte) []byte { return addContribModule(mod, tokensModule) }

// addSocialModule makes go.mod require the social sign-in module.
func addSocialModule(mod []byte) []byte { return addContribModule(mod, socialModule) }

// addContribModule makes go.mod require a contrib module at the
// framework's version, and replace it with the checkout's copy when the
// framework is replaced by a local directory. go.mod is returned as it
// is when it already requires the module.
func addContribModule(mod []byte, module string) []byte {
	text := string(mod)
	if strings.Contains(text, module+" ") {
		return mod
	}
	version := "v0.0.0"
	if m := requireFrameworkRe.FindStringSubmatch(text); m != nil {
		version = m[1] + m[2]
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += "\nrequire " + module + " " + version + "\n"
	if m := replaceFrameworkRe.FindStringSubmatch(text); m != nil {
		// A directory: a module replacement has a version after it.
		dir := m[1] + m[2]
		text += "\nreplace " + module + " => " + strings.TrimRight(dir, "/") + strings.TrimPrefix(module, FrameworkModule) + "\n"
	}
	return []byte(text)
}

// frontendEnv is the .env line of the api stack: the address of the
// frontend the mails link to.
const frontendEnv = "FRONTEND_URL=http://localhost:3000"

// socialEnv are the .env lines of social sign-in: the credentials of
// the services, empty until the developer registers the application
// with them. A service without a client id has no button.
var socialEnv = []string{
	"GITHUB_CLIENT_ID=", "GITHUB_CLIENT_SECRET=",
	"GOOGLE_CLIENT_ID=", "GOOGLE_CLIENT_SECRET=",
}

// addEnvLines appends the lines, KEY=value, whose KEY the .env file
// does not set, after a blank line.
func addEnvLines(text []byte, lines []string) []byte {
	var add []string
	for _, line := range lines {
		if !hasEnvKey(text, line) {
			add = append(add, line)
		}
	}
	if len(add) == 0 {
		return text
	}
	out := string(text)
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return []byte(out + "\n" + strings.Join(add, "\n") + "\n")
}

// hasEnvKey reports whether an .env file sets the KEY of line, KEY=value.
func hasEnvKey(text []byte, line string) bool {
	key := line[:strings.Index(line, "=")+1]
	for _, l := range strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), key) {
			return true
		}
	}
	return false
}

// addEnv appends line, KEY=value, to an .env file that does not set KEY.
func addEnv(text []byte, line string) []byte {
	if hasEnvKey(text, line) {
		return text
	}
	out := string(text)
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return []byte(out + "\n" + line + "\n")
}

// agentFiles renders the files for coding agents: AGENTS.md, CLAUDE.md
// and the skills in .agents/skills, for the kind of application d
// describes (an API, Bridge pages or Katana views).
func agentFiles(d data) (map[string][]byte, error) {
	layers := []string{"agents/common"}
	switch {
	case d.API:
		layers = append(layers, "agents/api")
	case d.Bridge:
		layers = append(layers, "agents/bridge")
	default:
		layers = append(layers, "agents/web")
	}
	files := map[string][]byte{}
	for _, l := range layers {
		if err := render(l, d, files); err != nil {
			return nil, err
		}
	}
	return files, nil
}
