// Package store keeps everything Shopcom remembers in one SQLite file.
//
//	s, err := store.Open(dataDir)
//	err = s.Update(ctx, func(tx *store.Tx) error { ... }) // all or nothing
//	err = s.View(ctx, func(tx *store.Tx) error { ... })   // one consistent picture
//
// It holds rows and knows no rules about them; those are in package app. Missing
// text is "" and missing times are the zero time. Lookups that find nothing return
// ErrNotFound.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"github.com/Marcowich0/Shopcom/internal/shop"
)

// FileName is the database file in the data folder.
const FileName = "shopcom.db"

// ErrNotFound means there is no such row.
var ErrNotFound = errors.New("not found")

// Store is the open database. It is safe for concurrent use.
type Store struct{ db *sql.DB }

// Open opens the database in dir, creates it if needed, and brings its tables up to
// date. Only the user running the server can read the file.
func Open(ctx context.Context, dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("data folder: %w", err)
	}
	path, err := filepath.Abs(filepath.Join(dir, FileName))
	if err != nil {
		return nil, fmt.Errorf("data folder: %w", err)
	}
	// SQLite would create the file readable by others. Its -wal and -shm files get
	// the same mode as this one.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	err = errors.Join(f.Chmod(0o600), f.Close())
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}

	q := url.Values{"_txlock": {"immediate"}, "_pragma": {
		"busy_timeout(10000)", "journal_mode(WAL)", "foreign_keys(1)", "synchronous(FULL)", "secure_delete(1)",
	}}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	db.SetMaxOpenConns(4)
	if err := migrate(ctx, db, migrations); err != nil {
		db.Close()
		return nil, fmt.Errorf("database %s: %w", path, err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// migrate runs the steps that db has not had yet. The number of steps done is kept in
// SQLite's user_version.
func migrate(ctx context.Context, db *sql.DB, steps []string) error {
	var version int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version > len(steps) {
		return fmt.Errorf("it was made by a newer Shopcom (version %d, this one knows %d)", version, len(steps))
	}
	for ; version < len(steps); version++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, steps[version])
		if err == nil {
			_, err = tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, version+1))
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			return errors.Join(fmt.Errorf("migration %d: %w", version+1, err), ignoreDone(tx.Rollback()))
		}
	}
	return nil
}

func ignoreDone(err error) error {
	if errors.Is(err, sql.ErrTxDone) {
		return nil
	}
	return err
}

// Tx is a transaction. It must not be used after the function it was given to.
type Tx struct {
	ctx context.Context
	tx  *sql.Tx
}

// Update runs fn in a transaction. If fn returns an error, nothing is changed. Only
// one Update runs at a time.
func (s *Store) Update(ctx context.Context, fn func(*Tx) error) error {
	return s.run(ctx, nil, fn)
}

// View runs fn on one consistent picture of the database.
func (s *Store) View(ctx context.Context, fn func(*Tx) error) error {
	return s.run(ctx, &sql.TxOptions{ReadOnly: true}, fn)
}

func (s *Store) run(ctx context.Context, o *sql.TxOptions, fn func(*Tx) error) error {
	tx, err := s.db.BeginTx(ctx, o)
	if err != nil {
		return err
	}
	defer tx.Rollback() // does nothing after a commit
	if err := fn(&Tx{ctx: ctx, tx: tx}); err != nil {
		return err
	}
	return tx.Commit()
}

func (t *Tx) exec(query string, args ...any) error {
	_, err := t.tx.ExecContext(t.ctx, query, args...)
	return err
}

// change is exec for a row that must exist.
func (t *Tx) change(query string, args ...any) error {
	res, err := t.tx.ExecContext(t.ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

func (t *Tx) insert(query string, args ...any) (int64, error) {
	res, err := t.tx.ExecContext(t.ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// list collects the rows of a query, using scan for each.
func list[T any](t *Tx, scan func(func(...any) error) (T, error), query string, args ...any) ([]T, error) {
	rows, err := t.tx.QueryContext(t.ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// one returns the first row of a query, or ErrNotFound.
func one[T any](t *Tx, scan func(func(...any) error) (T, error), query string, args ...any) (T, error) {
	v, err := scan(t.tx.QueryRowContext(t.ctx, query, args...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return v, err
}

func scanInt(scan func(...any) error) (int64, error) {
	var n int64
	err := scan(&n)
	return n, err
}

// ms stores a time as Unix milliseconds, and the zero time as NULL.
type ms struct{ t *time.Time }

func (m ms) Scan(v any) error {
	switch v := v.(type) {
	case nil:
		*m.t = time.Time{}
	case int64:
		*m.t = time.UnixMilli(v).UTC()
	default:
		return fmt.Errorf("a time is stored as %T", v)
	}
	return nil
}

func at(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UnixMilli()
}

// ref stores the ID 0 as NULL.
type ref struct{ id *int64 }

func (r ref) Scan(v any) error {
	n, _ := v.(int64)
	*r.id = n
	return nil
}

func refTo(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// prices stores a list of quantity prices as JSON, and an empty one as "".
type prices struct{ list *[]shop.QuantityPrice }

func (p prices) Scan(v any) error {
	*p.list = nil
	if s, _ := v.(string); s != "" {
		return json.Unmarshal([]byte(s), p.list)
	}
	return nil
}

func pricesTo(list []shop.QuantityPrice) string {
	if len(list) == 0 {
		return ""
	}
	b, _ := json.Marshal(list) // numbers and text cannot fail
	return string(b)
}
