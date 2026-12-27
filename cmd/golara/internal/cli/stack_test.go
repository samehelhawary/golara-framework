package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestChooseStack(t *testing.T) {
	for _, tc := range []struct {
		name        string
		input       string
		interactive bool
		stack       string
		dark        bool
		darkSet     bool
		fallback    string
		want        stackChoice
		wantErr     string
		asked       []string
		api         bool
	}{
		{name: "API app asks nothing", interactive: true, api: true, want: stackChoice{Stack: "api"}},
		{name: "API app without a terminal", api: true, want: stackChoice{Stack: "api"}},
		{name: "named", stack: "plain", want: stackChoice{Stack: "plain"}},
		{name: "named dark", stack: "katana", dark: true, darkSet: true, want: stackChoice{Stack: "katana", Dark: true}},
		{name: "named unknown", stack: "nope", wantErr: "katana"},
		{name: "no terminal", wantErr: "name a stack"},
		{name: "no terminal fallback", stack: askStack, fallback: "katana", want: stackChoice{Stack: "katana"}},
		{name: "default answers", interactive: true, input: "\n\n", want: stackChoice{Stack: "katana"},
			asked: []string{"Which stack", "[0] katana", "dark mode"}},
		{name: "index and yes", interactive: true, input: "0\nyes\n", want: stackChoice{Stack: "katana", Dark: true}},
		{name: "bare name, no dark question", interactive: true, input: "plain\n", want: stackChoice{Stack: "plain"}},
		{name: "invalid then valid", interactive: true, input: "angular\n4\n", want: stackChoice{Stack: "plain"},
			asked: []string{`"angular" is not one of the stacks`}},
		{name: "a Bridge stack", interactive: true, input: "vue\nyes\n", want: stackChoice{Stack: "vue", Dark: true},
			asked: []string{"[2] vue     Vue with Golara Bridge", "dark mode"}},
		{name: "--dark given", interactive: true, input: "katana\n", dark: true, darkSet: true,
			want: stackChoice{Stack: "katana", Dark: true}},
		{name: "--auth alone", interactive: true, stack: askStack, input: "plain\n", want: stackChoice{Stack: "plain"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			offered := stacksFor(false)
			if tc.api {
				offered = stacksFor(true)
			}
			got, err := chooseStack(strings.NewReader(tc.input), &out, tc.interactive, offered, tc.stack, tc.dark, tc.darkSet, tc.fallback)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v\n%s", got, err, tc.want, out.String())
			}
			for _, a := range tc.asked {
				if !strings.Contains(out.String(), a) {
					t.Errorf("output has no %q:\n%s", a, out.String())
				}
			}
			if (!tc.interactive || tc.api) && out.Len() != 0 {
				t.Errorf("asked without a terminal:\n%s", out.String())
			}
		})
	}
}

// TestNullDeviceIsNoTerminal: "golara new app --auth </dev/null" (NUL on
// Windows) takes the default stack instead of asking and failing, because
// the null device, though a character device, is no terminal.
func TestNullDeviceIsNoTerminal(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if isTerminal(null) {
		t.Fatal(os.DevNull + " taken for a terminal")
	}
	var out bytes.Buffer
	c, err := chooseStack(null, &out, isTerminal(null), stacksFor(false), askStack, false, false, "katana")
	if err != nil || c.Stack != "katana" {
		t.Fatalf("got %+v, %v; want the katana stack\n%s", c, err, out.String())
	}
	if out.Len() > 0 {
		t.Errorf("asked anyway:\n%s", out.String())
	}
}
