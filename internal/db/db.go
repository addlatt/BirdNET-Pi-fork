package db

import (
	"database/sql"
	"errors"
	"fmt"

	generated "github.com/birdnet-pi/birdnet/internal/db/generated"
	_ "github.com/mattn/go-sqlite3"
)

// DB wraps the sqlc queries and provides the database connection.
type DB struct {
	conn    *sql.DB
	writer  *sql.DB
	Queries *generated.Queries // read-only
	Writer  *generated.Queries // for user edits: deleting and correcting detections
}

// New opens the database for reading, plus one connection for user edits. The
// analysis service writes detections to the same file, so edits wait for it.
func New(dbPath string) (*DB, error) {
	// Open in read-only mode with shared cache for better concurrency
	connStr := fmt.Sprintf("file:%s?mode=ro&cache=shared", dbPath)
	conn, err := sql.Open("sqlite3", connStr)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Test the connection
	if err := conn.Ping(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	// Set connection pool settings for read-only access
	conn.SetMaxOpenConns(10)
	conn.SetMaxIdleConns(5)

	writer, err := sql.Open("sqlite3", fmt.Sprintf("file:%s?mode=rw&_busy_timeout=10000", dbPath))
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to open database for writing: %w", err)
	}
	writer.SetMaxOpenConns(1)

	return &DB{
		conn:    conn,
		writer:  writer,
		Queries: generated.New(conn),
		Writer:  generated.New(writer),
	}, nil
}

// Close closes the database connection.
func (db *DB) Close() error {
	return errors.Join(db.conn.Close(), db.writer.Close())
}

// WriteConn returns the connection for user edits.
func (db *DB) WriteConn() *sql.DB {
	return db.writer
}

// Conn returns the read-only database connection.
func (db *DB) Conn() *sql.DB {
	return db.conn
}
