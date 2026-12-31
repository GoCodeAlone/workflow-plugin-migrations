# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Public `pkg/runner.New` and `driver.NewDefaultRegistry` for ordered in-process
  migrations with explicit requests, caller context, operation timeouts, typed
  results, and injected output. Runner diagnostics redact connection credentials
  and are limited to 4 KiB.
- Ordinary migration CLI commands use the same runner with command context and
  output instead of process-global test hooks; `--timeout` bounds operations.

- `up --up-if-clean` flag: makes the `up` subcommand idempotent in deploy CMDs. Same
  effect as plain `up` when no migrations are pending (exits 0 with an informative
  message); the difference is that the flag is now accepted by cobra. Resolves
  GoCodeAlone/core-dump#150 where deploy CMDs passing `--up-if-clean` to `up` were
  rejected by cobra in v0.3.6 because the flag was only registered on `repair-dirty`.
- `workflow-migrate force <version>` for force-setting the recorded golang-migrate version after dirty or manual repair workflows.
- `workflow-migrate repair-dirty` for guarded dirty migration metadata repair. It requires an exact dirty-version match, an explicit force target, and typed confirmation before metadata is changed, with optional `--then-up` to continue applying pending migrations after repair. `--up-if-clean` makes the command idempotent in deploy configs by running normal `up` when the database is already clean, and implies `--then-up`.
- `workflow-migrate validate-upgrade` for applying baseline migrations and then candidate migrations against the same database, catching upgrade-path failures that fresh-database migration tests miss.

### Fixed

- Upgrade pgx from v5.10.0 to v5.14.1 for upstream security fixes. The
  PostgreSQL support floor is now 15; native CI targets 16. PostgreSQL URI
  query `+` is literal (encode spaces as `%20`); implicit-system-root
  `verify-ca` now validates the server host name. See [installation
  compatibility](README.md#install).

- Native golang-migrate operations propagate caller cancellation through
  connection establishment, SQL, and advisory-lock waits. PostgreSQL receives a
  cancel request; failed initialization closes its reserved connection.
- Atlas revision-table and library initialization use the operation context;
  the timeout flag is limited to the four runner-backed CLI commands.
- Status retains the dirty nil-version marker after failed rollback of the first
  migration instead of reporting a clean database.

- External SDK CLI dispatch accepts the leading `db-migrate` command supplied by
  wfctl instead of interpreting it as an unknown nested command.

- Atlas Executor panic recovery: `Up()` and `Status()` in the atlas driver now wrap
  calls into `ariga.io/atlas/sql/migrate.(*Executor).*` with `defer recover()` so an
  upstream-library panic (`runtime error: index out of range [0] with length 0` observed
  in GoCodeAlone/workflow#513) becomes a wrapped error instead of killing the process. The
  error message includes the phase name (`atlas-execute panic`, `atlas-pending panic`) so
  callers can identify which atlas operation panicked. Root-cause investigation of the
  upstream atlas bug is still open; this is the defensive fix.

## [0.3.1] - 2026-04-24

### Fixed

- **P0: golang-migrate driver panics on timestamp-based migration versions** — `collectApplied(before, after uint)` pre-allocated `make([]string, 0, after-before)`, assuming sequential version numbers. BMW uses timestamp-based versions (e.g. `20240101000001`), so `after-before = 2×10¹³` → `makeslice: cap out of range` panic. **`v0.3.0` is defective and should not be used with timestamp-based migrations.** The fix replaces the integer-range loops in `Up()` and `Down()` with file-system source walking (the same pattern already used by `listPendingVersions`). New shared helper: `versionsInRange(dir, lo, hi, loNil)`.

### Added

- **`migrations-ci.yml` GHA workflow** — runs `workflow-migrate up` + `down` against ephemeral Postgres:16 on every PR touching migration driver code, using timestamp-based fixture migrations. This is the prevention mechanism that would have caught v0.3.0's panic before release.
- **`.golangci.yml`** — adds golangci-lint v2 config (previously absent) with errcheck exclusions for idiomatic `defer .Close()` patterns.

## [0.3.0] - 2026-04-24

### Added

- **Official `workflow-migrate` Docker image published to GHCR** — each release now builds and pushes `ghcr.io/gocodealone/workflow-migrate:{version}` (multi-arch: linux/amd64 + linux/arm64). Pre-release tags (containing `-`) are versioned only; stable releases also push `:latest`. Image uses the existing distroless/static base with a non-root user and no shell. BMW and other consumers can reference the image directly without cloning and building from source.

## [0.2.0] - 2026-04-15

### Added

- Atlas driver (`workflow-plugin-atlas-migrate`) for schema-as-code migrations
- `workflow-atlas-migrate` lint tool standalone binary
- Atlas plugin binary and release artifacts
- `cmd/workflow-migrate/Dockerfile` for building standalone migration runner image

## [0.1.0] - 2026-04-01

### Added

- Initial release: `workflow-plugin-migrations` plugin binary
- golang-migrate and goose drivers
- Module types and pipeline steps
- Conformance test suite
- `workflow-migrate` standalone binary for pre-deploy jobs
