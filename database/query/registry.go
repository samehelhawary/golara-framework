package query

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// DriverSupport is the grammar and processor of one driver.
type DriverSupport struct {
	Grammar   Grammar
	Processor Processor
}

var (
	driversMu sync.RWMutex
	drivers   = map[string]DriverSupport{
		"pgsql": {Grammar: PostgresGrammar{}, Processor: PostgresProcessor{}},
	}
)

// RegisterGrammar sets the grammar and processor used for connections of
// driver. A nil processor is BaseProcessor.
func RegisterGrammar(driver string, g Grammar, p Processor) {
	if p == nil {
		p = BaseProcessor{}
	}
	driversMu.Lock()
	defer driversMu.Unlock()
	drivers[driver] = DriverSupport{Grammar: g, Processor: p}
}

// GrammarFor returns the grammar and processor registered for driver.
func GrammarFor(driver string) (DriverSupport, bool) {
	driversMu.RLock()
	defer driversMu.RUnlock()
	d, ok := drivers[driver]
	return d, ok
}

// Drivers returns the drivers with a registered grammar.
func Drivers() []string {
	driversMu.RLock()
	defer driversMu.RUnlock()
	out := make([]string, 0, len(drivers))
	for d := range drivers {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

func lookupDriver(driver string) (Grammar, Processor, error) {
	if d, ok := GrammarFor(driver); ok {
		return d.Grammar, d.Processor, nil
	}
	return BaseGrammar{}, BaseProcessor{}, fmt.Errorf("query: no grammar registered for driver %q (registered: %s)", driver, strings.Join(Drivers(), ", "))
}

// jsonEncode encodes v like PHP's json_encode with unescaped unicode and
// without HTML escaping.
func jsonEncode(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", fmt.Errorf("query: json encode: %w", err)
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
