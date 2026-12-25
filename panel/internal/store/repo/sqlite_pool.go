package repo

import (
	"context"
	"database/sql"
	"strings"
)

// SQLite takes one writer at a time. With a single connection for everything,
// a slow statement or an open transaction would keep the whole panel waiting;
// with WAL those that only read do not have to. They see what was committed
// before they began, as with PostgreSQL.
const sqliteReaders = 4

// sqlitePool gives writes and transactions its one connection, and reads
// outside of transactions connections of their own.
type sqlitePool struct {
	*sql.DB
	readers *sql.DB
}

func (p *sqlitePool) QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	return p.forQuery(query).QueryContext(ctx, query, args...)
}

func (p *sqlitePool) QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row {
	return p.forQuery(query).QueryRowContext(ctx, query, args...)
}

// GetDBConn is for gorm.DB.DB.
func (p *sqlitePool) GetDBConn() (*sql.DB, error) { return p.DB, nil }

func (p *sqlitePool) forQuery(query string) *sql.DB {
	// INSERT … RETURNING is a query as well. What a connection remembers of its
	// last statement is only known there.
	query = strings.TrimSpace(query)
	if len(query) < 6 || !strings.EqualFold(query[:6], "SELECT") || strings.Contains(query, "last_insert_rowid") {
		return p.DB
	}
	return p.readers
}
