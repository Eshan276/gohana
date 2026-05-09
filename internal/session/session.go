package session

import (
	"fmt"

	"gohana/internal/catalog"
	"gohana/internal/exec"
	"gohana/internal/parser"
)

// Session is the user-facing query entrypoint: take a SQL string, return a
// formatted result string (or an error). One Session per connection in the
// TCP server; one shared Session for the REPL.
type Session struct {
	Cat *catalog.Catalog
}

func New(c *catalog.Catalog) *Session { return &Session{Cat: c} }

func (s *Session) Execute(sql string) (string, error) {
	stmt, err := parser.Parse(sql)
	if err != nil {
		return "", err
	}
	return s.executeStmt(stmt)
}

func (s *Session) executeStmt(stmt parser.Statement) (string, error) {
	switch v := stmt.(type) {
	case *parser.CreateTableStmt:
		t, err := exec.ExecuteCreateTable(v, 1024)
		if err != nil {
			return "", err
		}
		if err := s.Cat.Create(t); err != nil {
			return "", err
		}
		return fmt.Sprintf("CREATE TABLE %s\n", v.Name), nil

	case *parser.InsertStmt:
		t, err := s.Cat.Get(v.Table)
		if err != nil {
			return "", err
		}
		n, err := exec.ExecuteInsert(v, t)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("INSERT %d\n", n), nil

	case *parser.SelectStmt:
		t, err := s.Cat.Get(v.From)
		if err != nil {
			return "", err
		}
		res, err := exec.ExecuteSelect(v, t)
		if err != nil {
			return "", err
		}
		return res.Format(), nil

	case *parser.UpdateStmt:
		t, err := s.Cat.Get(v.Table)
		if err != nil {
			return "", err
		}
		n, err := exec.ExecuteUpdate(v, t)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("UPDATE %d\n", n), nil

	case *parser.DeleteStmt:
		t, err := s.Cat.Get(v.Table)
		if err != nil {
			return "", err
		}
		n, err := exec.ExecuteDelete(v, t)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("DELETE %d\n", n), nil
	}
	return "", fmt.Errorf("unsupported statement type %T", stmt)
}

// ExecuteSelect returns the structured Result rather than formatted text.
// Used by the benchmark harness to compute checksums.
func (s *Session) ExecuteSelect(sql string) (*exec.Result, error) {
	stmt, err := parser.Parse(sql)
	if err != nil {
		return nil, err
	}
	sel, ok := stmt.(*parser.SelectStmt)
	if !ok {
		return nil, fmt.Errorf("not a SELECT")
	}
	t, err := s.Cat.Get(sel.From)
	if err != nil {
		return nil, err
	}
	return exec.ExecuteSelect(sel, t)
}
