package storage

import (
	"math"

	"gohana/internal/types"
)

// ChunkSize is the row-count granularity at which zone maps are maintained.
// 65536 is the sweet spot: small enough that filters skip lots of useless work,
// large enough that the per-chunk overhead is negligible.
const ChunkSize = 65536

// ZoneMap holds per-chunk min/max for one column. For dict-encoded string columns
// we don't bother — equality on dict codes is already fast and ranges are meaningless.
type ZoneMap struct {
	MinI64 []int64
	MaxI64 []int64
	MinF64 []float64
	MaxF64 []float64
	MinD32 []int32
	MaxD32 []int32
	t      types.ColumnType
}

func newZoneMap(t types.ColumnType) *ZoneMap {
	return &ZoneMap{t: t}
}

// recomputeFor rebuilds zone-map entries for a column. Called after bulk load
// or any time the column changes shape. Cheap — single pass.
func (z *ZoneMap) recomputeFor(c *Column) {
	n := c.Len()
	chunks := (n + ChunkSize - 1) / ChunkSize
	switch z.t {
	case types.TypeInt64:
		z.MinI64 = make([]int64, chunks)
		z.MaxI64 = make([]int64, chunks)
		for ck := 0; ck < chunks; ck++ {
			start := ck * ChunkSize
			end := start + ChunkSize
			if end > n {
				end = n
			}
			mn, mx := int64(math.MaxInt64), int64(math.MinInt64)
			for _, v := range c.I64[start:end] {
				if v < mn {
					mn = v
				}
				if v > mx {
					mx = v
				}
			}
			z.MinI64[ck] = mn
			z.MaxI64[ck] = mx
		}
	case types.TypeFloat64:
		z.MinF64 = make([]float64, chunks)
		z.MaxF64 = make([]float64, chunks)
		for ck := 0; ck < chunks; ck++ {
			start := ck * ChunkSize
			end := start + ChunkSize
			if end > n {
				end = n
			}
			mn, mx := math.Inf(1), math.Inf(-1)
			for _, v := range c.F64[start:end] {
				if v < mn {
					mn = v
				}
				if v > mx {
					mx = v
				}
			}
			z.MinF64[ck] = mn
			z.MaxF64[ck] = mx
		}
	case types.TypeDate:
		z.MinD32 = make([]int32, chunks)
		z.MaxD32 = make([]int32, chunks)
		for ck := 0; ck < chunks; ck++ {
			start := ck * ChunkSize
			end := start + ChunkSize
			if end > n {
				end = n
			}
			mn, mx := int32(math.MaxInt32), int32(math.MinInt32)
			for _, v := range c.D32[start:end] {
				if v < mn {
					mn = v
				}
				if v > mx {
					mx = v
				}
			}
			z.MinD32[ck] = mn
			z.MaxD32[ck] = mx
		}
	}
}
