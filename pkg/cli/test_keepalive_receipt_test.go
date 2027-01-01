package cli

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/GoCodeAlone/workflow-plugin-migrations/pkg/testharness"
	"github.com/spf13/cobra"
)

// Capture both the injected Cobra output and the former process stdout
// escape. This is a test-only process-global swap; these tests are serial.
func captureMigrationTestCommand(t *testing.T, ctx context.Context, root *cobra.Command) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal("fixture pipe failed")
	}
	defer r.Close()
	done := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- b
	}()
	var output, diagnostics bytes.Buffer
	root.SetOut(&output)
	root.SetErr(&diagnostics)
	original := os.Stdout
	err = func() error {
		os.Stdout = w
		defer func() {
			os.Stdout = original
			_ = w.Close()
		}()
		return root.ExecuteContext(ctx)
	}()
	return output.String() + diagnostics.String() + string(<-done), err
}

func TestMigrationTestKeepAliveReceipt(t *testing.T) {
	if testing.Short() {
		t.Skip("requires isolated postgres")
	}
	for _, tc := range []struct {
		name     string
		badSQL   bool
		cancel   bool
		wantFail bool
	}{
		{name: "safe_success_receipt"},
		{name: "closed_provider_failure", badSQL: true, wantFail: true},
		{name: "cancel_before_setup", cancel: true, wantFail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, err := testharness.New()
			if err != nil {
				if os.Getenv("WORKFLOW_MIGRATE_TEST_DSN") == "" {
					t.Skip("isolated postgres unavailable")
				}
				t.Fatal("configured isolated postgres unavailable")
			}
			defer h.Close(t)
			dir := t.TempDir()
			up := "CREATE TABLE keepalive_fixture (id INT);"
			if tc.badSQL {
				up = "SELECT conformance_synthetic_secret_marker;"
			}
			writeCLISQL(t, dir, "00001_keepalive.sql", "-- +goose Up\n"+up+"\n-- +goose Down\nDROP TABLE IF EXISTS keepalive_fixture;\n")
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			runCtx := ctx
			if tc.cancel {
				var stop context.CancelFunc
				runCtx, stop = context.WithCancel(ctx)
				stop()
			}
			root := NewRoot()
			root.SetArgs([]string{"test", "--keep-alive", "--driver", "goose", "--dsn", h.DSN(), "--source-dir", dir})
			output, err := captureMigrationTestCommand(t, runCtx, root)
			if (err != nil) != tc.wantFail {
				t.Errorf("setup failed = %t, want %t", err != nil, tc.wantFail)
			}
			if tc.cancel && !errors.Is(err, context.Canceled) {
				t.Error("test setup lost cancellation")
			}
			rendered := output
			if err != nil {
				rendered += err.Error()
			}
			if strings.Contains(rendered, "postgres://") || strings.Contains(rendered, "postgresql://") ||
				strings.Contains(rendered, h.DSN()) || strings.Contains(rendered, "conformance_synthetic_secret_marker") {
				t.Error("migration test command exposed connection or SQL data")
			}
			if !tc.wantFail && !strings.Contains(output, "Reuse the database connection configuration you supplied") {
				t.Error("successful setup did not return safe connection reuse instructions")
			}

			db, err := sql.Open("pgx", h.DSN())
			if err != nil {
				t.Fatal("fixture readback open failed")
			}
			defer db.Close()
			var present bool
			if err := db.QueryRowContext(ctx, "SELECT to_regclass('keepalive_fixture') IS NOT NULL").Scan(&present); err != nil {
				t.Fatal("fixture readback failed")
			}
			if present != !tc.wantFail {
				t.Errorf("fixture table present = %t, want %t", present, !tc.wantFail)
			}
		})
	}
}
