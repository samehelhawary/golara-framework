// Package benchgate decides whether a benchmark comparison contains a
// regression that should fail CI.
//
// Its input is the CSV that `benchstat -format csv old.txt new.txt` writes.
// Only benchmarks named in the gated list are checked. A benchmark regresses
// when benchstat reports a statistically significant change (anything other
// than "~") that is worse than the threshold for time (sec/op), or any
// significant increase in allocations (allocs/op).
package benchgate

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Regression is one gated benchmark that got worse.
type Regression struct {
	Benchmark string
	Unit      string
	Delta     string // as printed by benchstat, e.g. "+12.50%"
}

func (r Regression) String() string {
	return fmt.Sprintf("%s: %s %s", r.Benchmark, r.Unit, r.Delta)
}

// gomaxprocsSuffix matches the "-16" suffix that `go test` appends to names.
var gomaxprocsSuffix = regexp.MustCompile(`-\d+$`)

// ParseGated reads a gated-benchmark list: one name per line, with blank
// lines and #-comments ignored. The "Benchmark" prefix is optional.
func ParseGated(r io.Reader) (map[string]bool, error) {
	gated := map[string]bool{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		gated[strings.TrimPrefix(line, "Benchmark")] = true
	}
	return gated, sc.Err()
}

// Check parses benchstat CSV output and returns the regressions found in
// gated benchmarks. threshold is the allowed fractional slowdown in
// sec/op, for example 0.10 for 10%.
func Check(benchstatCSV []byte, gated map[string]bool, threshold float64) ([]Regression, error) {
	var regs []Regression
	// benchstat writes one CSV table per unit, with blank lines between tables.
	for _, block := range bytes.Split(normalize(benchstatCSV), []byte("\n\n")) {
		if len(bytes.TrimSpace(block)) == 0 {
			continue
		}
		r := csv.NewReader(bytes.NewReader(block))
		r.FieldsPerRecord = -1
		rows, err := r.ReadAll()
		if err != nil {
			return nil, fmt.Errorf("benchgate: parse csv: %w", err)
		}
		// Skip leading "goos:", "pkg:" and similar lines. A table starts with two
		// rows whose first cell is empty: the file-name row, then the unit row.
		start := -1
		for i := 0; i+1 < len(rows); i++ {
			if rows[i][0] == "" && rows[i+1][0] == "" && len(rows[i+1]) >= 2 {
				start = i
				break
			}
		}
		if start < 0 {
			continue
		}
		units := rows[start+1]
		unit := units[1]
		if unit != "sec/op" && unit != "allocs/op" {
			continue
		}
		deltaCol := indexOf(units, "vs base")
		if deltaCol < 0 {
			return nil, errors.New("benchgate: comparison table has no \"vs base\" column; pass two files to benchstat")
		}
		for _, row := range rows[start+2:] {
			if len(row) <= deltaCol || row[0] == "geomean" {
				continue
			}
			name := gomaxprocsSuffix.ReplaceAllString(row[0], "")
			if !gated[name] {
				continue
			}
			delta := strings.TrimSpace(row[deltaCol])
			worse, err := isRegression(delta, unit, threshold)
			if err != nil {
				return nil, fmt.Errorf("benchgate: %s %s: %w", name, unit, err)
			}
			if worse {
				regs = append(regs, Regression{Benchmark: name, Unit: unit, Delta: delta})
			}
		}
	}
	return regs, nil
}

func isRegression(delta, unit string, threshold float64) (bool, error) {
	if delta == "" || delta == "~" {
		return false, nil // not statistically significant
	}
	pct, err := parsePercent(delta)
	if err != nil {
		return false, err
	}
	if unit == "allocs/op" {
		return pct > 0, nil
	}
	return pct > threshold*100, nil
}

func parsePercent(s string) (float64, error) {
	s = strings.TrimSuffix(s, "%")
	switch s {
	case "+Inf", "Inf":
		return math.Inf(1), nil
	case "-Inf":
		return math.Inf(-1), nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("bad delta %q", s+"%")
	}
	return v, nil
}

func indexOf(row []string, want string) int {
	for i, v := range row {
		if v == want {
			return i
		}
	}
	return -1
}

func normalize(b []byte) []byte {
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}
