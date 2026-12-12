package ditest

import (
	"testing"

	gen "github.com/samehelhawary/golara-framework/internal/gen/container"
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
		t.Fatalf("%v (run go test ./internal/gen/container/internal/ditest -update)", err)
	}
}
