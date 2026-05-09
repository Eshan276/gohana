# SQL reference

This document is the complete grammar of the SQL gohana accepts. Anything not listed here is either a [roadmap](../ROADMAP.md) item or out of scope.

If a query parses but produces a wrong answer, that's a bug — please [file an issue](https://github.com/OWNER/gohana/issues/new). If a query fails to parse, check this page; we return `parse error: <feature> not supported` rather than half-implementing things.

---

## Data types

| Type        | Internal representation               | SQL spellings accepted                              |
|-------------|----------------------------------------|------------------------------------------------------|
| `INT64`     | `int64`                                | `INT`, `INTEGER`, `BIGINT`, `INT64`                  |
| `FLOAT64`   | `float64`                              | `FLOAT`, `DOUBLE`, `REAL`, `NUMERIC`, `DECIMAL`, `FLOAT64` |
| `STRING`    | dictionary-encoded (`uint32` codes)    | `STRING`, `TEXT`, `VARCHAR(n)`, `CHAR(n)`            |
| `DATE`      | `int32` days since 1970-01-01          | `DATE`                                               |

`NUMERIC(p,s)` and `DECIMAL(p,s)` are accepted but stored as `FLOAT64`. This is a deliberate deviation from strict SQL — see [the README](../README.md) on the trade-off.

`NULL` is **not supported**. Inserting a missing value will fail with `NULL not supported`.

---

## Statements

### `CREATE TABLE`

```sql
CREATE TABLE name (
    col1 type [width-spec],
    col2 type,
    ...
)
```

Width specs like `VARCHAR(25)` are accepted and ignored. Constraints (`PRIMARY KEY`, `NOT NULL`, defaults) are **not supported** — adding them would imply enforcement, which we don't have yet.

### `INSERT`

```sql
INSERT INTO name VALUES (v1, v2, ...), (v1, v2, ...), ...
INSERT INTO name (col1, col2) VALUES (v1, v2)
```

Only **literal values** are accepted in the `VALUES` clause:

- Integer literals: `42`, `-7`
- Float literals: `1.5`, `-0.001`, `1e6`
- String literals: `'hello'` (use `''` to escape a single quote)
- Date literals: `DATE '1995-01-01'` (the canonical form) or just a quoted YYYY-MM-DD where a `DATE` column is expected

Arithmetic in `INSERT` (e.g. `VALUES (1+1, ...)`) is **not supported** — keep raw values in the SQL or use `UPDATE` to derive them after insertion.

### `SELECT`

```sql
SELECT [DISTINCT] select-list
FROM table
[WHERE predicate]
[GROUP BY col1, col2, ...]
[ORDER BY expr [ASC|DESC], ...]
```

`DISTINCT` is **not supported** — use `GROUP BY` to dedupe.

The select list accepts:

- `*` — all columns of the table.
- A bare column reference: `col` (with optional alias: `col AS alias` or just `col alias`).
- Arithmetic on columns: `price * (1 - discount) AS net`.
- Aggregates: `SUM(col)`, `AVG(col)`, `COUNT(*)`, `COUNT(col)`, `MIN(col)`, `MAX(col)`.
- Arithmetic over aggregates: `SUM(price) / COUNT(*) AS avg_price`.

`SELECT *` cannot be combined with `GROUP BY` or aggregates — the rules for which columns are in scope post-aggregation get complicated, and it's almost always a mistake.

### `WHERE`

Predicates can use:

- Comparisons: `=`, `!=`, `<>` (alias for `!=`), `<`, `<=`, `>`, `>=`.
- Boolean combinators: `AND`, `OR`. (No `NOT` yet — use the negated comparator.)
- `BETWEEN ... AND ...`. Inclusive on both sides, like SQL standard.
- Arithmetic on the left or right side: `WHERE x + 1 > y * 2`.

String columns support `=` and `!=` only. Range comparisons on dictionary-encoded strings are meaningless because the dictionary order is insertion order, not alphabetical. (Sorting strings before comparison is a roadmap item.)

Date literals must use the `DATE 'YYYY-MM-DD'` form in `WHERE`. A bare `'2024-01-01'` is parsed as a string and won't compare against a `DATE` column.

### `GROUP BY`

```sql
SELECT col_a, col_b, SUM(x), AVG(y)
FROM t
GROUP BY col_a, col_b
```

All non-aggregate columns in the `SELECT` list must appear in `GROUP BY`. We enforce this — a query that violates it returns `column X must appear in GROUP BY or aggregate`.

### `ORDER BY`

```sql
ORDER BY col_a, col_b DESC
```

The expression in `ORDER BY` must be a column reference that is also in the `SELECT` list (we look it up by alias or column name). Sorting by an arbitrary expression is a roadmap item.

### `UPDATE`

```sql
UPDATE table SET col1 = literal, col2 = literal [WHERE predicate]
```

Right-hand side must be a literal — same restriction as `INSERT`. UPDATE is implemented as **tombstone the old row, append a new one**. This means UPDATE is comparatively expensive; it's appropriate for occasional corrections, not for high-rate mutation.

### `DELETE`

```sql
DELETE FROM table [WHERE predicate]
```

Sets the tombstone bit on every matching live row. The columns themselves are not modified; deleted rows are skipped at scan time.

`DELETE FROM table` with no `WHERE` deletes every row.

---

## Worked examples

### TPC-H Q6 — selective scan with one aggregate

```sql
SELECT SUM(l_extendedprice * l_discount) AS revenue
FROM lineitem
WHERE l_shipdate >= DATE '1994-01-01'
  AND l_shipdate <  DATE '1995-01-01'
  AND l_discount BETWEEN 0.05 AND 0.07
  AND l_quantity < 24;
```

This is the classic columnar showcase. Zone maps skip ~6/7 of chunks based on `l_shipdate` alone; the inner loop touches only four columns out of sixteen.

### TPC-H Q1 — grouped aggregation

```sql
SELECT
    l_returnflag,
    l_linestatus,
    SUM(l_quantity)                                    AS sum_qty,
    SUM(l_extendedprice)                               AS sum_base_price,
    SUM(l_extendedprice * (1 - l_discount))            AS sum_disc_price,
    SUM(l_extendedprice * (1 - l_discount) * (1 + l_tax)) AS sum_charge,
    AVG(l_quantity)                                    AS avg_qty,
    AVG(l_extendedprice)                               AS avg_price,
    AVG(l_discount)                                    AS avg_disc,
    COUNT(*)                                           AS count_order
FROM lineitem
WHERE l_shipdate <= DATE '1998-09-02'
GROUP BY l_returnflag, l_linestatus
ORDER BY l_returnflag, l_linestatus;
```

The group key is two single-character dictionary-encoded columns — the entire hash-agg table fits in L1.

### A small interactive session

```sql
CREATE TABLE sales (
    region   STRING,
    product  STRING,
    sold_at  DATE,
    units    INT,
    revenue  FLOAT
);

INSERT INTO sales VALUES
    ('EU',   'widget',   '2024-01-15', 10, 199.90),
    ('EU',   'gadget',   '2024-01-15',  3, 449.85),
    ('US',   'widget',   '2024-01-16', 25, 499.75),
    ('US',   'gadget',   '2024-01-17',  1, 149.95);

SELECT region, SUM(units), SUM(revenue)
FROM sales
WHERE sold_at >= DATE '2024-01-01'
GROUP BY region
ORDER BY region;

UPDATE sales SET revenue = 159.95 WHERE region = 'US' AND product = 'gadget';
DELETE FROM sales WHERE units < 5;

SELECT * FROM sales;
```

---

## Common errors

| Error                                            | What it means                                                  |
|--------------------------------------------------|----------------------------------------------------------------|
| `parse error: <feature> not supported`           | The grammar doesn't accept this; check the roadmap.            |
| `unknown column X`                               | Column doesn't exist in the table.                             |
| `column X must appear in GROUP BY or aggregate`  | A `SELECT`-list column isn't grouped and isn't aggregated.     |
| `type mismatch: column X wants INT64, got STRING`| `INSERT` value type doesn't match the column's declared type.  |
| `INSERT only accepts literal values`             | Tried to use an expression in `VALUES` or `SET`.               |
| `frame too large`                                | TCP wire frame exceeds 16 MiB. Either split the query or use the REPL. |

---

## What's missing today

Big-ticket items: `JOIN`, subqueries, `HAVING`, `LIMIT/OFFSET`, `CASE WHEN`, `NULL`, `DISTINCT`, transactions. See [ROADMAP.md](../ROADMAP.md) for which versions plan to add what.
