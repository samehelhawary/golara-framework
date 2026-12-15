package starter

import (
	"fmt"
	"regexp"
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
}

// Stacks are the authentication stacks, the default first.
var Stacks = []Stack{
	{Name: "katana", Description: "Katana views with Tailwind and Alpine", Layers: []string{"web", "katana"}, Node: true, Dark: true},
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

// renderStack renders the layers of a stack, without the dark mode
// classes unless d.Dark.
func renderStack(s Stack, d data) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, l := range s.Layers {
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

// nodeIgnores are the .gitignore lines of a stack with frontend assets.
var nodeIgnores = []string{"/node_modules", "/public/build", "/public/hot"}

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
