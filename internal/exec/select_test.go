package exec_test

import (
	"strings"
	"testing"

	"gohana/internal/catalog"
	"gohana/internal/session"
)

// run is a tiny test harness: spin up a fresh catalog/session, run statements
// in order, return the output of the last one.
func run(t *testing.T, sqls ...string) string {
	t.Helper()
	cat := catalog.New()
	sess := session.New(cat)
	var last string
	for _, q := range sqls {
		out, err := sess.Execute(q)
		if err != nil {
			t.Fatalf("query %q: %v", q, err)
		}
		last = out
	}
	return last
}

func TestQ6Tiny(t *testing.T) {
	// 4 rows: only the first qualifies. shipdate in 1994, discount in [0.05, 0.07],
	// quantity < 24. Expected revenue = price*discount = 100 * 0.06 = 6.0.
	out := run(t,
		"CREATE TABLE lineitem (l_quantity FLOAT, l_extendedprice FLOAT, l_discount FLOAT, l_shipdate DATE)",
		"INSERT INTO lineitem VALUES "+
			"(10, 100.0, 0.06, '1994-06-15'), "+ // qualifies
			"(50, 100.0, 0.06, '1994-06-15'), "+ // fails: quantity >= 24
			"(10, 100.0, 0.06, '1993-06-15'), "+ // fails: shipdate < 1994
			"(10, 100.0, 0.10, '1994-06-15')", // fails: discount > 0.07
		"SELECT SUM(l_extendedprice * l_discount) AS revenue FROM lineitem "+
			"WHERE l_shipdate >= DATE '1994-01-01' AND l_shipdate < DATE '1995-01-01' "+
			"AND l_discount BETWEEN 0.05 AND 0.07 AND l_quantity < 24",
	)
	if !strings.Contains(out, "6") {
		t.Fatalf("expected revenue 6.0, got:\n%s", out)
	}
}

func TestQ1TinyGroupBy(t *testing.T) {
	// 5 rows, 2 distinct (returnflag, linestatus) tuples.
	out := run(t,
		"CREATE TABLE lineitem (l_quantity FLOAT, l_extendedprice FLOAT, l_returnflag STRING, l_linestatus STRING, l_shipdate DATE)",
		"INSERT INTO lineitem VALUES "+
			"(10, 100.0, 'A', 'F', '1995-01-01'), "+
			"(20, 200.0, 'A', 'F', '1995-02-01'), "+
			"(30, 300.0, 'N', 'O', '1995-03-01'), "+
			"(40, 400.0, 'N', 'O', '1995-04-01'), "+
			"(50, 500.0, 'A', 'F', '1995-05-01')",
		"SELECT l_returnflag, l_linestatus, SUM(l_quantity), SUM(l_extendedprice), COUNT(*) "+
			"FROM lineitem WHERE l_shipdate <= DATE '1998-12-01' "+
			"GROUP BY l_returnflag, l_linestatus ORDER BY l_returnflag, l_linestatus",
	)
	// Group A,F: qty 10+20+50=80, price 100+200+500=800, count 3
	// Group N,O: qty 30+40=70, price 300+400=700, count 2
	if !strings.Contains(out, "80") || !strings.Contains(out, "800") {
		t.Fatalf("expected A,F group sums 80/800, got:\n%s", out)
	}
	if !strings.Contains(out, "70") || !strings.Contains(out, "700") {
		t.Fatalf("expected N,O group sums 70/700, got:\n%s", out)
	}
}

func TestUpdateDelete(t *testing.T) {
	out := run(t,
		"CREATE TABLE t (id INT, v FLOAT)",
		"INSERT INTO t VALUES (1, 1.0), (2, 2.0), (3, 3.0)",
		"UPDATE t SET v = 99.0 WHERE id = 2",
		"DELETE FROM t WHERE id = 1",
		"SELECT SUM(v) FROM t",
	)
	// Expected: row 1 gone, row 2 has v=99, row 3 has v=3. SUM = 102.
	if !strings.Contains(out, "102") {
		t.Fatalf("expected SUM=102, got:\n%s", out)
	}
}

func TestZoneMapSkip(t *testing.T) {
	// With ChunkSize=65536, insert 200K rows spread across 4 chunks. A predicate
	// that hits only chunk 2 should still produce the right answer (correctness
	// regression: zone map filter must not skip wrongly).
	cat := catalog.New()
	sess := session.New(cat)
	if _, err := sess.Execute("CREATE TABLE big (id INT, v FLOAT)"); err != nil {
		t.Fatal(err)
	}
	// Bulk insert in groups of 1000 (parser handles it).
	const N = 200_000
	for start := 0; start < N; start += 1000 {
		var sb strings.Builder
		sb.WriteString("INSERT INTO big VALUES ")
		for i := 0; i < 1000; i++ {
			if i > 0 {
				sb.WriteByte(',')
			}
			id := start + i
			// v == id makes verification easy.
			sb.WriteString("(")
			sb.WriteString(itoa(id))
			sb.WriteString(",")
			sb.WriteString(itoa(id))
			sb.WriteString(".0)")
		}
		if _, err := sess.Execute(sb.String()); err != nil {
			t.Fatal(err)
		}
	}
	out, err := sess.Execute("SELECT SUM(v), COUNT(*) FROM big WHERE id >= 100000 AND id < 100100")
	if err != nil {
		t.Fatal(err)
	}
	// SUM of 100000..100099 = 100*100049.5 = 10004950
	if !strings.Contains(out, "1.000495e+07") && !strings.Contains(out, "10004950") {
		t.Fatalf("expected SUM=10004950, got:\n%s", out)
	}
	if !strings.Contains(out, "100") {
		t.Fatalf("expected COUNT=100, got:\n%s", out)
	}
}

// TestConcurrentReaders exercises the read path from many goroutines at once
// after a bulk write. Regression test for a data race where parallel scans
// triggered lazy zone-map finalization concurrently. With finalization moved
// to the write side (under the write lock), concurrent readers should be
// race-clean. Only meaningful under -race.
func TestConcurrentReaders(t *testing.T) {
	cat := catalog.New()
	sess := session.New(cat)
	if _, err := sess.Execute("CREATE TABLE c (id INT, v FLOAT)"); err != nil {
		t.Fatal(err)
	}
	const N = 200_000
	for start := 0; start < N; start += 1000 {
		var sb strings.Builder
		sb.WriteString("INSERT INTO c VALUES ")
		for i := 0; i < 1000; i++ {
			if i > 0 {
				sb.WriteByte(',')
			}
			id := start + i
			sb.WriteString("(")
			sb.WriteString(itoa(id))
			sb.WriteString(",")
			sb.WriteString(itoa(id))
			sb.WriteString(".0)")
		}
		if _, err := sess.Execute(sb.String()); err != nil {
			t.Fatal(err)
		}
	}

	const workers = 8
	const iters = 4
	errs := make(chan error, workers*iters)
	done := make(chan struct{}, workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer func() { done <- struct{}{} }()
			for i := 0; i < iters; i++ {
				out, err := sess.Execute("SELECT SUM(v), COUNT(*) FROM c WHERE id >= 100000 AND id < 100100")
				if err != nil {
					errs <- err
					return
				}
				if !strings.Contains(out, "100") {
					errs <- &checkErr{got: out}
					return
				}
			}
		}()
	}
	for i := 0; i < workers; i++ {
		<-done
	}
	close(errs)
	for e := range errs {
		t.Fatalf("worker error: %v", e)
	}
}

type checkErr struct{ got string }

func (e *checkErr) Error() string { return "unexpected result: " + e.got }

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	neg := i < 0
	if neg {
		i = -i
	}
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}
