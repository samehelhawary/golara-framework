package compiler

import "sort"

// DirectiveInfo describes a directive of the table for tools such as
// editors: its name, its kind (inline, block, branch or end), whether
// it takes arguments (none, optional or required), and for a block the
// directives that close it and the branches it accepts.
type DirectiveInfo struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Args     string   `json:"args"`
	End      string   `json:"end,omitempty"`
	Ends     []string `json:"ends,omitempty"`
	Branches []string `json:"branches,omitempty"`
	RawBody  bool     `json:"rawBody,omitempty"`
}

var kindNames = [...]string{Inline: "inline", Block: "block", Branch: "branch", End: "end"}

var argNames = [...]string{NoArgs: "none", OptionalArgs: "optional", RequiredArgs: "required"}

// Directives returns every directive of the table, sorted by name.
func Directives() []DirectiveInfo {
	out := make([]DirectiveInfo, 0, len(directives))
	for _, s := range directives {
		out = append(out, DirectiveInfo{
			Name:     s.Name,
			Kind:     kindNames[s.Kind],
			Args:     argNames[s.Args],
			End:      s.End,
			Ends:     append([]string(nil), s.Ends...),
			Branches: append([]string(nil), s.Branches...),
			RawBody:  s.RawBody,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
