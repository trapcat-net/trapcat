package config

import (
	"errors"
	"fmt"
	"net"
	"strings"
)

// ServerBans says where the game server keeps the bans that it makes with
// its own ban system, so that trapcat knows about them. Trapcat only reads.
type ServerBans struct {
	File         string `yaml:"file"` // the server's own ban list file
	MySQL        MySQL  `yaml:"mysql"`
	EverySeconds int    `yaml:"every_seconds"` // how often to look for changes
}

// MySQL is a MySQL or MariaDB database, and the query that returns the bans.
type MySQL struct {
	Address  string `yaml:"address"` // host:port
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	Database string `yaml:"database"`
	Query    string `yaml:"query"` // its columns are described in docs/server-bans.md
}

func (m MySQL) enabled() bool { return m.Query != "" || m.User != "" || m.Database != "" }

// Enabled reports whether there is a place to read bans from.
func (s ServerBans) Enabled() bool { return s.File != "" || s.MySQL.enabled() }

func (s ServerBans) validate() []error {
	if !s.Enabled() {
		return nil
	}
	var errs []error
	if s.EverySeconds < 1 || s.EverySeconds > 3600 {
		errs = append(errs, fmt.Errorf("server_bans.every_seconds: %d is out of range 1-3600", s.EverySeconds))
	}
	if !s.MySQL.enabled() {
		return errs
	}
	if s.File != "" {
		errs = append(errs, errors.New("server_bans: use either file or mysql, not both"))
	}
	if _, _, err := net.SplitHostPort(s.MySQL.Address); err != nil {
		errs = append(errs, fmt.Errorf("server_bans.mysql.address: %q must be host:port, for example 127.0.0.1:3306", s.MySQL.Address))
	}
	if s.MySQL.User == "" || s.MySQL.Database == "" {
		errs = append(errs, errors.New("server_bans.mysql: user and database are required"))
	}
	if words := strings.Fields(s.MySQL.Query); len(words) == 0 || !strings.EqualFold(words[0], "select") {
		errs = append(errs, errors.New("server_bans.mysql.query: must be a SELECT, see docs/server-bans.md"))
	}
	return errs
}
