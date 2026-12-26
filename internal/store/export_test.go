package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"path/filepath"
	"testing"
)

// Observe statements at the driver boundary, including calls from other packages.
type queryConnector struct {
	d       driver.Driver
	path    string
	observe func(string)
}
type queryConn struct {
	driver.Conn
	driver.ConnBeginTx
	driver.ExecerContext
	observe func(string)
}

func (c queryConnector) Driver() driver.Driver { return c.d }
func (c queryConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.d.Open(c.path)
	if err != nil {
		return nil, err
	}
	return queryConn{conn, conn.(driver.ConnBeginTx), conn.(driver.ExecerContext), c.observe}, nil
}
func (c queryConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.observe(query)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func QueryFixture(t testing.TB, observe func(string)) (*Store, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), sampleTestDb)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if observe != nil {
		d := s.db.Driver()
		if err = s.db.Close(); err != nil {
			t.Fatal(err)
		}
		s.db = sql.OpenDB(queryConnector{d, path, observe})
		s.db.SetMaxOpenConns(maxOpenConnections)
		if err = initialize(s.db); err != nil {
			t.Fatal(err)
		}
	}
	return s, s.db
}
