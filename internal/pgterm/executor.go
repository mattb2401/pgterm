package pgterm

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/olekukonko/tablewriter"
	"github.com/olekukonko/tablewriter/renderer"
	"github.com/olekukonko/tablewriter/tw"
)

// Executor is responsible for parsing and executing user input SQL/commands against the database.
type Executor struct {
	DB *sql.DB // Active database connection
}

// Execute parses user input and executes it. Unqualified table names are resolved
// by PostgreSQL through search_path, so the SQL itself is never rewritten.
// It handles both SQL commands and internal pseudo-commands like SHOW, USE, etc.
func (e *Executor) Execute(input string) (string, bool, error) {
	tokens := strings.Fields(input)
	if len(tokens) <= 0 {
		return "", false, fmt.Errorf("unsupported command")
	}

	// Interpret the input command to determine its SQL equivalent and metadata.
	sql, executable, promptResetRequired, err := e.intepretCommand(input)
	if err != nil {
		return "", promptResetRequired, err
	}

	// Non-executable commands (e.g., "USE SCHEMA x") may change session state only.
	if !executable {
		return sql, promptResetRequired, err
	}

	_, err = confirmIfNoWhere(sql)
	if err != nil {
		return "", promptResetRequired, err
	}

	// Execute the SQL query.
	sqlFields := strings.Fields(sql)
	if strings.EqualFold(sqlFields[0], "SELECT") {
		now := time.Now()
		rows, err := e.DB.Query(sql)
		if err != nil {
			return "", promptResetRequired, err
		}
		timeDif := time.Since(now).Seconds()
		defer rows.Close()
		// Prepare the table writer for rendering output as markdown.
		columns, _ := rows.Columns()
		table := tablewriter.NewTable(os.Stdout, tablewriter.WithRenderer(renderer.NewMarkdown(
			tw.Rendition{
				Settings: tw.Settings{Separators: tw.Separators{BetweenRows: tw.On}},
				Borders:  tw.Border{Top: tw.On, Bottom: tw.On},
			},
		)), tablewriter.WithConfig(tablewriter.Config{
			Row: tw.CellConfig{
				Alignment: tw.CellAlignment{Global: tw.AlignLeft}, // Left-align row data
			},
			Header: tw.CellConfig{
				Formatting: tw.CellFormatting{AutoFormat: tw.Off},
				Alignment:  tw.CellAlignment{Global: tw.AlignLeft},
			},
			Footer: tw.CellConfig{
				Alignment: tw.CellAlignment{Global: tw.AlignRight},
			},
		}))

		// Setup containers for scanning row values.
		values := make([]interface{}, len(columns))
		pointers := make([]interface{}, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}

		table.Header(columns)
		rowCount := 0
		// Read and format each row
		for rows.Next() {
			if err := rows.Scan(pointers...); err != nil {
				return "", promptResetRequired, err
			}
			row := make([]string, len(columns))
			for i, val := range values {
				if val == nil {
					row[i] = "NULL"
				} else {
					switch v := val.(type) {
					case []byte:
						row[i] = string(v)
					default:
						row[i] = fmt.Sprintf("%v", v)
					}
				}
			}
			rowCount++
			table.Append(row)
		}
		table.Render()
		return fmt.Sprintf("\n%d rows returned in set (%.3f Sec)", rowCount, timeDif), promptResetRequired, nil
	} else {
		res, err := e.DB.Exec(sql)
		if err != nil {
			return "", promptResetRequired, err
		}
		// Ending a transaction can undo a USE SCHEMA made inside it, so select the
		// schema again to keep it in line with the one shown in the prompt.
		switch strings.TrimSuffix(strings.ToUpper(sqlFields[0]), ";") {
		case "ROLLBACK", "ABORT", "COMMIT", "END":
			if _, err := e.DB.Exec(searchPathSQL(session.GetSchema())); err != nil {
				return "", promptResetRequired, err
			}
		}
		affected, _ := res.RowsAffected()
		return fmt.Sprintf("%d rows affected\n", affected), promptResetRequired, nil
	}
}

// intepretCommand parses pseudo-SQL commands like SHOW, USE, DESCRIBE, etc.,
// and returns the equivalent SQL, execution flags, and session state instructions.
func (e *Executor) intepretCommand(cmd string) (string, bool, bool, error) {
	tokens := strings.Fields(cmd)
	if len(tokens) == 0 {
		return "", false, false, fmt.Errorf("error: missing command")
	}
	mainCmd := strings.ToUpper(tokens[0])

	switch mainCmd {
	case "SHOW":
		if len(tokens) < 2 {
			return "", false, false, fmt.Errorf("missing argument for SHOW")
		}
		subCmd := strings.TrimSuffix(strings.ToUpper(tokens[1]), ";")
		switch subCmd {
		case "SCHEMAS", "schemas":
			return "SELECT schema_name FROM information_schema.schemata;", true, false, nil
		case "TABLES", "tables":
			return fmt.Sprintf("SELECT tablename FROM pg_tables WHERE schemaname = '%s';", session.ActiveSchema), true, false, nil
		case "DATABASES", "databases":
			return "SELECT datname FROM pg_database WHERE datistemplate = false;", true, false, nil
		case "CREATE", "create":
			if len(tokens) < 4 {
				return "", false, false, fmt.Errorf("missing argument for SHOW CREATE TABLE")
			}
			table := strings.TrimSuffix(tokens[3], ";")
			return fmt.Sprintf(`
        SELECT 'CREATE TABLE ' || relname || E'\n(\n' ||
        string_agg(
          '  ' || column_name || ' ' || data_type ||
          CASE WHEN character_maximum_length IS NOT NULL
               THEN '(' || character_maximum_length || ')'
          ELSE ''
          END ||
          CASE WHEN is_nullable = 'NO' THEN ' NOT NULL' ELSE '' END,
          E',\n'
        )
        || E'\n);' as create_table
        FROM information_schema.columns c
        JOIN pg_class t ON c.table_name = t.relname
        WHERE table_schema = '%s'
          AND table_name = '%s'
        GROUP BY relname;
    `, session.ActiveSchema, table), true, false, nil
		}

	case "DESCRIBE", "DESC":
		if len(tokens) < 2 {
			return "", false, false, fmt.Errorf("DESCRIBE needs a table name")
		}
		table := strings.TrimSuffix(tokens[1], ";")
		return fmt.Sprintf(`
            SELECT column_name, data_type, is_nullable
            FROM information_schema.columns
            WHERE table_schema = '%s' AND table_name = '%s';`, session.GetSchema(), table), true, false, nil
	case "USE", "use":
		if len(tokens) < 3 {
			return "", false, false, fmt.Errorf("missing argument for USE")
		}
		subCmd := strings.ToUpper(tokens[1])
		name := strings.TrimSuffix(tokens[2], ";")
		switch subCmd {
		case "SCHEMA":
			// As in PostgreSQL, names fold to lower case unless quoted.
			if len(name) > 2 && strings.HasPrefix(name, `"`) && strings.HasSuffix(name, `"`) {
				name = name[1 : len(name)-1]
			} else {
				name = strings.ToLower(name)
			}
			if _, err := e.DB.Exec(searchPathSQL(name)); err != nil {
				return "", false, false, err
			}
			session.SetSchema(name)
			return fmt.Sprintf("Schema changed to %s", session.ActiveSchema), false, true, nil
		default:
			return "", false, false, fmt.Errorf("Missing argument for USE")
		}
	case "CREATE":
		if len(tokens) < 3 {
			return "", false, false, fmt.Errorf("missing argument for CREATE")
		}
		return cmd, true, false, nil
	case "ALTER":
		if len(tokens) < 3 {
			return "", false, false, fmt.Errorf("missing argument for ALTER")
		}
		return cmd, true, false, nil
	default:
		// Pass anything else through to the database unchanged
		return cmd, true, false, nil
	}
	return "", false, false, fmt.Errorf("unsupported command: %s", cmd)
}
