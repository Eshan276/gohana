package parser

import "gohana/internal/types"

// Statement is the common interface for any parsed top-level SQL statement.
type Statement interface{ stmtNode() }

type CreateTableStmt struct {
	Name    string
	Columns []types.ColumnDef
}

type InsertStmt struct {
	Table   string
	Columns []string // optional; empty means all
	Rows    [][]Expr // each row is a list of literal/value expressions
}

type SelectStmt struct {
	Items   []SelectItem // expressions / aggregates in the SELECT list
	From    string
	Where   Expr // may be nil
	GroupBy []string
	OrderBy []OrderItem
}

type UpdateStmt struct {
	Table       string
	Assignments []Assignment
	Where       Expr
}

type DeleteStmt struct {
	Table string
	Where Expr
}

func (CreateTableStmt) stmtNode() {}
func (InsertStmt) stmtNode()      {}
func (SelectStmt) stmtNode()      {}
func (UpdateStmt) stmtNode()      {}
func (DeleteStmt) stmtNode()      {}

type SelectItem struct {
	Expr  Expr
	Alias string // optional
}

type Assignment struct {
	Column string
	Value  Expr
}

type OrderItem struct {
	Expr Expr
	Desc bool
}

// ----- Expressions -----

type Expr interface{ exprNode() }

type ColumnRef struct {
	Name string
}

type IntLit struct{ V int64 }
type FloatLit struct{ V float64 }
type StringLit struct{ V string }
type DateLit struct{ V int32 } // days since epoch
type StarLit struct{}          // SELECT *

type BinaryOp struct {
	Op          string // = != < <= > >= AND OR + - * /
	Left, Right Expr
}

type BetweenOp struct {
	Expr      Expr
	Low, High Expr
}

type AggCall struct {
	Func string // SUM AVG COUNT MIN MAX
	Arg  Expr   // nil for COUNT(*)
	Star bool   // COUNT(*)
}

func (ColumnRef) exprNode() {}
func (IntLit) exprNode()    {}
func (FloatLit) exprNode()  {}
func (StringLit) exprNode() {}
func (DateLit) exprNode()   {}
func (StarLit) exprNode()   {}
func (BinaryOp) exprNode()  {}
func (BetweenOp) exprNode() {}
func (AggCall) exprNode()   {}
