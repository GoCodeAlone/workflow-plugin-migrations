package goose_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/GoCodeAlone/workflow/interfaces"

	goosedriver "github.com/GoCodeAlone/workflow-plugin-migrations/internal/goose"
	"github.com/GoCodeAlone/workflow-plugin-migrations/pkg/testharness"
)

// The regression drives the actual pinned goose Provider and pgx through the
// existing isolated Postgres schema harness. In CI the explicit service DSN
// is mandatory: an unavailable configured service is not a passing test.
func TestGooseDriver_DownOutcome(t *testing.T) {
	if testing.Short() {
		t.Skip("requires isolated postgres")
	}
	for _, tc := range []struct {
		name       string
		failingSQL bool
		canceled   bool
		want       []string
		wantError  bool
		current    string
		present    [2]bool
	}{
		{
			name: "provider_exhaustion", want: []string{"2", "1"},
		},
		{
			name: "sql_failure_after_confirmed_rollback", failingSQL: true,
			want: []string{"2"}, wantError: true, current: "1", present: [2]bool{true, false},
		},
		{
			name: "canceled_before_rollback", canceled: true,
			wantError: true, current: "2", present: [2]bool{true, true},
		},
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
			down := "DROP TABLE first_table;"
			if tc.failingSQL {
				down = "SELECT goose_synthetic_secret_marker;"
			}
			writeGooseSQL(t, dir, "00001_first.sql", "-- +goose Up\nCREATE TABLE first_table (id INT);\n-- +goose Down\n"+down+"\n")
			writeGooseSQL(t, dir, "00002_second.sql", "-- +goose Up\nCREATE TABLE second_table (id INT);\n-- +goose Down\nDROP TABLE second_table;\n")
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			d := goosedriver.New()
			req := interfaces.MigrationRequest{
				DSN:     h.DSN(),
				Source:  interfaces.MigrationSource{Dir: dir},
				Options: interfaces.MigrationOptions{Steps: 3},
			}
			if _, err := d.Up(ctx, req); err != nil {
				t.Fatal("fixture up failed")
			}
			opCtx := ctx
			if tc.canceled {
				var stop context.CancelFunc
				opCtx, stop = context.WithCancel(ctx)
				stop()
			}
			result, err := d.Down(opCtx, req)
			if (err != nil) != tc.wantError {
				t.Errorf("rollback failure = %t, want %t", err != nil, tc.wantError)
			}
			if tc.canceled && !errors.Is(err, context.Canceled) {
				t.Error("rollback lost context cancellation")
			}
			if err != nil && strings.Contains(err.Error(), "goose_synthetic_secret_marker") {
				t.Error("rollback diagnostic exposed SQL marker")
			}
			if tc.failingSQL && err != nil && !strings.Contains(err.Error(), "1 confirmed migration") {
				t.Error("rollback diagnostic did not distinguish confirmed partial outcome")
			}
			if !reflect.DeepEqual(result.Applied, tc.want) {
				t.Errorf("confirmed rollbacks = %v, want %v", result.Applied, tc.want)
			}
			st, err := d.Status(ctx, req)
			if err != nil || st.Current != tc.current {
				t.Errorf("status current = %q, want %q; failed=%t", st.Current, tc.current, err != nil)
			}

			db, err := sql.Open("pgx", h.DSN())
			if err != nil {
				t.Fatal("fixture readback open failed")
			}
			defer db.Close()
			var first, second bool
			if err := db.QueryRowContext(ctx, "SELECT to_regclass('first_table') IS NOT NULL, to_regclass('second_table') IS NOT NULL").Scan(&first, &second); err != nil {
				t.Fatal("fixture schema readback failed")
			}
			if got := [2]bool{first, second}; got != tc.present {
				t.Errorf("table presence = %v, want %v", got, tc.present)
			}
		})
	}
}
