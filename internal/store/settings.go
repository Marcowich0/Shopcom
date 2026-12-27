package store

import (
	"errors"
	"time"
)

func scanText(scan func(...any) error) (string, error) {
	var s string
	err := scan(&s)
	return s, err
}

func orEmpty(s string, err error) (string, error) {
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return s, err
}

// Setting returns a stored value, or "" if there is none.
func (t *Tx) Setting(name string) (string, error) {
	return orEmpty(one(t, scanText, `SELECT value FROM settings WHERE name = ?`, name))
}

// SetSetting stores a value; "" removes it.
func (t *Tx) SetSetting(name, value string) error {
	if value == "" {
		return t.exec(`DELETE FROM settings WHERE name = ?`, name)
	}
	return t.exec(`INSERT INTO settings (name, value) VALUES (?, ?) ON CONFLICT DO UPDATE SET value = excluded.value`, name, value)
}

// Key returns an API key, or "" if there is none.
func (t *Tx) Key(name string) (string, error) {
	return orEmpty(one(t, scanText, `SELECT value FROM api_keys WHERE name = ?`, name))
}

// SetKey stores an API key; "" removes it.
func (t *Tx) SetKey(name, value string) error {
	if value == "" {
		return t.exec(`DELETE FROM api_keys WHERE name = ?`, name)
	}
	return t.exec(`INSERT INTO api_keys (name, value) VALUES (?, ?) ON CONFLICT DO UPDATE SET value = excluded.value`, name, value)
}

// Session is a signed-in browser. Only a hash of its token is stored.
type Session struct {
	TokenHash         string
	CreatedAt, SeenAt time.Time
}

func scanSession(scan func(...any) error) (Session, error) {
	var s Session
	err := scan(&s.TokenHash, ms{&s.CreatedAt}, ms{&s.SeenAt})
	return s, err
}

// Session returns the session with that token hash.
func (t *Tx) Session(tokenHash string) (Session, error) {
	return one(t, scanSession, `SELECT token_hash, created_at, seen_at FROM sessions WHERE token_hash = ?`, tokenHash)
}

// AddSession stores s.
func (t *Tx) AddSession(s Session) error {
	return t.exec(`INSERT INTO sessions (token_hash, created_at, seen_at) VALUES (?, ?, ?)`, s.TokenHash, at(s.CreatedAt), at(s.SeenAt))
}

// SeeSession records that a session was used.
func (t *Tx) SeeSession(tokenHash string, seen time.Time) error {
	return t.exec(`UPDATE sessions SET seen_at = ? WHERE token_hash = ?`, at(seen), tokenHash)
}

// DeleteSession removes one session.
func (t *Tx) DeleteSession(tokenHash string) error {
	return t.exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
}

// DeleteOtherSessions removes every session but one.
func (t *Tx) DeleteOtherSessions(tokenHash string) error {
	return t.exec(`DELETE FROM sessions WHERE token_hash <> ?`, tokenHash)
}

// DeleteOldSessions removes the sessions made before created or last used before seen.
func (t *Tx) DeleteOldSessions(created, seen time.Time) error {
	return t.exec(`DELETE FROM sessions WHERE created_at < ? OR seen_at < ?`, at(created), at(seen))
}

// Token is what a program signs in with. Only a hash of it is stored.
type Token struct {
	Name, Hash        string
	CreatedAt, UsedAt time.Time
}

func scanToken(scan func(...any) error) (Token, error) {
	var k Token
	err := scan(&k.Name, &k.Hash, ms{&k.CreatedAt}, ms{&k.UsedAt})
	return k, err
}

const tokenQuery = `SELECT name, token_hash, created_at, used_at FROM tokens `

// Tokens returns every token.
func (t *Tx) Tokens() ([]Token, error) { return list(t, scanToken, tokenQuery+`ORDER BY name`) }

// Token returns the token with that name.
func (t *Tx) Token(name string) (Token, error) {
	return one(t, scanToken, tokenQuery+`WHERE name = ?`, name)
}

// SetToken stores k in place of the one with that name.
func (t *Tx) SetToken(k Token) error {
	return t.exec(`INSERT OR REPLACE INTO tokens (name, token_hash, created_at, used_at) VALUES (?, ?, ?, ?)`, k.Name, k.Hash, at(k.CreatedAt), at(k.UsedAt))
}

// UseToken records that a token was used.
func (t *Tx) UseToken(name string, used time.Time) error {
	return t.exec(`UPDATE tokens SET used_at = ? WHERE name = ?`, at(used), name)
}

// DeleteToken removes a token.
func (t *Tx) DeleteToken(name string) error {
	return t.change(`DELETE FROM tokens WHERE name = ?`, name)
}
