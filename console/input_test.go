package console

import (
	"errors"
	"maps"
	"slices"
	"testing"
)

func bind(t *testing.T, sig string, argv ...string) *Input {
	t.Helper()
	in, err := MustParse(sig).Bind(argv)
	if err != nil {
		t.Fatalf("Bind(%q): %v", argv, err)
	}
	return in
}

func TestBindArgumentsAndOptions(t *testing.T) {
	// Source: CommandTest::testGettingCommandArgumentsAndOptionsByClass
	const sig = "cmd {name} {other?} {--flag} {--value=} {--d|default=x} {--many=*}"
	in := bind(t, sig, "taylor", "--flag", "--value=1", "-d", "y", "--many=a", "--many", "b")

	if in.Argument("name") != "taylor" || in.Argument("other") != "" {
		t.Errorf("arguments = %v", in.Arguments())
	}
	if !in.OptionBool("flag") || in.Option("flag") != "1" {
		t.Error("flag not set")
	}
	if in.Option("value") != "1" || in.Option("default") != "y" {
		t.Errorf("options = %v", in.Options())
	}
	if !slices.Equal(in.OptionArray("many"), []string{"a", "b"}) {
		t.Errorf("many = %v", in.OptionArray("many"))
	}
	wantOpts := map[string]any{"flag": true, "value": "1", "default": "y", "many": []string{"a", "b"}}
	if got := in.Options(); !maps.EqualFunc(got, wantOpts, equalAny) {
		t.Errorf("Options() = %v", got)
	}
	if got := in.Arguments(); got["name"] != "taylor" || got["other"] != "" {
		t.Errorf("Arguments() = %v", got)
	}
}

func equalAny(a, b any) bool {
	as, aok := a.([]string)
	bs, bok := b.([]string)
	if aok || bok {
		return aok && bok && slices.Equal(as, bs)
	}
	return a == b
}

func TestBindDefaults(t *testing.T) {
	in := bind(t, "cmd {a=one} {b?*} {--o=two} {--m=*x,y} {--flag}")
	if in.Argument("a") != "one" || in.ArgumentArray("b") != nil {
		t.Errorf("args = %v", in.Arguments())
	}
	if in.Option("o") != "two" || !slices.Equal(in.OptionArray("m"), []string{"x", "y"}) || in.Option("m") != "x" {
		t.Errorf("opts = %v", in.Options())
	}
	if in.OptionBool("flag") || in.OptionGiven("o") || in.Option("flag") != "" {
		t.Error("defaults reported as given")
	}
	if !slices.Equal(in.ArgumentArray("a"), []string{"one"}) {
		t.Errorf("ArgumentArray of scalar = %v", in.ArgumentArray("a"))
	}

	in = bind(t, "cmd {list=*p,q}")
	if in.Argument("list") != "p" || !slices.Equal(in.ArgumentArray("list"), []string{"p", "q"}) {
		t.Errorf("array default = %v", in.ArgumentArray("list"))
	}
}

func TestBindArrayArgument(t *testing.T) {
	in := bind(t, "cmd {first} {rest*}", "a", "b", "c")
	if in.Argument("first") != "a" || !slices.Equal(in.ArgumentArray("rest"), []string{"b", "c"}) {
		t.Errorf("args = %v", in.Arguments())
	}
	in.SetArgument("first", "z")
	if in.Argument("first") != "z" || !in.ArgumentGiven("first") {
		t.Error("SetArgument failed")
	}
}

func TestBindOptionForms(t *testing.T) {
	const sig = "cmd {arg?} {--o|opt=} {--a} {--b} {--c|count=}"
	tests := []struct {
		name string
		argv []string
		opt  string
		arg  string
	}{
		{"long equals", []string{"--opt=v"}, "v", ""},
		{"long space", []string{"--opt", "v"}, "v", ""},
		{"long empty", []string{"--opt="}, "", ""},
		{"short space", []string{"-o", "v"}, "v", ""},
		{"short attached", []string{"-ov"}, "v", ""},
		{"short equals", []string{"-o=v"}, "v", ""},
		{"value not consumed when it is an option", []string{"--opt", "--a"}, "", ""},
		{"terminator", []string{"--", "--opt"}, "", "--opt"},
		{"argument after option", []string{"--opt=v", "x"}, "v", "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := bind(t, sig, tt.argv...)
			if in.Option("opt") != tt.opt || in.Argument("arg") != tt.arg {
				t.Errorf("opt=%q arg=%q", in.Option("opt"), in.Argument("arg"))
			}
		})
	}

	in := bind(t, sig, "--opt")
	if !in.OptionGiven("opt") || in.Option("opt") != "" || !in.OptionBool("opt") {
		t.Error("value option given without a value")
	}
	if !slices.Equal(in.OptionArray("opt"), []string{""}) {
		t.Errorf("OptionArray of scalar = %q", in.OptionArray("opt"))
	}
}

func TestBindBundledFlags(t *testing.T) {
	in := bind(t, "cmd {--x|ex} {--y|why} {--z|zed=}", "-xyzvalue")
	if !in.OptionBool("ex") || !in.OptionBool("why") || in.Option("zed") != "value" {
		t.Errorf("options = %v", in.Options())
	}
}

func TestBindGlobalOptions(t *testing.T) {
	tests := []struct {
		argv    []string
		verbose int
		quiet   bool
		noInter bool
		env     string
	}{
		{[]string{"-v"}, 1, false, false, ""},
		{[]string{"-vv"}, 2, false, false, ""},
		{[]string{"-vvv"}, 3, false, false, ""},
		{[]string{"--verbose", "-q"}, 1, true, false, ""},
		{[]string{"-n", "--env=testing"}, 0, false, true, "testing"},
		{[]string{"--env", "staging"}, 0, false, false, "staging"},
	}
	for _, tt := range tests {
		in := bind(t, "cmd", tt.argv...)
		if in.OptionCount("verbose") != tt.verbose || in.OptionBool("quiet") != tt.quiet ||
			in.OptionBool("no-interaction") != tt.noInter || in.Option("env") != tt.env {
			t.Errorf("%q: verbose=%d quiet=%v n=%v env=%q", tt.argv, in.OptionCount("verbose"),
				in.OptionBool("quiet"), in.OptionBool("no-interaction"), in.Option("env"))
		}
	}
	in := bind(t, "cmd", "--no-ansi")
	if !in.OptionNegated("ansi") || in.OptionBool("ansi") {
		t.Error("--no-ansi not negated")
	}
	if _, ok := in.Options()["help"]; ok {
		t.Error("global options listed in Options()")
	}
}

func TestBindErrors(t *testing.T) {
	tests := []struct {
		sig  string
		argv []string
		want string
	}{
		{"cmd", []string{"--nope"}, `The "--nope" option does not exist.`},
		{"cmd", []string{"-z"}, `The "-z" option does not exist.`},
		{"cmd {--flag}", []string{"--flag=1"}, `The "--flag" option does not accept a value.`},
		{"cmd {--f|flag}", []string{"-f=1"}, `The "-=" option does not exist.`},
		{"cmd", []string{"--no-ansi=1"}, `The "--no-ansi" option does not accept a value.`},
		{"cmd", []string{"--no-help"}, `The "--no-help" option does not exist.`},
		{"cmd", []string{"extra"}, `No arguments expected for "cmd" command, got "extra".`},
		{"cmd {a} {b}", []string{"1", "2", "3"}, `Too many arguments, expected arguments "a" "b".`},
		{"cmd {a} {b}", nil, `Not enough arguments (missing: "a, b").`},
	}
	for _, tt := range tests {
		_, err := MustParse(tt.sig).Bind(tt.argv)
		var ie *InputError
		if !errors.As(err, &ie) || err.Error() != tt.want {
			t.Errorf("%s %q: err = %v, want %q", tt.sig, tt.argv, err, tt.want)
		}
	}
}

func TestInputDataContract(t *testing.T) {
	// Source: CommandInputTest::testHasMethod, testFilledMethod, testAnyFilledMethod, testMissingMethod
	in := bind(t, "cmd {name} {empty?} {--queue=} {--ids=*} {--force}", "taylor", "--queue=", "--ids=1")
	tests := []struct {
		name string
		got  bool
		want bool
	}{
		{"Has name", in.Has("name"), true},
		{"Has queue (given empty)", in.Has("queue"), true},
		{"Has empty (not given)", in.Has("empty"), false},
		{"Has many", in.Has("name", "ids"), true},
		{"Filled name", in.Filled("name"), true},
		{"Filled queue", in.Filled("queue"), false},
		{"Filled ids", in.Filled("ids"), true},
		{"Filled force", in.Filled("force"), false},
		{"AnyFilled", in.AnyFilled("queue", "name"), true},
		{"AnyFilled none", in.AnyFilled("queue", "empty"), false},
		{"Missing force", in.Missing("force"), true},
		{"Missing name", in.Missing("name", "force"), false},
		{"HasOption", in.HasOption("queue") && !in.HasOption("nope"), true},
		{"HasArgument", in.HasArgument("name") && !in.HasArgument("nope"), true},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %v, want %v", tt.name, tt.got, tt.want)
		}
	}
	if in.Option("nope") != "" || in.OptionArray("nope") != nil || in.OptionCount("force") != 0 || in.ArgumentArray("nope") != nil {
		t.Error("unknown names should be empty")
	}
	if in.Definition().Name != "cmd" {
		t.Error("Definition() wrong")
	}
}
