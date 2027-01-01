package cli

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/GoCodeAlone/workflow-plugin-migrations/pkg/testharness"
	"github.com/jackc/pgx/v5"
)

// Test the real registered tenant command through pgx and an isolated local
// PostgreSQL fixture. All candidate names are derived from the harness-owned
// unique schema; the old incorrect aliases are also checked and cleaned.
func TestTenantEnsureExactIdentifier(t *testing.T) {
	if testing.Short() {
		t.Skip("requires isolated postgres")
	}
	h, err := testharness.New()
	if err != nil {
		if os.Getenv("WORKFLOW_MIGRATE_TEST_DSN") == "" {
			t.Skip("isolated postgres unavailable")
		}
		t.Fatal("configured isolated postgres unavailable")
	}
	defer h.Close(t)
	db, err := sql.Open("pgx", h.DSN())
	if err != nil {
		t.Fatal("fixture open failed")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var base string
	var maxBytes int
	var clientEncoding string
	if err := db.QueryRowContext(ctx, "SELECT current_schema(), current_setting('max_identifier_length')::int, current_setting('client_encoding')").Scan(&base, &maxBytes, &clientEncoding); err != nil {
		t.Fatal("fixture identity query failed")
	}
	if !strings.HasPrefix(base, "wfm_test_") || len(base)+22 >= maxBytes || clientEncoding != "UTF8" {
		t.Fatal("fixture schema identity or identifier budget unavailable")
	}

	normal := base + "_MixedCase"
	quoted := base + "_q\"; SELECT 1; --"
	quoteAlias := base + "_q\\"
	nul := base + "_bad\x00name"
	nulAlias := base + "_bad\\x00name"
	longPrefix := base + "_long_"
	longName := longPrefix + strings.Repeat("x", maxBytes+1-len(longPrefix))
	longAlias := longName[:maxBytes]
	canceledName := base + "_cancel"
	utf8Name := base + "_utf8_é"
	latinName := base + "_latin_é"
	latinAlias := base + "_latin_Ã©"
	allNames := []string{normal, quoted, quoteAlias, nulAlias, longAlias, canceledName, utf8Name, latinName, latinAlias}

	exists := func(ctx context.Context, name string) (bool, error) {
		var present bool
		err := db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_namespace WHERE nspname::text COLLATE pg_catalog."C" = $1::text)`, name).Scan(&present)
		return present, err
	}
	for _, name := range allNames {
		if present, err := exists(ctx, name); err != nil || present {
			t.Fatal("fixture does not own an empty unique schema-name namespace")
		}
	}
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for _, name := range allNames {
			// Drop only exact, prechecked unique empty fixture names.
			if _, err := db.ExecContext(cleanupCtx, "DROP SCHEMA IF EXISTS "+pgx.Identifier{name}.Sanitize()); err != nil {
				t.Error("fixture cleanup failed")
				continue
			}
			if present, err := exists(cleanupCtx, name); err != nil || present {
				t.Error("fixture cleanup absence unverified")
			}
		}
	}()

	run := func(ctx context.Context, dsn, name string) error {
		cmd := newTenantEnsureCmd()
		cmd.SetArgs([]string{"--dsn", dsn, "--schema", name})
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		return cmd.ExecuteContext(ctx)
	}
	check := func(t *testing.T, name string, want bool) {
		t.Helper()
		if present, err := exists(ctx, name); err != nil || present != want {
			t.Errorf("schema identity presence = %t, want %t; read failed=%t", present, want, err != nil)
		}
	}

	t.Run("normal_and_idempotent", func(t *testing.T) {
		if err := run(ctx, h.DSN(), normal); err != nil {
			t.Error("ordinary schema ensure failed")
		}
		if err := run(ctx, h.DSN(), normal); err != nil {
			t.Error("repeat schema ensure failed")
		}
		check(t, normal, true)
	})
	t.Run("literal_quoted_identifier", func(t *testing.T) {
		// A benign SELECT in the name must stay part of one quoted
		// identifier and must not create a different truncated/escaped name.
		if err := run(ctx, h.DSN(), quoted); err != nil {
			t.Error("literal quoted schema ensure failed")
		}
		check(t, quoted, true)
		check(t, quoteAlias, false)
	})
	t.Run("nul_refusal", func(t *testing.T) {
		if err := run(ctx, h.DSN(), nul); err == nil {
			t.Error("invalid NUL identifier was accepted")
		}
		check(t, nulAlias, false)
	})
	t.Run("server_limit_refusal", func(t *testing.T) {
		if err := run(ctx, h.DSN(), longName); err == nil {
			t.Error("overlong identifier was accepted")
		}
		check(t, longAlias, false)
	})
	t.Run("canceled_before_effect", func(t *testing.T) {
		canceled, stop := context.WithCancel(ctx)
		stop()
		if err := run(canceled, h.DSN(), canceledName); !errors.Is(err, context.Canceled) {
			t.Error("tenant ensure did not preserve cancellation")
		}
		check(t, canceledName, false)
	})
	t.Run("utf8_literal_name", func(t *testing.T) {
		if err := run(ctx, h.DSN(), utf8Name); err != nil {
			t.Error("valid UTF8 schema name was refused")
		}
		check(t, utf8Name, true)
	})
	t.Run("non_utf8_client_refused_before_effect", func(t *testing.T) {
		u, err := url.Parse(h.DSN())
		if err != nil {
			t.Fatal("fixture connection configuration invalid")
		}
		q := u.Query()
		q.Set("client_encoding", "LATIN1")
		u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
		latinDSN := u.String()
		latinDB, err := sql.Open("pgx", latinDSN)
		if err != nil {
			t.Fatal("fixture LATIN1 connection unavailable")
		}
		defer latinDB.Close()
		var encoding string
		if err := latinDB.QueryRowContext(ctx, "SHOW client_encoding").Scan(&encoding); err != nil || encoding != "LATIN1" {
			t.Fatal("fixture did not establish LATIN1 client encoding")
		}
		if err := run(ctx, latinDSN, latinName); err == nil {
			t.Error("non-UTF8 client encoding accepted")
		}
		check(t, latinName, false)
		check(t, latinAlias, false)
	})
}
