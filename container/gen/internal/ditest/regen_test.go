package ditest

import (
	"testing"

	"github.com/samehelhawary/golara-framework/container/gen"
)

func TestGeneratedWiringIsUpToDate(t *testing.T) {
	res, err := gen.Generate(gen.Options{Dir: "."})
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if _, err := gen.Write(res); err != nil {
			t.Fatal(err)
		}
	}
	if err := gen.Check(res); err != nil {
		t.Fatalf("%v (run go test ./container/gen/internal/ditest -update)", err)
	}
}
