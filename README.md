# workflow-plugin-migrations

> ⚠️ **Experimental** — This plugin compiles and passes its unit tests but has not been validated in any active GoCodeAlone-internal production deployment. Use with caution. Please [open an issue](https://github.com/GoCodeAlone/workflow-plugin-migrations/issues/new) if you adopt it so we can promote it to **verified** status.

Database migration plugin for the workflow engine: golang-migrate + goose + atlas drivers, pre-deploy runner, wfctl db-migrate CLI, static lint tool

## Install

The pgx v5.14.1 driver supports PostgreSQL 15 and newer. The native integration
CI targets PostgreSQL 16; upgrade any PostgreSQL 14 databases before adopting
this release. The Go minimum remains 1.26.5.

PostgreSQL connection URIs use libpq percent-encoding semantics: a literal
`+` in a query parameter is not a space (encode spaces as `%20`). With pgx,
`sslmode=verify-ca` without an explicitly configured root CA now also verifies
the server host name. Do not weaken TLS to work around host name validation.

```sh
wfctl plugin install workflow-plugin-migrations
```

## License

MIT
