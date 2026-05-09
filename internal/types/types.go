package types

import (
	"fmt"
	"strconv"
	"time"
)

type ColumnType int

const (
	TypeInt64 ColumnType = iota
	TypeFloat64
	TypeString
	TypeDate
)

func (t ColumnType) String() string {
	switch t {
	case TypeInt64:
		return "INT64"
	case TypeFloat64:
		return "FLOAT64"
	case TypeString:
		return "STRING"
	case TypeDate:
		return "DATE"
	}
	return "?"
}

func ParseColumnType(s string) (ColumnType, error) {
	switch s {
	case "INT", "INTEGER", "BIGINT", "INT64":
		return TypeInt64, nil
	case "FLOAT", "DOUBLE", "FLOAT64", "REAL", "NUMERIC", "DECIMAL":
		return TypeFloat64, nil
	case "STRING", "TEXT", "VARCHAR", "CHAR":
		return TypeString, nil
	case "DATE":
		return TypeDate, nil
	}
	return 0, fmt.Errorf("unknown column type %q", s)
}

type ColumnDef struct {
	Name string
	Type ColumnType
}

type Schema struct {
	Columns []ColumnDef
}

func (s *Schema) IndexOf(name string) int {
	for i, c := range s.Columns {
		if c.Name == name {
			return i
		}
	}
	return -1
}

const dateLayout = "2006-01-02"

var epoch = time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)

func ParseDate(s string) (int32, error) {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return 0, fmt.Errorf("invalid date %q: %w", s, err)
	}
	days := t.Sub(epoch).Hours() / 24
	return int32(days), nil
}

func FormatDate(d int32) string {
	t := epoch.Add(time.Duration(d) * 24 * time.Hour)
	return t.Format(dateLayout)
}

// Value is a tagged union used at the boundary (parser, REPL output).
// Not used in the hot path — operators consume typed columns directly.
type Value struct {
	Type    ColumnType
	Int64   int64
	Float64 float64
	String  string
	Date    int32
	IsNull  bool
}

func (v Value) Format() string {
	if v.IsNull {
		return "NULL"
	}
	switch v.Type {
	case TypeInt64:
		return strconv.FormatInt(v.Int64, 10)
	case TypeFloat64:
		return strconv.FormatFloat(v.Float64, 'f', -1, 64)
	case TypeString:
		return v.String
	case TypeDate:
		return FormatDate(v.Date)
	}
	return "?"
}
