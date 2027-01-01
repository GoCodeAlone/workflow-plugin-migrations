package cli

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func newTenantEnsureCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tenant-ensure",
		Short: "Ensure a tenant schema exists in the database",
		Long: `Creates the named PostgreSQL schema if it does not already exist.
Idempotent — safe to run on every deployment before running migrations.
Used as a pre-deploy step in multi-tenant environments where each tenant
has its own schema.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dsn, _ := cmd.Flags().GetString("dsn")
			if dsn == "" {
				dsn = os.Getenv("DATABASE_URL")
			}
			if dsn == "" {
				return fmt.Errorf("no DSN: set --dsn or DATABASE_URL env var")
			}
			schema, _ := cmd.Flags().GetString("schema")
			if schema == "" {
				return fmt.Errorf("--schema is required")
			}
			// pgx's identifier sanitizer drops NUL bytes. Reject invalid names
			// before opening the database rather than allowing an identity alias.
			if !utf8.ValidString(schema) || strings.ContainsRune(schema, 0) {
				return fmt.Errorf("tenant-ensure: invalid schema identifier")
			}

			ctx := cmd.Context()
			if err := ctx.Err(); err != nil {
				return err
			}
			db, err := sql.Open("pgx", dsn)
			if err != nil {
				return &tenantEnsureError{stage: "open database", cause: err}
			}
			defer db.Close() //nolint:errcheck
			// Keep validation, effect, and readback on the same connection.
			// A reconnect/fallback may resolve a different database authority.
			conn, err := db.Conn(ctx)
			if err != nil {
				return &tenantEnsureError{stage: "acquire database connection", cause: err}
			}
			defer conn.Close() //nolint:errcheck

			// pgx sends a no-argument DDL statement using the simple protocol.
			// Its quoting helper operates on Go UTF-8 strings, so a different
			// client encoding could make both DDL and readback address the same
			// incorrectly decoded name. Refuse it before supplying the name.
			var utf8Client bool
			if err := conn.QueryRowContext(ctx,
				`SELECT pg_catalog.current_setting('client_encoding') = 'UTF8'`).Scan(&utf8Client); err != nil {
				return &tenantEnsureError{stage: "client encoding validation", cause: err}
			}
			if !utf8Client {
				return fmt.Errorf("tenant-ensure: client encoding must be UTF8")
			}

			// PostgreSQL silently truncates overlong identifiers. Ask the actual
			// server for its byte limit and the input's server-encoding size;
			// do not assume the default limit or substitute a truncated name.
			var maxBytes, nameBytes int
			if err := conn.QueryRowContext(ctx,
				`SELECT pg_catalog.current_setting('max_identifier_length')::int, pg_catalog.octet_length($1::text)`, schema).
				Scan(&maxBytes, &nameBytes); err != nil {
				return &tenantEnsureError{stage: "identifier validation", cause: err}
			}
			if maxBytes <= 0 || nameBytes <= 0 || nameBytes > maxBytes {
				return fmt.Errorf("tenant-ensure: schema identifier exceeds server limit or is invalid")
			}

			// An identifier is not a query value. Use the pinned pgx SDK's
			// identifier quoting, not Go string quoting or raw concatenation.
			if _, err = conn.ExecContext(ctx,
				"CREATE SCHEMA IF NOT EXISTS "+pgx.Identifier{schema}.Sanitize()); err != nil {
				return &tenantEnsureError{stage: "schema creation", cause: err}
			}

			// IF NOT EXISTS proves only that the named schema exists, not that
			// this command created or owns it. Check the exact name before
			// returning a successful ensure receipt.
			var exists bool
			if err := conn.QueryRowContext(ctx,
				`SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_namespace WHERE nspname::text COLLATE pg_catalog."C" = $1::text)`, schema).
				Scan(&exists); err != nil {
				return &tenantEnsureError{stage: "schema readback", cause: err}
			}
			if !exists {
				return &tenantEnsureError{stage: "schema readback", cause: errors.New("exact schema not observed")}
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Schema %q ensured.\n", schema); err != nil {
				return &tenantEnsureError{stage: "verified receipt output", cause: err}
			}
			return nil
		},
	}
	cmd.Flags().String("dsn", "", "Database connection string (overrides DATABASE_URL)")
	cmd.Flags().String("schema", "", "Tenant schema name to create if absent (required)")
	_ = cmd.MarkFlagRequired("schema")
	return cmd
}

// tenantEnsureError retains cancellation and driver causes without exposing the
// raw DSN, SQL, or provider error text in ordinary command diagnostics.
type tenantEnsureError struct {
	stage string
	cause error
}

func (e *tenantEnsureError) Error() string {
	switch e.stage {
	case "schema creation", "schema readback":
		return "tenant-ensure: schema ensure outcome unverified; inspect database state before retry"
	case "verified receipt output":
		return "tenant-ensure: exact schema verified; receipt output failed"
	default:
		return "tenant-ensure: " + e.stage + " failed"
	}
}

func (e *tenantEnsureError) Unwrap() error { return e.cause }
