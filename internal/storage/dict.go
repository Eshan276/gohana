package storage

// Dict is a string dictionary: bidirectional mapping between strings and uint32 codes.
// Code 0 is reserved for the empty string / unset slot. Codes start at 1.
type Dict struct {
	idx    map[string]uint32
	values []string // values[code] -> string; values[0] = ""
}

func NewDict() *Dict {
	return &Dict{
		idx:    make(map[string]uint32),
		values: []string{""},
	}
}

// Encode returns the code for s, inserting it if needed.
func (d *Dict) Encode(s string) uint32 {
	if c, ok := d.idx[s]; ok {
		return c
	}
	c := uint32(len(d.values))
	d.idx[s] = c
	d.values = append(d.values, s)
	return c
}

// Lookup returns the code for s, or 0 if not present (and reports false).
// Used by filters: if a query asks for WHERE col = 'X' and 'X' isn't in
// the dictionary, the filter is unsatisfiable and we can short-circuit.
func (d *Dict) Lookup(s string) (uint32, bool) {
	c, ok := d.idx[s]
	return c, ok
}

func (d *Dict) Decode(code uint32) string {
	if int(code) >= len(d.values) {
		return ""
	}
	return d.values[code]
}

func (d *Dict) Size() int {
	return len(d.values) - 1
}
