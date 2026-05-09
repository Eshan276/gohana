// benchchart reads bench/results.csv and writes bench/results.svg with a
// grouped bar chart of median latencies (gohana vs Postgres, single vs
// parallel, per query). No external chart library — hand-rolled SVG.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
)

type bucket struct {
	engine, query, mode string
	samples             []float64
}

type bucketKey struct{ engine, query, mode string }

func main() {
	in := flag.String("in", "bench/results.csv", "input CSV produced by gohana -mode=bench")
	out := flag.String("out", "bench/results.svg", "output SVG path")
	title := flag.String("title", "TPC-H Q1 / Q6 — gohana vs PostgreSQL", "chart title")
	flag.Parse()

	f, err := os.Open(*in)
	if err != nil {
		die("open: %v", err)
	}
	defer f.Close()

	r := csv.NewReader(f)
	rows, err := r.ReadAll()
	if err != nil {
		die("read: %v", err)
	}
	if len(rows) < 2 {
		die("no data in %s", *in)
	}

	// Expected header: engine, query, mode, run, elapsed_ms, checksum
	hdr := rows[0]
	col := map[string]int{}
	for i, h := range hdr {
		col[h] = i
	}
	for _, want := range []string{"engine", "query", "mode", "elapsed_ms"} {
		if _, ok := col[want]; !ok {
			die("expected column %q in %s", want, *in)
		}
	}

	buckets := map[bucketKey]*bucket{}
	for _, row := range rows[1:] {
		k := bucketKey{row[col["engine"]], row[col["query"]], row[col["mode"]]}
		b := buckets[k]
		if b == nil {
			b = &bucket{engine: k.engine, query: k.query, mode: k.mode}
			buckets[k] = b
		}
		ms, err := strconv.ParseFloat(row[col["elapsed_ms"]], 64)
		if err != nil {
			continue
		}
		b.samples = append(b.samples, ms)
	}

	queries := uniq(buckets, func(b *bucket) string { return b.query })
	modes := uniq(buckets, func(b *bucket) string { return b.mode })
	engines := uniq(buckets, func(b *bucket) string { return b.engine })

	svg := render(*title, queries, modes, engines, buckets)
	if err := os.WriteFile(*out, []byte(svg), 0o644); err != nil {
		die("write: %v", err)
	}
	fmt.Printf("wrote %s (%d buckets)\n", *out, len(buckets))
}

func uniq(m map[bucketKey]*bucket, key func(*bucket) string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, b := range m {
		k := key(b)
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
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

// Layout: queries on the X axis, grouped by (engine, mode) within each query.
// Y axis is median latency in milliseconds, log scale (Postgres is ~30× slower
// in some cells, linear scale would crush gohana's bars).
func render(title string, queries, modes, engines []string, buckets map[bucketKey]*bucket) string {
	const (
		W        = 900
		H        = 480
		padL     = 70
		padR     = 30
		padT     = 60
		padB     = 90
		barGap   = 8
		groupGap = 28
	)

	// Compute medians and find data range.
	type cell struct {
		query, engine, mode string
		median              float64
	}
	var cells []cell
	maxMs := 0.0
	for _, q := range queries {
		for _, e := range engines {
			for _, m := range modes {
				b := buckets[bucketKey{e, q, m}]
				if b == nil {
					continue
				}
				med := median(b.samples)
				cells = append(cells, cell{q, e, m, med})
				if med > maxMs {
					maxMs = med
				}
			}
		}
	}
	if maxMs == 0 {
		maxMs = 1
	}
	// Round up the upper Y bound to a clean log decade.
	yMin := 1.0
	yMax := nextDecade(maxMs * 1.1)

	bandsPerQuery := len(engines) * len(modes)
	innerW := float64(W - padL - padR)
	innerH := float64(H - padT - padB)
	bandW := (innerW - float64(len(queries)-1)*groupGap) / float64(len(queries))
	barW := (bandW - float64(bandsPerQuery-1)*barGap) / float64(bandsPerQuery)

	col := func(e, m string) string {
		switch {
		case e == "gohana" && m == "parallel":
			return "#1c8c5b"
		case e == "gohana" && m == "single":
			return "#7ac79b"
		case e == "postgres" && m == "parallel":
			return "#1f4e8a"
		case e == "postgres" && m == "single":
			return "#7da4cf"
		}
		return "#888"
	}
	yToPx := func(v float64) float64 {
		if v < yMin {
			v = yMin
		}
		// log scale
		t := (logBase10(v) - logBase10(yMin)) / (logBase10(yMax) - logBase10(yMin))
		return float64(padT) + (1-t)*innerH
	}

	var sb stringBuilder
	sb.W("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	sb.Wf("<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 %d %d\" font-family=\"-apple-system, system-ui, sans-serif\">\n", W, H)
	sb.W("  <style>text{fill:#222} .axis{stroke:#bbb;stroke-width:1} .grid{stroke:#eee;stroke-width:1} .lbl{font-size:11px} .ttl{font-size:16px;font-weight:600} .sub{font-size:11px;fill:#666}</style>\n")
	sb.W("  <rect width=\"100%\" height=\"100%\" fill=\"white\"/>\n")
	// Title
	sb.Wf("  <text class=\"ttl\" x=\"%d\" y=\"24\">%s</text>\n", padL, escape(title))
	sb.Wf("  <text class=\"sub\" x=\"%d\" y=\"42\">median latency in milliseconds, lower is better (log scale)</text>\n", padL)

	// Y axis grid lines at decades.
	for d := logBase10(yMin); d <= logBase10(yMax)+1e-9; d += 1 {
		v := pow10(d)
		if v > yMax {
			break
		}
		y := yToPx(v)
		sb.Wf("  <line class=\"grid\" x1=\"%d\" y1=\"%.1f\" x2=\"%d\" y2=\"%.1f\"/>\n", padL, y, W-padR, y)
		sb.Wf("  <text class=\"lbl\" x=\"%d\" y=\"%.1f\" text-anchor=\"end\">%g ms</text>\n", padL-6, y+4, v)
	}
	// Y axis line.
	sb.Wf("  <line class=\"axis\" x1=\"%d\" y1=\"%d\" x2=\"%d\" y2=\"%d\"/>\n", padL, padT, padL, H-padB)
	// X axis line.
	sb.Wf("  <line class=\"axis\" x1=\"%d\" y1=\"%d\" x2=\"%d\" y2=\"%d\"/>\n", padL, H-padB, W-padR, H-padB)

	// Bars.
	for qi, q := range queries {
		bandX := float64(padL) + float64(qi)*(bandW+groupGap)
		bi := 0
		for _, e := range engines {
			for _, m := range modes {
				b := buckets[bucketKey{e, q, m}]
				if b == nil {
					bi++
					continue
				}
				med := median(b.samples)
				x := bandX + float64(bi)*(barW+barGap)
				yTop := yToPx(med)
				yBot := yToPx(yMin)
				h := yBot - yTop
				if h < 0.5 {
					h = 0.5
				}
				sb.Wf("  <rect x=\"%.2f\" y=\"%.2f\" width=\"%.2f\" height=\"%.2f\" fill=\"%s\"/>\n", x, yTop, barW, h, col(e, m))
				// Label above each bar.
				lbl := formatMs(med)
				sb.Wf("  <text class=\"lbl\" x=\"%.2f\" y=\"%.2f\" text-anchor=\"middle\">%s</text>\n", x+barW/2, yTop-4, lbl)
				bi++
			}
		}
		// Query label under the band.
		sb.Wf("  <text class=\"lbl\" x=\"%.2f\" y=\"%d\" text-anchor=\"middle\" font-weight=\"600\">%s</text>\n",
			bandX+bandW/2, H-padB+22, escape(q))
	}

	// Legend.
	legendY := H - 32
	legendX := padL
	for i, e := range engines {
		for j, m := range modes {
			lx := float64(legendX) + float64(i*len(modes)+j)*180
			sb.Wf("  <rect x=\"%.1f\" y=\"%d\" width=\"14\" height=\"14\" fill=\"%s\"/>\n", lx, legendY, col(e, m))
			sb.Wf("  <text class=\"lbl\" x=\"%.1f\" y=\"%d\">%s — %s</text>\n", lx+20, legendY+12, e, m)
		}
	}

	sb.W("</svg>\n")
	return sb.String()
}

func formatMs(v float64) string {
	switch {
	case v < 10:
		return fmt.Sprintf("%.1fms", v)
	default:
		return fmt.Sprintf("%.0fms", v)
	}
}

func nextDecade(v float64) float64 {
	d := 1.0
	for d < v {
		d *= 10
	}
	return d
}

// log10 / pow10 without pulling in math, to keep this binary tiny. Iterative
// approximations are fine here — we only use the result for axis ticks.
func logBase10(v float64) float64 {
	if v <= 0 {
		return 0
	}
	// Reduce to [1,10) by counting decades, then interpolate via natural log
	// over a small Maclaurin series. Accurate enough for chart placement.
	dec := 0.0
	for v >= 10 {
		v /= 10
		dec++
	}
	for v < 1 {
		v *= 10
		dec--
	}
	// ln(v) via series around 1: ln(1+x) ≈ x - x^2/2 + x^3/3 - ... for v in [1,10)
	// Easier: use repeated sqrt to bring v near 1, then series.
	scale := 1.0
	for v > 1.05 {
		v = sqrt(v)
		scale *= 2
	}
	x := v - 1
	ln := x - x*x/2 + x*x*x/3 - x*x*x*x/4
	return dec + scale*ln/2.302585092994046 // / ln(10)
}

func pow10(d float64) float64 {
	out := 1.0
	for d >= 1 {
		out *= 10
		d--
	}
	for d <= -1 {
		out /= 10
		d++
	}
	// fractional part via exp(d*ln10)
	x := d * 2.302585092994046
	// e^x via short series — fine for chart ticks.
	term := 1.0
	sum := 1.0
	for i := 1; i < 20; i++ {
		term *= x / float64(i)
		sum += term
	}
	return out * sum
}

func sqrt(v float64) float64 {
	x := v
	for i := 0; i < 20; i++ {
		x = (x + v/x) / 2
	}
	return x
}

func escape(s string) string {
	var b stringBuilder
	for _, r := range s {
		switch r {
		case '&':
			b.W("&amp;")
		case '<':
			b.W("&lt;")
		case '>':
			b.W("&gt;")
		default:
			b.W(string(r))
		}
	}
	return b.String()
}

type stringBuilder struct{ s []byte }

func (b *stringBuilder) W(s string) { b.s = append(b.s, s...) }
func (b *stringBuilder) Wf(f string, args ...any) {
	b.s = append(b.s, []byte(fmt.Sprintf(f, args...))...)
}
func (b *stringBuilder) String() string { return string(b.s) }

func die(f string, args ...any) {
	fmt.Fprintf(os.Stderr, f+"\n", args...)
	os.Exit(1)
}
