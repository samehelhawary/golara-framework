package console

import "testing"

const benchSignature = "mail:send {user : The ID of the user} {queue?} {--Q|queue-name=default} {--force} {--ids=*}"

func BenchmarkParseSignature(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Parse(benchSignature); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBind(b *testing.B) {
	b.ReportAllocs()
	def := MustParse(benchSignature)
	argv := []string{"42", "high", "-Qemails", "--force", "--ids=1", "--ids=2", "-v"}
	for b.Loop() {
		if _, err := def.Bind(argv); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFormat(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = Format("  <fg=gray>.....</> <info>DONE</info> [<comment>12ms</comment>]", true)
	}
}
