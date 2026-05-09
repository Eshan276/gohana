package exec

import (
	"strconv"
	"strings"

	"gohana/internal/types"
)

// Result is a tabular query result: a list of column names and a list of rows.
// Each row's value matches the corresponding column type. Rendered as TSV by
// the wire and REPL layers — small overhead, fine for analytical results.
type Result struct {
	Columns []string
	Types   []types.ColumnType
	Rows    [][]types.Value
}

// Format renders the result as a simple aligned table.
func (r *Result) Format() string {
	if r == nil {
		return ""
	}
	if len(r.Rows) == 0 && len(r.Columns) == 0 {
		return "OK\n"
	}
	// Compute column widths.
	widths := make([]int, len(r.Columns))
	for i, c := range r.Columns {
		widths[i] = len(c)
	}
	rendered := make([][]string, len(r.Rows))
	for i, row := range r.Rows {
		rendered[i] = make([]string, len(row))
		for j, v := range row {
			s := v.Format()
			rendered[i][j] = s
			if len(s) > widths[j] {
				widths[j] = len(s)
			}
		}
	}
	var b strings.Builder
	for i, c := range r.Columns {
		if i > 0 {
			b.WriteString(" | ")
		}
		b.WriteString(padRight(c, widths[i]))
	}
	b.WriteByte('\n')
	for i := range r.Columns {
		if i > 0 {
			b.WriteString("-+-")
		}
		b.WriteString(strings.Repeat("-", widths[i]))
	}
	b.WriteByte('\n')
	for _, row := range rendered {
		for j, s := range row {
			if j > 0 {
				b.WriteString(" | ")
			}
			b.WriteString(padRight(s, widths[j]))
		}
		b.WriteByte('\n')
	}
	b.WriteString("(" + strconv.Itoa(len(r.Rows)) + " rows)\n")
	return b.String()
}

func padRight(s string, w int) string {
	if len(s) >= w {
		return s
	}
	return s + strings.Repeat(" ", w-len(s))
}
