package catalog

import (
	"fmt"
	"sync"

	"gohana/internal/storage"
)

type Catalog struct {
	mu     sync.RWMutex
	tables map[string]*storage.Table
}

func New() *Catalog {
	return &Catalog{tables: map[string]*storage.Table{}}
}

func (c *Catalog) Create(t *storage.Table) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.tables[t.Name]; ok {
		return fmt.Errorf("table %s already exists", t.Name)
	}
	c.tables[t.Name] = t
	return nil
}

func (c *Catalog) Get(name string) (*storage.Table, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	t, ok := c.tables[name]
	if !ok {
		return nil, fmt.Errorf("no such table: %s", name)
	}
	return t, nil
}

func (c *Catalog) Drop(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.tables[name]; !ok {
		return fmt.Errorf("no such table: %s", name)
	}
	delete(c.tables, name)
	return nil
}

func (c *Catalog) Names() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]string, 0, len(c.tables))
	for k := range c.tables {
		out = append(out, k)
	}
	return out
}
