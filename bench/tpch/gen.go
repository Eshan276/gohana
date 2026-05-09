package tpch

import (
	"fmt"
	"io"
	"math/rand"
	"strconv"
)

// Schema for the subset of lineitem we generate. We keep all 16 columns
// for schema fidelity but only the 7 used by Q1/Q6 carry meaningful values:
//
//	l_quantity, l_extendedprice, l_discount, l_tax,
//	l_returnflag (3 values), l_linestatus (2 values), l_shipdate.
//
// The rest are stub-filled with cheap values. This isn't byte-for-byte
// dbgen output — it's a synthetic generator that produces the same column
// shapes (low-cardinality flags, plausible date and numeric ranges) so Q1/Q6
// timings are representative.

const lineitemRowsPerSF = 6_000_000 // approximate per official TPC-H spec

// Row is the in-memory representation of one lineitem row.
type Row struct {
	OrderKey      int64
	PartKey       int32
	SuppKey       int32
	LineNumber    int32
	Quantity      float64
	ExtendedPrice float64
	Discount      float64
	Tax           float64
	ReturnFlag    string
	LineStatus    string
	ShipDate      int32 // days since 1970-01-01
	CommitDate    int32
	ReceiptDate   int32
	ShipInstruct  string
	ShipMode      string
	Comment       string
}

// NumRows returns the lineitem row count for the given scale factor.
func NumRows(scale float64) int { return int(float64(lineitemRowsPerSF) * scale) }

// dateRange1992to1998 maps a uniform [0,1) draw to a date in this range,
// returning days-since-epoch. TPC-H ships dates uniformly in this window.
var (
	startEpochDay = int32(8035)  // 1992-01-01
	endEpochDay   = int32(10592) // 1998-12-31
)

func randDate(r *rand.Rand) int32 {
	span := int(endEpochDay - startEpochDay + 1)
	return startEpochDay + int32(r.Intn(span))
}

var (
	returnFlags  = []string{"N", "R", "A"}
	lineStatus   = []string{"O", "F"}
	shipModes    = []string{"AIR", "RAIL", "SHIP", "TRUCK", "MAIL", "FOB", "REG AIR"}
	shipInstruct = []string{"DELIVER IN PERSON", "COLLECT COD", "TAKE BACK RETURN", "NONE"}
)

// Generate produces n lineitem rows deterministically (seeded). Rows are
// streamed via the callback so the caller controls memory: the gohana loader
// appends straight into columnar storage; the Postgres loader serializes to
// COPY-format text.
func Generate(n int, seed int64, fn func(Row)) {
	r := rand.New(rand.NewSource(seed))
	for i := 0; i < n; i++ {
		row := Row{
			OrderKey:      int64(i / 4), // ~4 lineitems per order on average
			PartKey:       int32(r.Intn(200_000) + 1),
			SuppKey:       int32(r.Intn(10_000) + 1),
			LineNumber:    int32(i%7 + 1),
			Quantity:      float64(r.Intn(50) + 1),                 // 1..50
			ExtendedPrice: float64(r.Intn(100_000)+90_000) / 100.0, // 900..1900-ish
			Discount:      float64(r.Intn(11)) / 100.0,             // 0..0.10 step 0.01
			Tax:           float64(r.Intn(9)) / 100.0,              // 0..0.08
			ReturnFlag:    returnFlags[r.Intn(len(returnFlags))],
			LineStatus:    lineStatus[r.Intn(len(lineStatus))],
			ShipDate:      randDate(r),
			ShipInstruct:  shipInstruct[r.Intn(len(shipInstruct))],
			ShipMode:      shipModes[r.Intn(len(shipModes))],
			Comment:       "x", // not used in Q1/Q6; kept as a stub
		}
		// commit/receipt dates are within ~30/60 days of ship.
		row.CommitDate = row.ShipDate + int32(r.Intn(90)-45)
		row.ReceiptDate = row.ShipDate + int32(r.Intn(60)+1)
		fn(row)
	}
}

// WriteCopyFormat writes rows in Postgres COPY text format.
// Column order matches the CREATE TABLE in queries.go.
// Format: tab-separated values, dates as YYYY-MM-DD.
func WriteCopyFormat(w io.Writer, n int, seed int64) error {
	bw, ok := w.(interface {
		WriteString(string) (int, error)
	})
	_ = bw
	_ = ok
	var buf []byte
	flush := func() error {
		if len(buf) == 0 {
			return nil
		}
		_, err := w.Write(buf)
		buf = buf[:0]
		return err
	}
	var err error
	Generate(n, seed, func(row Row) {
		if err != nil {
			return
		}
		buf = strconv.AppendInt(buf, row.OrderKey, 10)
		buf = append(buf, '\t')
		buf = strconv.AppendInt(buf, int64(row.PartKey), 10)
		buf = append(buf, '\t')
		buf = strconv.AppendInt(buf, int64(row.SuppKey), 10)
		buf = append(buf, '\t')
		buf = strconv.AppendInt(buf, int64(row.LineNumber), 10)
		buf = append(buf, '\t')
		buf = strconv.AppendFloat(buf, row.Quantity, 'f', 2, 64)
		buf = append(buf, '\t')
		buf = strconv.AppendFloat(buf, row.ExtendedPrice, 'f', 2, 64)
		buf = append(buf, '\t')
		buf = strconv.AppendFloat(buf, row.Discount, 'f', 2, 64)
		buf = append(buf, '\t')
		buf = strconv.AppendFloat(buf, row.Tax, 'f', 2, 64)
		buf = append(buf, '\t')
		buf = append(buf, row.ReturnFlag...)
		buf = append(buf, '\t')
		buf = append(buf, row.LineStatus...)
		buf = append(buf, '\t')
		buf = append(buf, formatDate(row.ShipDate)...)
		buf = append(buf, '\t')
		buf = append(buf, formatDate(row.CommitDate)...)
		buf = append(buf, '\t')
		buf = append(buf, formatDate(row.ReceiptDate)...)
		buf = append(buf, '\t')
		buf = append(buf, row.ShipInstruct...)
		buf = append(buf, '\t')
		buf = append(buf, row.ShipMode...)
		buf = append(buf, '\t')
		buf = append(buf, row.Comment...)
		buf = append(buf, '\n')
		if len(buf) > 256*1024 {
			err = flush()
		}
	})
	if err != nil {
		return err
	}
	if err := flush(); err != nil {
		return err
	}
	return nil
}

// formatDate renders days-since-epoch as YYYY-MM-DD without going through time.Time
// for hot-path performance.
func formatDate(d int32) string {
	// time package would be cleaner; for ~6M calls it's OK either way. Use the
	// types package's formatter via a small inline copy to avoid the dep.
	year, mon, day := civilFromDays(int(d))
	return fmt.Sprintf("%04d-%02d-%02d", year, mon, day)
}

// civilFromDays implements the days-since-1970 → civil-date conversion using
// Howard Hinnant's algorithm. Self-contained, no time.Time allocation.
func civilFromDays(z int) (year int, month int, day int) {
	z += 719468
	era := z / 146097
	if z < 0 && z%146097 != 0 {
		era--
	}
	doe := z - era*146097
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365
	y := yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d := doy - (153*mp+2)/5 + 1
	m := mp + 3
	if mp >= 10 {
		m = mp - 9
	}
	if m <= 2 {
		y++
	}
	return y, m, d
}
