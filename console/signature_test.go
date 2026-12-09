package console

import (
	"errors"
	"slices"
	"testing"
)

func TestParseBasicParameters(t *testing.T) {
	// Source: ConsoleParserTest::testBasicParameterParsing
	d := MustParse("command:name")
	if d.Name != "command:name" || len(d.Arguments) != 0 || len(d.Options) != 0 {
		t.Fatalf("got %+v", d)
	}

	tests := []struct {
		sig                   string
		argArray, argRequired bool
		optValue, optArray    bool
		argDesc, optDesc      string
	}{
		{sig: "command:name {argument} {--option}", argRequired: true},
		{sig: "command:name {argument*} {--option=}", argArray: true, argRequired: true, optValue: true},
		{sig: "command:name {argument?*} {--option=*}", argArray: true, optValue: true, optArray: true},
		{
			sig:      "command:name {argument?* : The argument description.}    {--option=* : The option description.}",
			argArray: true, optValue: true, optArray: true,
			argDesc: "The argument description.", optDesc: "The option description.",
		},
		{
			sig:      "command:name\n            {argument?* : The argument description.}\n            {--option=* : The option description.}",
			argArray: true, optValue: true, optArray: true,
			argDesc: "The argument description.", optDesc: "The option description.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.sig, func(t *testing.T) {
			d, err := Parse(tt.sig)
			if err != nil {
				t.Fatal(err)
			}
			a, o := d.Arguments[0], d.Options[0]
			if d.Name != "command:name" || a.Name != "argument" || o.Name != "option" {
				t.Fatalf("names: %+v", d)
			}
			if a.Array != tt.argArray || a.Required != tt.argRequired || a.Description != tt.argDesc {
				t.Errorf("argument = %+v", a)
			}
			if o.AcceptValue != tt.optValue || o.Array != tt.optArray || o.Description != tt.optDesc {
				t.Errorf("option = %+v", o)
			}
		})
	}
}

func TestParseShortcuts(t *testing.T) {
	// Source: ConsoleParserTest::testShortcutNameParsing
	tests := []struct {
		sig         string
		value, arr  bool
		description string
	}{
		{"command:name {--o|option}", false, false, ""},
		{"command:name {--o|option=}", true, false, ""},
		{"command:name {--o|option=*}", true, true, ""},
		{"command:name {--o|option=* : The option description.}", true, true, "The option description."},
		{"command:name\n            {--o|option=* : The option description.}", true, true, "The option description."},
	}
	for _, tt := range tests {
		o := MustParse(tt.sig).Options[0]
		if o.Shortcut != "o" || o.Name != "option" || o.AcceptValue != tt.value || o.Array != tt.arr || o.Description != tt.description {
			t.Errorf("%q: got %+v", tt.sig, o)
		}
	}
}

func TestParseDefaults(t *testing.T) {
	// Source: ConsoleParserTest::testDefaultValueParsing
	d := MustParse("command:name {argument=defaultArgumentValue} {--option=defaultOptionValue}")
	if a := d.Arguments[0]; a.Required || a.Default != "defaultArgumentValue" {
		t.Errorf("argument = %+v", a)
	}
	if o := d.Options[0]; !o.AcceptValue || o.Default != "defaultOptionValue" {
		t.Errorf("option = %+v", o)
	}

	d = MustParse("command:name {argument=*defaultArgumentValue1,defaultArgumentValue2} {--option=*defaultOptionValue1,defaultOptionValue2}")
	if a := d.Arguments[0]; !a.Array || a.Required || !slices.Equal(a.DefaultArray, []string{"defaultArgumentValue1", "defaultArgumentValue2"}) {
		t.Errorf("argument = %+v", a)
	}
	if o := d.Options[0]; !o.AcceptValue || !o.Array || !slices.Equal(o.DefaultArray, []string{"defaultOptionValue1", "defaultOptionValue2"}) {
		t.Errorf("option = %+v", o)
	}
}

func TestParseEmptyDefaults(t *testing.T) {
	// Source: ConsoleParserTest::testArgumentDefaultValue, testOptionDefaultValue
	tests := []struct {
		sig  string
		want string
	}{
		{"command:name {argument= : The argument description.}", ""},
		{"command:name {argument=default : The argument description.}", "default"},
	}
	for _, tt := range tests {
		a := MustParse(tt.sig).Arguments[0]
		if a.Name != "argument" || a.Default != tt.want || a.Description != "The argument description." {
			t.Errorf("%q: %+v", tt.sig, a)
		}
	}
	for _, tt := range []struct{ sig, want string }{
		{"command:name {--option= : The option description.}", ""},
		{"command:name {--option=default : The option description.}", "default"},
	} {
		o := MustParse(tt.sig).Options[0]
		if o.Name != "option" || !o.AcceptValue || o.Default != tt.want {
			t.Errorf("%q: %+v", tt.sig, o)
		}
	}
}

func TestParseEmptyName(t *testing.T) {
	// Source: ConsoleParserTest::testNameIsSpacesException, testNameInEmptyException
	for _, sig := range []string{"", " \t\n\r\x0B\f"} {
		if _, err := Parse(sig); !errors.Is(err, ErrEmptySignature) {
			t.Errorf("Parse(%q) err = %v", sig, err)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("MustParse did not panic")
		}
	}()
	MustParse("")
}

func TestSynopsis(t *testing.T) {
	d := MustParse("mail:send {user} {queue?} {ids?*} {--O|only=} {--force}")
	if got := d.Synopsis(true); got != "mail:send [options] [--] <user> [<queue>] [<ids>...]" {
		t.Errorf("short synopsis = %q", got)
	}
	if got := d.Synopsis(false); got != "mail:send [-O|--only[=ONLY]] [--force] [--] <user> [<queue>] [<ids>...]" {
		t.Errorf("long synopsis = %q", got)
	}
	if got := MustParse("inspire").Synopsis(true); got != "inspire" {
		t.Errorf("bare synopsis = %q", got)
	}
	if _, ok := d.Option("missing"); ok {
		t.Error("unexpected option")
	}
	if _, ok := d.Argument("missing"); ok {
		t.Error("unexpected argument")
	}
}
