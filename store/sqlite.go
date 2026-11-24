package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	_ "modernc.org/sqlite" // pure Go driver (D15)
)

// purgeAfter is how long an expired offer stays readable as ErrExpired
// before a later write deletes it (D43).
const purgeAfter = time.Hour

const schema = `
CREATE TABLE IF NOT EXISTS offers (
	owner TEXT NOT NULL, id TEXT NOT NULL, connection_id TEXT NOT NULL,
	expires_at INTEGER NOT NULL, body BLOB, supplier_state BLOB,
	PRIMARY KEY (owner, id));
CREATE INDEX IF NOT EXISTS offers_expires_at ON offers (expires_at);
CREATE TABLE IF NOT EXISTS orders (
	owner TEXT NOT NULL, id TEXT NOT NULL, connection_id TEXT NOT NULL,
	supplier_ref TEXT NOT NULL, status TEXT NOT NULL, body BLOB, supplier_state BLOB,
	PRIMARY KEY (owner, id));
CREATE INDEX IF NOT EXISTS orders_supplier_ref ON orders (connection_id, supplier_ref);
CREATE TABLE IF NOT EXISTS descriptors (hash TEXT PRIMARY KEY, body BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS leases (
	owner TEXT NOT NULL, id TEXT NOT NULL, token TEXT NOT NULL, until INTEGER NOT NULL,
	PRIMARY KEY (owner, id));
CREATE TABLE IF NOT EXISTS idempotency (
	owner TEXT NOT NULL, key TEXT NOT NULL, req_hash BLOB NOT NULL,
	result BLOB, done INTEGER NOT NULL, expires_at INTEGER NOT NULL,
	PRIMARY KEY (owner, key));
CREATE INDEX IF NOT EXISTS idempotency_expires_at ON idempotency (expires_at);
`

// SQLite is the default Storage (D15).
type SQLite struct{ db *sql.DB }

var _ Storage = (*SQLite)(nil)

// OpenSQLite opens or creates the database at path and its tables. Use
// ":memory:" for a private in-process database.
func OpenSQLite(ctx context.Context, path string) (*SQLite, error) {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)") // other processes sharing the file
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Set("_txlock", "immediate") // take the write lock at BEGIN, so no mid-tx upgrade fails with "database is locked"
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	// One connection: SQLite has a single writer anyway, writers queue in
	// database/sql instead of failing on the lock, and ":memory:" would give
	// each pooled connection its own empty database.
	// shortcut: all reads share the one connection too, upgrade to a separate read pool when read load shows it.
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: create schema: %w", err)
	}
	return &SQLite{db: db}, nil
}

// Close closes the database.
func (s *SQLite) Close() error { return s.db.Close() }

// PutOffers implements Storage.
func (s *SQLite) PutOffers(ctx context.Context, recs []OfferRecord) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM offers WHERE expires_at < ?`, time.Now().Add(-purgeAfter).UnixMilli()); err != nil {
		return err
	}
	for _, r := range recs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO offers (owner, id, connection_id, expires_at, body, supplier_state) VALUES (?,?,?,?,?,?)`,
			r.Owner, r.ID, r.ConnectionID, r.ExpiresAt.UnixMilli(), r.Body, r.SupplierState); err != nil {
			return fmt.Errorf("store: put offer %s/%s: %w", r.Owner, r.ID, err)
		}
	}
	return tx.Commit()
}

// GetOffer implements Storage.
func (s *SQLite) GetOffer(ctx context.Context, owner, id string) (OfferRecord, error) {
	r := OfferRecord{Owner: owner, ID: id}
	var exp int64
	err := s.db.QueryRowContext(ctx,
		`SELECT connection_id, expires_at, body, supplier_state FROM offers WHERE owner=? AND id=?`, owner, id).
		Scan(&r.ConnectionID, &exp, &r.Body, &r.SupplierState)
	if errors.Is(err, sql.ErrNoRows) {
		return OfferRecord{}, ErrNotFound
	}
	if err != nil {
		return OfferRecord{}, err
	}
	r.ExpiresAt = time.UnixMilli(exp)
	if time.Now().After(r.ExpiresAt) {
		return OfferRecord{}, ErrExpired
	}
	return r, nil
}

// PutOrder implements Storage.
func (s *SQLite) PutOrder(ctx context.Context, r OrderRecord) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO orders (owner, id, connection_id, supplier_ref, status, body, supplier_state) VALUES (?,?,?,?,?,?,?)`,
		r.Owner, r.ID, r.ConnectionID, r.SupplierRef, r.Status, r.Body, r.SupplierState)
	return err
}

// GetOrder implements Storage.
func (s *SQLite) GetOrder(ctx context.Context, owner, id string) (OrderRecord, error) {
	r := OrderRecord{Owner: owner, ID: id}
	err := s.db.QueryRowContext(ctx,
		`SELECT connection_id, supplier_ref, status, body, supplier_state FROM orders WHERE owner=? AND id=?`, owner, id).
		Scan(&r.ConnectionID, &r.SupplierRef, &r.Status, &r.Body, &r.SupplierState)
	if errors.Is(err, sql.ErrNoRows) {
		return OrderRecord{}, ErrNotFound
	}
	return r, err
}

// PutDescriptor implements Storage.
func (s *SQLite) PutDescriptor(ctx context.Context, hash string, body []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO descriptors (hash, body) VALUES (?,?)`, hash, body)
	return err
}

// Lease implements Storage.
func (s *SQLite) Lease(ctx context.Context, owner, id string, until time.Time) (func(context.Context) error, error) {
	// The random token makes release safe after another caller took over an expired lease.
	tok := rand.Text()
	// One statement: insert, or take over only when the old lease has expired.
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO leases (owner, id, token, until) VALUES (?,?,?,?)
		 ON CONFLICT (owner, id) DO UPDATE SET token=excluded.token, until=excluded.until WHERE leases.until <= ?`,
		owner, id, tok, until.UnixMilli(), time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrBusy
	}
	return func(ctx context.Context) error {
		_, err := s.db.ExecContext(ctx, `DELETE FROM leases WHERE owner=? AND id=? AND token=?`, owner, id, tok)
		return err
	}, nil
}

// BeginIdempotent implements Storage.
func (s *SQLite) BeginIdempotent(ctx context.Context, owner, key string, reqHash []byte, ttl time.Duration) ([]byte, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := time.Now()
	if _, err := tx.ExecContext(ctx, `DELETE FROM idempotency WHERE expires_at <= ?`, now.UnixMilli()); err != nil {
		return nil, err
	}
	var storedHash, result []byte
	var done bool
	err = tx.QueryRowContext(ctx, `SELECT req_hash, result, done FROM idempotency WHERE owner=? AND key=?`, owner, key).
		Scan(&storedHash, &result, &done)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// shortcut: a key left in progress by a crashed process answers ErrInProgress until its TTL ends, upgrade when Book reconciliation lands (Open, D18).
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO idempotency (owner, key, req_hash, done, expires_at) VALUES (?,?,?,0,?)`,
			owner, key, reqHash, now.Add(ttl).UnixMilli()); err != nil {
			return nil, err
		}
		return nil, tx.Commit()
	case err != nil:
		return nil, err
	case string(storedHash) != string(reqHash):
		return nil, ErrKeyReused
	case !done:
		return nil, ErrInProgress
	}
	if result == nil {
		result = []byte{}
	}
	return result, nil
}

// FinishIdempotent implements Storage.
func (s *SQLite) FinishIdempotent(ctx context.Context, owner, key string, result []byte) error {
	res, err := s.db.ExecContext(ctx, `UPDATE idempotency SET result=?, done=1 WHERE owner=? AND key=?`, result, owner, key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AbortIdempotent implements Storage.
func (s *SQLite) AbortIdempotent(ctx context.Context, owner, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM idempotency WHERE owner=? AND key=? AND done=0`, owner, key)
	return err
}
