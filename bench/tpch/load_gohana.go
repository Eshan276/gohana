package tpch

import (
	"gohana/internal/storage"
	"gohana/internal/types"
)

// LoadGohana creates the lineitem table and bulk-loads n rows directly into
// columnar storage, bypassing the SQL parser. We pre-size the column slices
// to avoid append-doubling memory peaks during the load.
func LoadGohana(n int, seed int64) *storage.Table {
	schema := types.Schema{
		Columns: []types.ColumnDef{
			{Name: "l_orderkey", Type: types.TypeInt64},
			{Name: "l_partkey", Type: types.TypeInt64},
			{Name: "l_suppkey", Type: types.TypeInt64},
			{Name: "l_linenumber", Type: types.TypeInt64},
			{Name: "l_quantity", Type: types.TypeFloat64},
			{Name: "l_extendedprice", Type: types.TypeFloat64},
			{Name: "l_discount", Type: types.TypeFloat64},
			{Name: "l_tax", Type: types.TypeFloat64},
			{Name: "l_returnflag", Type: types.TypeString},
			{Name: "l_linestatus", Type: types.TypeString},
			{Name: "l_shipdate", Type: types.TypeDate},
			{Name: "l_commitdate", Type: types.TypeDate},
			{Name: "l_receiptdate", Type: types.TypeDate},
			{Name: "l_shipinstruct", Type: types.TypeString},
			{Name: "l_shipmode", Type: types.TypeString},
			{Name: "l_comment", Type: types.TypeString},
		},
	}
	tbl := storage.NewTable("lineitem", schema, n)
	cols := tbl.Columns

	// Pre-encode the small dictionaries so the hot loop does plain map lookups.
	for _, s := range returnFlags {
		cols[8].Dict.Encode(s)
	}
	for _, s := range lineStatus {
		cols[9].Dict.Encode(s)
	}
	for _, s := range shipInstruct {
		cols[13].Dict.Encode(s)
	}
	for _, s := range shipModes {
		cols[14].Dict.Encode(s)
	}
	cols[15].Dict.Encode("x")

	tomb := make([]bool, 0, n)
	Generate(n, seed, func(row Row) {
		cols[0].I64 = append(cols[0].I64, row.OrderKey)
		cols[1].I64 = append(cols[1].I64, int64(row.PartKey))
		cols[2].I64 = append(cols[2].I64, int64(row.SuppKey))
		cols[3].I64 = append(cols[3].I64, int64(row.LineNumber))
		cols[4].F64 = append(cols[4].F64, row.Quantity)
		cols[5].F64 = append(cols[5].F64, row.ExtendedPrice)
		cols[6].F64 = append(cols[6].F64, row.Discount)
		cols[7].F64 = append(cols[7].F64, row.Tax)
		cols[8].D32 = append(cols[8].D32, int32(cols[8].Dict.Encode(row.ReturnFlag)))
		cols[9].D32 = append(cols[9].D32, int32(cols[9].Dict.Encode(row.LineStatus)))
		cols[10].D32 = append(cols[10].D32, row.ShipDate)
		cols[11].D32 = append(cols[11].D32, row.CommitDate)
		cols[12].D32 = append(cols[12].D32, row.ReceiptDate)
		cols[13].D32 = append(cols[13].D32, int32(cols[13].Dict.Encode(row.ShipInstruct)))
		cols[14].D32 = append(cols[14].D32, int32(cols[14].Dict.Encode(row.ShipMode)))
		cols[15].D32 = append(cols[15].D32, int32(cols[15].Dict.Encode(row.Comment)))
		tomb = append(tomb, false)
	})
	// Splice tombstones into the table. Need to access via a helper; the field
	// is unexported. Add a setter below.
	tbl.SetTombstonesAfterBulkLoad(tomb)
	tbl.FinalizeZoneMaps()
	return tbl
}
