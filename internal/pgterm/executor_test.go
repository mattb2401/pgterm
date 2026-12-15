package pgterm

import (
	"database/sql"
	"os"
	"testing"
)

// testExecutor connects to PGTERM_TEST_DSN and makes an empty pgterm_test schema active.
func testExecutor(t *testing.T) *Executor {
	t.Helper()
	dsn := os.Getenv("PGTERM_TEST_DSN")
	if dsn == "" {
		t.Skip("PGTERM_TEST_DSN not set")
	}
	session.SetSchema("public")
	db, err := openDB(dsn)
	if err != nil {
		t.Fatal(err)
	}
	e := &Executor{DB: db}
	drop := `DROP SCHEMA IF EXISTS pgterm_test, "pgterm_Test2" CASCADE;`
	t.Cleanup(func() {
		db.Exec("ROLLBACK")
		db.Exec(drop)
		db.Close()
		session.SetSchema("public")
	})
	run(t, e, drop, `CREATE SCHEMA pgterm_test;`, `CREATE SCHEMA "pgterm_Test2";`, `USE SCHEMA pgterm_test;`)
	return e
}

func run(t *testing.T, e *Executor, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		if _, _, err := e.Execute(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func queryString(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	var got string
	if err := db.QueryRow(query).Scan(&got); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return got
}

func TestStatementsUseActiveSchema(t *testing.T) {
	e := testExecutor(t)
	run(t, e,
		`create table if not exists t (id int primary key, name text);`,
		`insert into t values (1, 'a   b'), (2, 'gone');`,
		`insert into t values (1, 'x') on conflict (id) do update set id = 3;`,
		`delete from t where id = 2;`,
		`select * from (select id from t) x;`,
		`alter table t add column n int;`,
	)
	if got := queryString(t, e.DB, `SELECT string_agg(id || ':' || name, ',') FROM pgterm_test.t`); got != "3:a   b" {
		t.Errorf("table contents = %q", got)
	}
}

func TestUseSchemaQuotedName(t *testing.T) {
	e := testExecutor(t)
	run(t, e, `USE SCHEMA "pgterm_Test2";`, `create table t (id int);`, `select * from "pgterm_Test2".t;`)
}

func TestSchemaSurvivesRollback(t *testing.T) {
	e := testExecutor(t)
	run(t, e, `BEGIN;`, `USE SCHEMA "pgterm_Test2";`, `ROLLBACK;`)
	if got := queryString(t, e.DB, `SELECT current_schema()`); got != session.GetSchema() {
		t.Errorf("server schema = %q, prompt shows %q", got, session.GetSchema())
	}
}

func TestSchemaSurvivesReconnect(t *testing.T) {
	e := testExecutor(t)
	before := queryString(t, e.DB, `SELECT pg_backend_pid()`)
	e.DB.Exec(`SELECT pg_terminate_backend(pg_backend_pid())`)
	if after := queryString(t, e.DB, `SELECT pg_backend_pid()`); after == before {
		t.Fatal("expected a new connection")
	}
	if got := queryString(t, e.DB, `SELECT current_schema()`); got != "pgterm_test" {
		t.Errorf("schema after reconnect = %q", got)
	}
}
