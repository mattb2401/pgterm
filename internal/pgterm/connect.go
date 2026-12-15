package pgterm

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"strconv"
	"strings"

	"github.com/lib/pq"
)

type Connection struct {
	// Host of the intended database, default localhost
	Host string
	// Port of the intended database, default is 5432
	Port int
	// Username of the database
	Username string
	// Password of the database
	Password string
	// Database name
	Database string
	// SSLConfig defines TLS Credentials if required
	SSLConfig SSLConfig
}

type SSLConfig struct {
	// Postgres ssl modes
	// verify-ca gets to validate the server, does not validate the hostname but requires CA
	// verify-full validates sever, hostname and requires CA
	// Production recommends verify-full
	SSLMode string
	// SSL public certificate. This will be used to prove identity to the Postgres Server
	SSLCert string
	// SSL Certificate Key contains the key that matches the SSLCert
	SSLKey string
	// Trusted root certificate used the client to verify the postgres server certificate.
	SSLRootCert string
}

// InitiateConnection initiates a new postgres connection with the postgres server.
func InitiateConnection(conn *Connection) (*sql.DB, error) {
	if len(conn.SSLConfig.SSLMode) <= 0 {
		return conn.Connect()
	} else {
		if conn.SSLConfig.SSLMode == "disable" {
			return conn.Connect()
		} else {
			return conn.ConnectWithSSL()
		}
	}
}

// Connect initiates a database connection
func (c *Connection) Connect() (*sql.DB, error) {
	return openDB(c.dsn() + " sslmode=disable")
}

func (c *Connection) ConnectWithSSL() (*sql.DB, error) {
	return openDB(c.dsn() + dsnParams(
		"sslmode", c.SSLConfig.SSLMode,
		"sslcert", c.SSLConfig.SSLCert,
		"sslkey", c.SSLConfig.SSLKey,
		"sslrootcert", c.SSLConfig.SSLRootCert,
	))
}

// dsn returns the connection settings shared by SSL and non-SSL connections.
func (c *Connection) dsn() string {
	return dsnParams(
		"host", c.Host,
		"port", strconv.Itoa(c.Port),
		"user", c.Username,
		"password", c.Password,
		"dbname", c.Database,
	)
}

// dsnParams formats key/value pairs as a connection string. Values are quoted so
// spaces and quotes are safe. Empty values are left out: an unquoted empty value
// would swallow the setting after it.
func dsnParams(pairs ...string) string {
	escape := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	var b strings.Builder
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			fmt.Fprintf(&b, " %s='%s'", pairs[i], escape.Replace(pairs[i+1]))
		}
	}
	return b.String()
}

// openDB opens a database handle limited to a single connection, so that session
// state (search_path, transactions, SET) carries over from one command to the next.
func openDB(dsn string) (*sql.DB, error) {
	connector, err := pq.NewConnector(dsn)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(schemaConnector{connector})
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// schemaConnector selects the session's active schema on every new connection, so
// a reconnect after a dropped connection does not fall back to the server default.
type schemaConnector struct {
	driver.Connector
}

func (c schemaConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := conn.(driver.ExecerContext).ExecContext(ctx, searchPathSQL(session.GetSchema()), nil); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// searchPathSQL returns the statement that makes unqualified names resolve to schema.
func searchPathSQL(schema string) string {
	return "SET search_path TO " + pq.QuoteIdentifier(schema)
}
