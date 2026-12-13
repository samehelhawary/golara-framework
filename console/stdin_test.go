package console

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

func TestStdin(t *testing.T) {
	app := New("App", "1.0")
	var got []string
	app.Closure("cat", func(_ context.Context, cio *IO) error {
		b, err := io.ReadAll(cio.Stdin())
		got = append(got, string(b))
		return err
	})
	var out bytes.Buffer
	if code := app.Run(context.Background(), []string{"cat"}, strings.NewReader("data"), &out, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if _, _, err := app.Call(context.Background(), "cat"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "data" || got[1] != "" {
		t.Fatalf("stdin read %q", got)
	}
	if b, _ := io.ReadAll((&IO{}).Stdin()); len(b) != 0 {
		t.Fatalf("zero IO stdin %q", b)
	}
}

func TestConfirmToProceed(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		production bool
		answer     string
		want       bool
	}{
		{"not production", nil, false, "", true},
		{"forced", []string{"--force"}, true, "", true},
		{"confirmed", nil, true, "yes\n", true},
		{"declined", nil, true, "no\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := New("App", "1.0")
			var got bool
			app.Closure("deploy {--force}", func(_ context.Context, cio *IO) error {
				ok, err := ConfirmToProceed(cio, tt.production)
				got = ok
				return err
			})
			var out bytes.Buffer
			app.Run(context.Background(), append([]string{"deploy"}, tt.args...), strings.NewReader(tt.answer), &out, &out)
			if got != tt.want {
				t.Fatalf("ConfirmToProceed = %v, want %v\n%s", got, tt.want, out.String())
			}
		})
	}
}
