package serverbans

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/trapcat-net/trapcat/internal/config"
)

// queryTimeout is how long the database may take to answer.
const queryTimeout = 10 * time.Second

// columns are what the query may return. Only the IP is required.
var columns = []string{"ip", "name", "account", "reason", "banned_by", "banned_at", "expires"}

type mysqlSource struct {
	db    *sql.DB
	query string
	name  string
}

func openMySQL(cfg config.MySQL) (Source, error) {
	c := mysql.NewConfig()
	c.Net, c.Addr = "tcp", cfg.Address
	c.User, c.Passwd, c.DBName = cfg.User, cfg.Password, cfg.Database
	c.Timeout, c.ReadTimeout, c.WriteTimeout = queryTimeout, queryTimeout, queryTimeout
	c.Logger = &mysql.NopLogger{} // errors are returned as well
	conn, err := mysql.NewConnector(c)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(conn)
	db.SetMaxOpenConns(1)
	return &mysqlSource{db: db, query: cfg.Query, name: "mysql " + cfg.Address + "/" + cfg.Database}, nil
}

func (m *mysqlSource) String() string { return m.name }

func (m *mysqlSource) Close() error { return m.db.Close() }

func (m *mysqlSource) Read(ctx context.Context) (Result, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	// In a read-only transaction the database refuses every change, even
	// if the user is allowed to make changes.
	tx, err := m.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Result{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, m.query)
	if err != nil {
		return Result{}, false, err
	}
	defer func() { _ = rows.Close() }()
	r, err := readRows(rows)
	return r, err == nil, err
}

func readRows(rows *sql.Rows) (Result, error) {
	names, err := rows.Columns()
	if err != nil {
		return Result{}, err
	}
	for i, n := range names {
		names[i] = strings.ToLower(n)
		if !slices.Contains(columns, names[i]) {
			return Result{}, fmt.Errorf("the query returns a column %q; use AS to name it one of %s", n, strings.Join(columns, ", "))
		}
	}
	if !slices.Contains(names, "ip") {
		return Result{}, errors.New("the query must return a column named ip")
	}
	var r Result
	values, targets := make([]sql.NullString, len(names)), make([]any, len(names))
	for i := range values {
		targets[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil {
			return Result{}, err
		}
		row := map[string]string{}
		for i, n := range names {
			row[n] = values[i].String
		}
		e := entry{ip: row["ip"], name: row["name"], account: row["account"], reason: row["reason"], by: row["banned_by"]}
		if e.created, err = parseTime(row["banned_at"]); err != nil {
			return Result{}, fmt.Errorf("column banned_at: %w", err)
		}
		if e.expires, err = parseTime(row["expires"]); err != nil {
			return Result{}, fmt.Errorf("column expires: %w", err)
		}
		if err := r.add(e); err != nil {
			return Result{}, err
		}
	}
	return r, rows.Err()
}

// parseTime reads a Unix time or a date. Nothing, 0 and negative numbers
// mean that there is none, which for the end of a ban is forever.
func parseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "0000-00-00") {
		return time.Time{}, nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n <= 0 {
			return time.Time{}, nil
		}
		if n > 100_000_000_000 {
			return time.Time{}, fmt.Errorf("%q is not a Unix time in seconds", s)
		}
		return time.Unix(n, 0).UTC(), nil
	}
	for _, layout := range []string{time.DateTime, time.DateOnly} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is neither a Unix time nor a date", s)
}
