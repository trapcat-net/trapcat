package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
)

func (s *SQLite) RecordAttempt(ctx context.Context, a Attempt) error {
	if !a.IP.IsValid() {
		return errors.New("store: attempt needs a valid IP")
	}
	reasons, err := json.Marshal(a.Reasons)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	last := a.Last.UnixNano()
	if a.ClientID != "" {
		// The user was checked before the login, without an ID. That is the
		// same visit, so this entry takes over that one.
		where := ` WHERE ip = ? AND service = ? AND name = ? AND client_id = '' AND last >= ?`
		blank := []any{a.IP.Unmap().String(), a.Service, a.Name, a.Last.Add(-sameVisit).UnixNano()}
		if _, err := tx.ExecContext(ctx, `UPDATE OR IGNORE attempts SET client_id = ?, tries = tries - 1`+where,
			append([]any{string(a.ClientID)}, blank...)...); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM attempts`+where, blank...); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO attempts (ip, service, name, client_id, action, score, reasons, first, last, tries)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
		 ON CONFLICT (ip, service, name, client_id) DO UPDATE SET action = excluded.action,
			score = excluded.score, reasons = excluded.reasons, last = excluded.last, tries = tries + 1`,
		a.IP.Unmap().String(), a.Service, a.Name, string(a.ClientID), a.Action, a.Score, string(reasons), last, last); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM attempts WHERE id IN (SELECT id FROM attempts ORDER BY last DESC, id DESC LIMIT -1 OFFSET ?)`,
		MaxAttempts); err != nil {
		return err
	}
	return tx.Commit()
}

const attemptQuery = `SELECT id, ip, service, name, client_id, action, score, reasons, first, last, tries FROM attempts`

func (s *SQLite) Attempts(ctx context.Context, limit int) ([]Attempt, error) {
	return s.queryAttempts(ctx, attemptQuery+` ORDER BY last DESC, id DESC LIMIT ?`, limit)
}

func (s *SQLite) Attempt(ctx context.Context, id int64) (Attempt, error) {
	found, err := s.queryAttempts(ctx, attemptQuery+` WHERE id = ?`, id)
	if err != nil {
		return Attempt{}, err
	}
	if len(found) == 0 {
		return Attempt{}, ErrNotFound
	}
	return found[0], nil
}

func (s *SQLite) queryAttempts(ctx context.Context, query string, args ...any) ([]Attempt, error) {
	rows, err := s.reads.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Attempt{}
	for rows.Next() {
		var (
			a                     Attempt
			ip, clientID, reasons string
			first, last           int64
		)
		if err := rows.Scan(&a.ID, &ip, &a.Service, &a.Name, &clientID, &a.Action, &a.Score, &reasons, &first, &last, &a.Tries); err != nil {
			return nil, err
		}
		if a.IP, err = parseStoredIP(ip); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(reasons), &a.Reasons); err != nil {
			return nil, fmt.Errorf("store: bad reasons in attempt %d: %w", a.ID, err)
		}
		a.ClientID = identity.ClientID(clientID)
		a.First, a.Last = time.Unix(0, first).UTC(), time.Unix(0, last).UTC()
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *SQLite) DeleteAttempts(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM attempts WHERE last < ?`, before.UnixNano())
	return err
}
