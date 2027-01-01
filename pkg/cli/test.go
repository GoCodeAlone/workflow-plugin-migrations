package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/GoCodeAlone/workflow-plugin-migrations/pkg/conformance"
	"github.com/GoCodeAlone/workflow-plugin-migrations/pkg/driver"
)

func newTestCmd(registry *driver.Registry) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "test",
		Short: "Run full-cycle and checkpoint migration tests",
		Long: `Run migration conformance tests against the configured database.

Verifies Up/Down/Status correctness with two scenarios:
  full-cycle:  Up all → assert no pending → Down all → assert clean state
  checkpoint:  Up all → Down 1 → assert 1 pending and current changed

Use --keep-alive to apply all migrations for integration test setup.
Reuse the connection configuration already supplied to this command; no
connection string or credentials are printed.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d, req, err := buildRunnerAndRequest(cmd, registry)
			if err != nil {
				return err
			}
			keepAlive, _ := cmd.Flags().GetBool("keep-alive")
			ctx := cmd.Context()
			runner := conformance.NewRunner(req.DSN, req.Source.Dir, d)

			if keepAlive {
				if err := runner.Setup(ctx); err != nil {
					return &testSetupError{cause: err}
				}
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), "Migrations applied. Reuse the database connection configuration you supplied."); err != nil {
					return fmt.Errorf("migration test setup completed, but receipt output failed")
				}
				return nil
			}

			results := runner.Run(ctx)
			pass, fail := 0, 0
			for _, r := range results {
				if r.Err != nil {
					// Driver errors can include SQL and connection data. The
					// console report names the failed case, not raw provider text.
					if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "FAIL  %s: inspect isolated test target\n", r.Name); err != nil {
						return fmt.Errorf("migration tests: failure report output failed")
					}
					fail++
				} else {
					if _, err := fmt.Fprintf(cmd.OutOrStdout(), "PASS  %s\n", r.Name); err != nil {
						return fmt.Errorf("migration tests: result output failed")
					}
					pass++
				}
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "\n%d passed, %d failed\n", pass, fail); err != nil {
				return fmt.Errorf("migration tests: summary output failed")
			}
			if fail > 0 {
				return fmt.Errorf("migration tests: %d failure(s)", fail)
			}
			return nil
		},
	}
	sharedFlags(cmd)
	cmd.Flags().Bool("keep-alive", false,
		"Apply all migrations and print a noncredential setup receipt (reuse supplied connection configuration)")
	return cmd
}

// testSetupError preserves typed failure and cancellation while preventing
// the CLI from formatting provider SQL or credential-bearing connection text.
type testSetupError struct {
	cause error
}

func (e *testSetupError) Error() string {
	return "migration test setup incomplete; inspect isolated test target before retry"
}

func (e *testSetupError) Unwrap() error { return e.cause }
