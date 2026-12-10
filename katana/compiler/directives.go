package compiler

import "sort"

// Kind says how a directive takes part in the template's structure.
type Kind uint8

const (
	// Inline directives stand alone (@break, @use, @props).
	Inline Kind = iota
	// Block directives open a body closed by their End directive (@if).
	Block
	// Branch directives split the body of an open block (@else, @case).
	Branch
	// End directives close a block (@endif).
	End
)

// ArgMode says whether a directive takes a parenthesised argument.
type ArgMode uint8

const (
	// NoArgs directives never consume parentheses: "@else (x)" keeps
	// "(x)" as text.
	NoArgs ArgMode = iota
	// OptionalArgs directives take parentheses when they follow.
	OptionalArgs
	// RequiredArgs directives must be followed by parentheses.
	RequiredArgs
)

// Spec describes a directive: how the parser reads it and how the
// emitter turns it into Go.
type Spec struct {
	Name string
	Kind Kind
	Args ArgMode
	// End names the closing directive of a Block.
	End string
	// Branches names the Branch directives a Block accepts directly in
	// its body.
	Branches []string
	// RawBody makes the body raw source up to End, not parsed
	// (@verbatim, @go … @endgo).
	RawBody bool
	// BlockWithoutArgs makes the directive a Block only when it has no
	// arguments; with arguments it is Inline (@go(stmt) vs @go … @endgo).
	BlockWithoutArgs bool
	// KeepNewline keeps a newline that follows the directive; by
	// default it is dropped, as the source framework's compiled PHP
	// swallowed it.
	KeepNewline bool
	// Breakable marks constructs @break counts (loops and @switch);
	// Loop marks those @continue counts.
	Breakable, Loop bool
	// TopLevel directives may only appear outside any block.
	TopLevel bool
	// Check validates a parsed directive (its arguments) and returns a
	// message; the parser reports it at the directive.
	Check func(d *Directive) error
	// Emit writes the Go for the directive, its body and branches.
	Emit func(e *emitter, d *Directive) error
}

var directives = map[string]*Spec{}

// register adds specs to the directive table; each file of the
// compiler registers its directives in init.
func register(specs ...*Spec) {
	for _, s := range specs {
		if _, dup := directives[s.Name]; dup {
			panic("katana/compiler: directive @" + s.Name + " registered twice")
		}
		directives[s.Name] = s
	}
}

// ends registers the End directive of each block.
func ends(names ...string) {
	for _, n := range names {
		register(&Spec{Name: n, Kind: End})
	}
}

func lookup(name string) *Spec { return directives[name] }

func (s *Spec) acceptsBranch(name string) bool {
	for _, b := range s.Branches {
		if b == name {
			return true
		}
	}
	return false
}

// sortedSpecs returns the table sorted by name.
func sortedSpecs() []*Spec {
	out := make([]*Spec, 0, len(directives))
	for _, s := range directives {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
