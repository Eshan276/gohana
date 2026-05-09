package storage

import (
	"fmt"

	"gohana/internal/types"
)

// Column is a single typed column. Exactly one of the Data slices is populated
// based on Type. We use parallel typed slices rather than an interface to keep
// scans tight: hot paths pull the right slice once and run a plain Go loop.
type Column struct {
	Name string
	Type types.ColumnType

	I64  []int64   // TypeInt64
	F64  []float64 // TypeFloat64
	D32  []int32   // TypeDate (days since 1970-01-01) and dict-encoded strings (codes)
	Dict *Dict     // non-nil iff Type == TypeString
}

func newColumn(name string, t types.ColumnType, capRows int) *Column {
	c := &Column{Name: name, Type: t}
	switch t {
	case types.TypeInt64:
		c.I64 = make([]int64, 0, capRows)
	case types.TypeFloat64:
		c.F64 = make([]float64, 0, capRows)
	case types.TypeDate:
		c.D32 = make([]int32, 0, capRows)
	case types.TypeString:
		c.D32 = make([]int32, 0, capRows)
		c.Dict = NewDict()
	}
	return c
}

func (c *Column) Len() int {
	switch c.Type {
	case types.TypeInt64:
		return len(c.I64)
	case types.TypeFloat64:
		return len(c.F64)
	case types.TypeDate, types.TypeString:
		return len(c.D32)
	}
	return 0
}

func (c *Column) appendValue(v types.Value) error {
	if v.IsNull {
		return fmt.Errorf("NULL not supported")
	}
	switch c.Type {
	case types.TypeInt64:
		switch v.Type {
		case types.TypeInt64:
			c.I64 = append(c.I64, v.Int64)
		case types.TypeFloat64:
			c.I64 = append(c.I64, int64(v.Float64))
		default:
			return fmt.Errorf("type mismatch: column %s wants INT64, got %s", c.Name, v.Type)
		}
	case types.TypeFloat64:
		switch v.Type {
		case types.TypeFloat64:
			c.F64 = append(c.F64, v.Float64)
		case types.TypeInt64:
			c.F64 = append(c.F64, float64(v.Int64))
		default:
			return fmt.Errorf("type mismatch: column %s wants FLOAT64, got %s", c.Name, v.Type)
		}
	case types.TypeDate:
		switch v.Type {
		case types.TypeDate:
			c.D32 = append(c.D32, v.Date)
		case types.TypeString:
			d, err := types.ParseDate(v.String)
			if err != nil {
				return err
			}
			c.D32 = append(c.D32, d)
		default:
			return fmt.Errorf("type mismatch: column %s wants DATE, got %s", c.Name, v.Type)
		}
	case types.TypeString:
		if v.Type != types.TypeString {
			return fmt.Errorf("type mismatch: column %s wants STRING, got %s", c.Name, v.Type)
		}
		code := c.Dict.Encode(v.String)
		c.D32 = append(c.D32, int32(code))
	}
	return nil
}

// ValueAt returns the row at index i as a Value. For dict-encoded strings,
// decodes through the dictionary.
func (c *Column) ValueAt(i int) types.Value {
	switch c.Type {
	case types.TypeInt64:
		return types.Value{Type: types.TypeInt64, Int64: c.I64[i]}
	case types.TypeFloat64:
		return types.Value{Type: types.TypeFloat64, Float64: c.F64[i]}
	case types.TypeDate:
		return types.Value{Type: types.TypeDate, Date: c.D32[i]}
	case types.TypeString:
		s := c.Dict.Decode(uint32(c.D32[i]))
		return types.Value{Type: types.TypeString, String: s}
	}
	return types.Value{IsNull: true}
}
