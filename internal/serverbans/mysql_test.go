package serverbans

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/trapcat-net/trapcat/internal/config"
)

// TestMySQL needs a database that it may write to:
//
//	TRAPCAT_TEST_MYSQL=127.0.0.1:3306 go test ./internal/serverbans
//
// with the user root, no password and an empty database trapcat_test.
func TestMySQL(t *testing.T) {
	addr := os.Getenv("TRAPCAT_TEST_MYSQL")
	if addr == "" {
		t.Skip("set TRAPCAT_TEST_MYSQL to test with a database")
	}
	db, err := sql.Open("mysql", "root@tcp("+addr+")/trapcat_test?multiStatements=true")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DROP TABLE IF EXISTS bans, players;
		CREATE TABLE players (id INT PRIMARY KEY AUTO_INCREMENT, name VARCHAR(24)) CHARSET latin1;
		CREATE TABLE bans (id INT PRIMARY KEY AUTO_INCREMENT, who VARCHAR(24), ip VARCHAR(16), admin VARCHAR(24), reason VARCHAR(60),
			at INT, until INT, arena VARCHAR(16) NOT NULL DEFAULT '') CHARSET latin1;
		INSERT INTO players (id, name) VALUES (77, 'Tom');
		INSERT INTO bans (who, ip, admin, reason, at, until, arena) VALUES ('Tom', '203.0.113.7', 'Admin1', CONCAT('ch', 0xE4, 'ting'), 1798300000, 0, ''),
			('Eve__', '203.0.113.8', 'Admin1', '', 1798300000, 1798386400, ''), ('Bob', '203.0.113.9', '', '', 0, 0, 'race'), ('Ann', '', '', '', 0, 0, '')`)

	open := func(query string) Source {
		t.Helper()
		src, err := Open(config.ServerBans{MySQL: config.MySQL{Address: addr, User: "root", Database: "trapcat_test", Query: query}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = src.Close() })
		return src
	}
	src := open(`SELECT b.ip AS ip, TRIM(TRAILING '__' FROM b.who) AS name, p.id AS account, b.reason AS reason,
		b.admin AS banned_by, b.at AS banned_at, b.until AS expires FROM bans b LEFT JOIN players p ON p.name = b.who WHERE b.arena = ''`)
	r, changed, err := src.Read(t.Context())
	if err != nil || !changed || len(r.Bans) != 2 || r.Skipped != 1 {
		t.Fatalf("got %+v %v %v", r, changed, err)
	}
	if b := r.Bans[0]; b.Names[0] != "Tom" || len(b.ClientIDs) != 1 || b.Reason != "chäting" || b.By != "Admin1" || b.Created.Unix() != 1798300000 || !b.Expires.IsZero() {
		t.Errorf("got %+v", b)
	}
	if b := r.Bans[1]; b.Names[0] != "Eve" || len(b.ClientIDs) != 0 || b.Expires.Unix() != 1798386400 {
		t.Errorf("got %+v", b)
	}
	exec(`DELETE FROM bans WHERE who = 'Tom'`)
	if r, _, err := src.Read(t.Context()); err != nil || len(r.Bans) != 1 {
		t.Errorf("after an unban: got %+v %v", r, err)
	}

	for query, want := range map[string]string{
		"SELECT ip, who FROM bans":     `column "who"`,
		"SELECT who AS name FROM bans": "column named ip",
		"SELECT ip FROM nothing":       "nothing",
	} {
		if _, _, err := open(query).Read(t.Context()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", query, err, want)
		}
	}
	// Even a user who may write cannot change anything.
	exec(`DROP FUNCTION IF EXISTS wipe; CREATE FUNCTION wipe() RETURNS INT MODIFIES SQL DATA BEGIN DELETE FROM bans; RETURN 1; END`)
	if _, _, err := open("SELECT wipe() AS ip").Read(t.Context()); err == nil || !strings.Contains(err.Error(), "READ ONLY") {
		t.Errorf("got %v, want a refusal", err)
	}
}
