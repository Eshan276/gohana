package tpch

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"gohana/internal/exec"
	"gohana/internal/parser"
	"gohana/internal/storage"
	"gohana/internal/types"
)

const (
	warmupRuns = 1
	timedRuns  = 10
)

// Driver coordinates the TPC-H benchmark for both engines.
type Driver struct {
	Scale  float64
	NRows  int
	PgConn string
}

func NewDriver(scale float64, pgConn string) (*Driver, error) {
	return &Driver{Scale: scale, NRows: NumRows(scale), PgConn: pgConn}, nil
}

func (d *Driver) Run() error {
	fmt.Printf("TPC-H benchmark — scale factor %.2f (~%d lineitem rows)\n", d.Scale, d.NRows)

	// Load gohana.
	fmt.Print("Loading gohana... ")
	t0 := time.Now()
	gtbl := LoadGohana(d.NRows, 42)
	fmt.Printf("done in %s\n", time.Since(t0).Round(time.Millisecond))

	// Optionally load Postgres.
	var pgConn *pgx.Conn
	if d.PgConn != "" {
		ctx := context.Background()
		var err error
		pgConn, err = pgx.Connect(ctx, d.PgConn)
		if err != nil {
			return fmt.Errorf("pg connect: %w", err)
		}
		defer pgConn.Close(ctx)

		fmt.Print("Loading Postgres... ")
		t0 = time.Now()
		if err := LoadPostgres(ctx, pgConn, d.NRows, 42); err != nil {
			return err
		}
		fmt.Printf("done in %s\n", time.Since(t0).Round(time.Millisecond))
	} else {
		fmt.Println("(Postgres comparison skipped — pass -pg=<conn-string> to enable)")
	}

	queries := []struct {
		name, sql string
	}{
		{"Q1", Q1},
		{"Q6", Q6},
	}

	type row struct {
		engine, query, mode, checksum string
		runIdx                        int
		elapsedMs                     float64
	}
	var results []row

	// gohana: parallel (default).
	for _, q := range queries {
		fmt.Printf("\n[gohana parallel %d cores] %s\n", runtime.NumCPU(), q.name)
		ck, times := timeGohana(gtbl, q.sql, true)
		fmt.Printf("  median %.2fms  p95 %.2fms  checksum %s\n", median(times), p95(times), ck)
		for i, ms := range times {
			results = append(results, row{"gohana", q.name, "parallel", ck, i + 1, ms})
		}
	}

	// gohana: single-threaded (set parallel threshold above row count).
	prev := exec.ParallelThreshold
	exec.ParallelThreshold = 1 << 30
	for _, q := range queries {
		fmt.Printf("\n[gohana single-threaded] %s\n", q.name)
		ck, times := timeGohana(gtbl, q.sql, false)
		fmt.Printf("  median %.2fms  p95 %.2fms  checksum %s\n", median(times), p95(times), ck)
		for i, ms := range times {
			results = append(results, row{"gohana", q.name, "single", ck, i + 1, ms})
		}
	}
	exec.ParallelThreshold = prev

	if pgConn != nil {
		ctx := context.Background()
		// Postgres: single-threaded then parallel.
		for _, mode := range []string{"single", "parallel"} {
			workersSetting := "0"
			if mode == "parallel" {
				workersSetting = strconv.Itoa(runtime.NumCPU())
			}
			if _, err := pgConn.Exec(ctx, "SET max_parallel_workers_per_gather = "+workersSetting); err != nil {
				return err
			}
			for _, q := range queries {
				fmt.Printf("\n[postgres %s] %s\n", mode, q.name)
				ck, times, err := timePostgres(ctx, pgConn, q.sql)
				if err != nil {
					return err
				}
				fmt.Printf("  median %.2fms  p95 %.2fms  checksum %s\n", median(times), p95(times), ck)
				for i, ms := range times {
					results = append(results, row{"postgres", q.name, mode, ck, i + 1, ms})
				}
			}
		}
	}

	// Write CSV.
	if err := os.MkdirAll("bench", 0o755); err != nil {
		return err
	}
	f, err := os.Create("bench/results.csv")
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"engine", "query", "mode", "run", "elapsed_ms", "checksum"})
	for _, r := range results {
		w.Write([]string{r.engine, r.query, r.mode, strconv.Itoa(r.runIdx), fmt.Sprintf("%.3f", r.elapsedMs), r.checksum})
	}
	w.Flush()
	fmt.Println("\nWrote bench/results.csv")

	// Print summary table.
	fmt.Println("\n=== Summary (median ms) ===")
	fmt.Printf("%-10s %-6s %-12s %12s %12s\n", "engine", "query", "mode", "median_ms", "p95_ms")
	type key struct{ e, q, m string }
	bucket := map[key][]float64{}
	for _, r := range results {
		k := key{r.engine, r.query, r.mode}
		bucket[k] = append(bucket[k], r.elapsedMs)
	}
	var keys []key
	for k := range bucket {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].e != keys[j].e {
			return keys[i].e < keys[j].e
		}
		if keys[i].q != keys[j].q {
			return keys[i].q < keys[j].q
		}
		return keys[i].m < keys[j].m
	})
	for _, k := range keys {
		t := bucket[k]
		fmt.Printf("%-10s %-6s %-12s %12.2f %12.2f\n", k.e, k.q, k.m, median(t), p95(t))
	}
	return nil
}

// timeGohana runs the query warmup+timed times and returns the checksum
// and per-run elapsed times in milliseconds.
func timeGohana(tbl *storage.Table, sql string, _ bool) (string, []float64) {
	stmt, err := parser.Parse(sql)
	if err != nil {
		panic(err)
	}
	sel := stmt.(*parser.SelectStmt)

	// Warmup.
	for i := 0; i < warmupRuns; i++ {
		_, err := exec.ExecuteSelect(sel, tbl)
		if err != nil {
			panic(err)
		}
	}
	// Timed.
	var ck string
	times := make([]float64, 0, timedRuns)
	for i := 0; i < timedRuns; i++ {
		t0 := time.Now()
		res, err := exec.ExecuteSelect(sel, tbl)
		if err != nil {
			panic(err)
		}
		dt := time.Since(t0)
		if i == 0 {
			ck = checksumResult(res)
		}
		times = append(times, float64(dt.Microseconds())/1000.0)
	}
	return ck, times
}

func timePostgres(ctx context.Context, conn *pgx.Conn, sql string) (string, []float64, error) {
	// Warmup.
	for i := 0; i < warmupRuns; i++ {
		rows, err := conn.Query(ctx, sql)
		if err != nil {
			return "", nil, err
		}
		for rows.Next() {
			rows.Values()
		}
		rows.Close()
	}
	var ck string
	times := make([]float64, 0, timedRuns)
	for i := 0; i < timedRuns; i++ {
		t0 := time.Now()
		rows, err := conn.Query(ctx, sql)
		if err != nil {
			return "", nil, err
		}
		var collected [][]any
		for rows.Next() {
			vs, err := rows.Values()
			if err != nil {
				return "", nil, err
			}
			collected = append(collected, vs)
		}
		rows.Close()
		dt := time.Since(t0)
		if i == 0 {
			ck = checksumPgRows(collected)
		}
		times = append(times, float64(dt.Microseconds())/1000.0)
	}
	return ck, times, nil
}

// checksumResult: SHA256 of the result rows in canonical form. Floats are
// rounded to 4 decimals to absorb cross-engine summation-order differences.
func checksumResult(r *exec.Result) string {
	h := sha256.New()
	for _, col := range r.Columns {
		fmt.Fprintf(h, "col:%s\n", col)
	}
	for _, row := range r.Rows {
		for _, v := range row {
			switch v.Type {
			case types.TypeInt64:
				fmt.Fprintf(h, "i:%d\n", v.Int64)
			case types.TypeFloat64:
				fmt.Fprintf(h, "f:%.4f\n", v.Float64)
			case types.TypeDate:
				fmt.Fprintf(h, "d:%d\n", v.Date)
			case types.TypeString:
				fmt.Fprintf(h, "s:%s\n", v.String)
			}
		}
		fmt.Fprintln(h, "row")
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func checksumPgRows(rows [][]any) string {
	h := sha256.New()
	for _, row := range rows {
		for _, v := range row {
			switch x := v.(type) {
			case int64:
				fmt.Fprintf(h, "i:%d\n", x)
			case int32:
				fmt.Fprintf(h, "i:%d\n", x)
			case float64:
				fmt.Fprintf(h, "f:%.4f\n", x)
			case time.Time:
				fmt.Fprintf(h, "d:%s\n", x.Format("2006-01-02"))
			case string:
				fmt.Fprintf(h, "s:%s\n", x)
			default:
				// Postgres returns NUMERIC as a special pgtype value with String() method.
				if s, ok := v.(fmt.Stringer); ok {
					fmt.Fprintf(h, "n:%s\n", s.String())
				} else {
					fmt.Fprintf(h, "?:%v\n", v)
				}
			}
		}
		fmt.Fprintln(h, "row")
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func median(xs []float64) float64 {
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	n := len(c)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return c[n/2]
	}
	return (c[n/2-1] + c[n/2]) / 2
}

func p95(xs []float64) float64 {
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	n := len(c)
	if n == 0 {
		return 0
	}
	idx := int(0.95*float64(n)) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	return c[idx]
}
