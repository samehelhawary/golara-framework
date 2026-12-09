package benchgate

import (
	"strings"
	"testing"
)

const header = "goos: linux\ngoarch: amd64\npkg: example\n"

func table(unit string, rows ...string) string {
	return ",old.txt,,new.txt,,,\n," + unit + ",CI," + unit + ",CI,vs base,P\n" + strings.Join(rows, "\n") + "\n"
}

func TestCheck(t *testing.T) {
	gated := map[string]bool{"GetPut": true, "Router": true}
	tests := []struct {
		name string
		csv  string
		want []string
	}{
		{
			name: "no change is fine",
			csv:  header + table("sec/op", "GetPut-16,1.8e-08,4%,1.8e-08,4%,~,p=1.000 n=10", "geomean,1.8e-08,,1.8e-08,,+0.00%,"),
		},
		{
			name: "significant time regression above threshold fails",
			csv:  header + table("sec/op", "GetPut-16,1.8e-08,1%,2.2e-08,1%,+20.00%,p=0.000 n=10"),
			want: []string{"GetPut: sec/op +20.00%"},
		},
		{
			name: "time regression within threshold passes",
			csv:  header + table("sec/op", "GetPut-16,1.8e-08,1%,1.9e-08,1%,+5.00%,p=0.000 n=10"),
		},
		{
			name: "improvement passes",
			csv:  header + table("sec/op", "GetPut-16,1.8e-08,1%,1.2e-08,1%,-33.00%,p=0.000 n=10"),
		},
		{
			name: "ungated benchmark is ignored",
			csv:  header + table("sec/op", "Other-16,1e-08,1%,9e-08,1%,+800.00%,p=0.000 n=10"),
		},
		{
			name: "any allocation increase fails",
			csv:  header + table("allocs/op", "Router-8,0,0%,1,0%,+Inf%,p=0.000 n=10"),
			want: []string{"Router: allocs/op +Inf%"},
		},
		{
			name: "B/op table is not gated",
			csv:  header + table("B/op", "GetPut-16,0,0%,64,0%,+Inf%,p=0.000 n=10"),
		},
		{
			name: "multiple tables with CRLF line endings",
			csv: strings.ReplaceAll(header+
				table("sec/op", "GetPut-16,1.8e-08,1%,2.5e-08,1%,+38.00%,p=0.000 n=10")+"\n"+
				table("allocs/op", "GetPut-16,0,0%,0,0%,~,p=1.000 n=10"), "\n", "\r\n"),
			want: []string{"GetPut: sec/op +38.00%"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			regs, err := Check([]byte(tt.csv), gated, 0.10)
			if err != nil {
				t.Fatalf("Check: %v", err)
			}
			var got []string
			for _, r := range regs {
				got = append(got, r.String())
			}
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("regressions = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCheckRequiresComparison(t *testing.T) {
	single := header + ",new.txt,\n,sec/op,CI\nGetPut-16,1.8e-08,4%\n"
	if _, err := Check([]byte(single), map[string]bool{"GetPut": true}, 0.1); err == nil {
		t.Fatal("expected an error when benchstat was given only one file")
	}
}

func TestParseGated(t *testing.T) {
	in := "# gated benchmarks\nBenchmarkGetPut\n\nRouter  # trailing comment\n"
	got, err := ParseGated(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got["GetPut"] || !got["Router"] {
		t.Errorf("ParseGated = %v", got)
	}
}
