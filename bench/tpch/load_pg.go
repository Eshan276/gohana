package tpch

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// LoadPostgres creates the lineitem table (dropping any existing one) and
// streams rows in via COPY FROM. CopyFrom uses the binary protocol path
// for real performance.
func LoadPostgres(ctx context.Context, conn *pgx.Conn, n int, seed int64) error {
	if _, err := conn.Exec(ctx, `DROP TABLE IF EXISTS lineitem`); err != nil {
		return fmt.Errorf("drop: %w", err)
	}
	if _, err := conn.Exec(ctx, CreateTableSQL); err != nil {
		return fmt.Errorf("create: %w", err)
	}

	rows := make(chan []any, 1024)
	go func() {
		defer close(rows)
		Generate(n, seed, func(row Row) {
			rows <- []any{
				row.OrderKey,
				int32(row.PartKey),
				int32(row.SuppKey),
				int32(row.LineNumber),
				row.Quantity,
				row.ExtendedPrice,
				row.Discount,
				row.Tax,
				row.ReturnFlag,
				row.LineStatus,
				daysToTime(row.ShipDate),
				daysToTime(row.CommitDate),
				daysToTime(row.ReceiptDate),
				row.ShipInstruct,
				row.ShipMode,
				row.Comment,
			}
		})
	}()

	src := &chRows{ch: rows}
	colNames := []string{
		"l_orderkey", "l_partkey", "l_suppkey", "l_linenumber",
		"l_quantity", "l_extendedprice", "l_discount", "l_tax",
		"l_returnflag", "l_linestatus",
		"l_shipdate", "l_commitdate", "l_receiptdate",
		"l_shipinstruct", "l_shipmode", "l_comment",
	}
	if _, err := conn.CopyFrom(ctx, pgx.Identifier{"lineitem"}, colNames, src); err != nil {
		return fmt.Errorf("copy: %w", err)
	}

	if _, err := conn.Exec(ctx, `ANALYZE lineitem`); err != nil {
		return fmt.Errorf("analyze: %w", err)
	}
	return nil
}

type chRows struct {
	ch  chan []any
	cur []any
}

func (c *chRows) Next() bool {
	row, ok := <-c.ch
	if !ok {
		return false
	}
	c.cur = row
	return true
}

func (c *chRows) Values() ([]any, error) { return c.cur, nil }
func (c *chRows) Err() error             { return nil }

func daysToTime(days int32) time.Time {
	y, m, d := civilFromDays(int(days))
	return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
}
