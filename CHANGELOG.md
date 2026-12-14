[English](CHANGELOG.md) · [Русский](CHANGELOG.ru.md)

# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.11.1] - 2026-12-14

### Security
- Build toolchain updated to Go 1.26.12, closing five standard-library
  vulnerabilities reachable from the HTTP uptime checker, web form parsing
  and CSV export (GO-2026-7037, GO-2026-7039, GO-2026-7049, GO-2026-7051,
  GO-2026-7052). No third-party module vulnerabilities were found.

## [1.11.0] - 2026-12-14

### Added
- Deployments are now also recorded automatically from ingest telemetry: the
  first event or transaction of a project carrying a non-empty release
  creates a deployment record for that (environment, version) pair. Its
  `deployed_at` is the moment the server first saw the release (UTC), not the
  moment of the actual rollout, and `url`/`changelog` stay empty until an
  explicit `POST /api/v1/{project}/deployments` fills them in. Repeated
  events with the same release create no duplicates; any accepted traffic
  counts, browser SDK included. There is no separate setting — automatic
  recording is always on while the server accepts telemetry.

### Changed
- `POST /api/v1/{project}/deployments` for an (environment, version) pair
  that already exists — including one recorded automatically — no longer
  stores a second record: it enriches the existing one. Non-empty `url` and
  `changelog` are filled in or overwritten, empty ones leave the stored
  values intact, and `deployed_at` changes only when a valid time is
  explicitly sent in the body; repeated POSTs are idempotent. The response is
  unchanged (`200` with `{"id": <n>}`). Upgrade note: the schema migration
  behind this change permanently merges existing duplicate deployment
  records — per (project, environment, version) the earliest record is kept,
  the first non-empty `url` and `changelog` across its duplicates are merged
  into it, and the remaining rows are deleted. Rolling the binary back to a
  previous version is only possible together with the down migration (which
  drops the unique index); the merged duplicates are not restored.

## [1.10.0] - 2026-12-12

### Changed
- Profile regression detection moved to per-transaction granularity: function
  self shares and their baseline are now computed within a single
  (service, profile type, transaction) bucket instead of aggregating all of a
  service's transactions together, so a shift in the traffic mix between
  transactions no longer produces false incidents. Detection thresholds are
  unchanged, but the minimum sample gate (100 in the 60-minute window by
  default) now applies per transaction, so low-traffic transactions stay
  silent instead of being judged on thin data; profiles sent without a
  transaction form their own bucket and are detected as before. The incidents
  table gained a transaction column and notifications a transaction line
  ("—" when empty) and a payload field. Upgrade note: the schema migration
  closes all open incidents of the previous aggregate scheme, and it does so
  silently — no resolve notifications are sent, because the migration updates
  rows in SQL directly, bypassing the notification path. Genuine regressions
  reopen automatically on the next evaluator pass (5 minutes by default) with
  acknowledgement and severity assigned anew — reopened incidents need to be
  acknowledged again. The migration is backward-incompatible: a
  previous-version binary cannot open incidents on the new schema (its
  four-column ON CONFLICT no longer matches the five-column unique index), so
  rolling the binary back is only possible together with the down migration
  (which deduplicates open incidents back to one per function). Take a
  database backup before upgrading.

## [1.9.4] - 2026-12-07

### Documentation
- Documented cleanup of ClickHouse system log tables rotated after the
  1.9.2 TTL change: tables with a numeric suffix (like `trace_log_1`)
  are no longer written and must be dropped manually, including how to
  lift the `max_table_size_to_drop` limit for tables larger than 50 GB
  — see the upgrade notes.
- Documented an operator override that shortens or disables the TTL of
  ClickHouse system logs (`trace_log`) on heavy instances — for the
  Docker Compose deployment (`docker-compose.override.yml`) and for
  bare metal (a file in `/etc/clickhouse-server/config.d`).

## [1.9.3] - 2026-11-29

## [1.9.2] - 2026-11-29

### Fixed
- Every ClickHouse system log enabled by default now has a TTL in the shipped
  configuration. part_log, error_log, query_thread_log and query_views_log
  previously grew without a limit — on a live instance part_log alone reached
  over 1 GiB — and the situational logs (asynchronous_insert_log,
  query_metric_log, opentelemetry_span_log, backup_log, blob_storage_log) are
  now bounded as well. crash_log is deliberately left without a TTL: crash
  evidence must survive the incident. In the small profile
  (docker-compose.small.yml), part_log, query_thread_log and query_views_log
  are additionally disabled, joining the other heavy logs. Applying the new
  definitions can make ClickHouse rotate an existing log table: after the
  upgrade, check
  `SELECT name FROM system.tables WHERE database = 'system' AND name LIKE '%log%'` —
  tables with a numeric suffix (like `error_log_0`) are no longer written and
  are never cleaned up by themselves; `DROP TABLE` on them returns the disk
  space immediately.

## [1.9.1] - 2026-11-27

### Security
- The Go toolchain requirement is raised to 1.26.11 (go.mod, CI, and the build
  image digest), which closes ten vulnerabilities in the Go standard library —
  seven in net/http, one each in crypto/tls, crypto/x509, and net/textproto —
  fixed across 1.26.9–1.26.11. Two compression dependencies are updated
  alongside: `klauspost/compress` to 1.20.2 (zstd in ingest and the ClickHouse
  driver) and `andybalholm/brotli` to 1.2.7 (pulled in by the ClickHouse
  driver). Together these clear every finding the CI govulncheck gate was
  failing on.
- The `go.opentelemetry.io/otel` modules are bumped from 1.44.0 to 1.47.0,
  which fixes CVE-2026-128085: an attribute value consisting entirely of valid
  U+FFFD runes bypassed `AttributeValueLengthLimit` completely, letting a span
  attribute grow past the configured cap. Gotcha binaries link only the otel
  API (through the ClickHouse driver and the OTLP protos); the SDK, which is
  where attribute length limits are enforced, is not in the dependency graph at
  all, and no limit is configured anywhere — the flaw was unreachable in a
  Gotcha deployment. The bump removes the vulnerable versions from the graph
  and closes the Dependabot alert.
- `golang.org/x/crypto` is updated to 0.59.0 (`x/sys`, `x/text`, and `x/sync`
  follow the module graph). The last remaining graph-level finding,
  GO-2026-5932, pointed at the deprecated `openpgp` package that Gotcha never
  imported; 0.59.0 removes it from the module, and no dependency in the graph
  carries a known vulnerable version anymore.

### Fixed
- The startup error for a schema stuck dirty now offers both valid `--migrate-force`
  numbers instead of a ready command with the stuck version only. For PostgreSQL it
  puts N-1 first: a migration file runs as one implicit transaction, so a migration
  that failed with an SQL error is rolled back entirely, and forcing N would mark as
  applied a migration that is not in the database. For ClickHouse both options come
  with "compare the schema"; at version 1 the hint says to recreate the volume
  instead of suggesting 0, which `--migrate-force` rejects.
- The bare-metal installer survives package transactions that re-execute PID 1:
  the postinst scripts of `libc6`/`glibc`/`systemd` call `systemctl daemon-reexec`,
  and right after that the system bus refuses connections for a moment; the next
  `systemctl` (the PostgreSQL start) used to fail the install with exit 5. Every
  successful package install is now followed by a wait for the bus to answer again
  (up to 60 s).
- `apt-get update` / `dnf makecache` in the installer are retried three times with
  growing pauses: a repository mirror in the middle of a sync serves a torn index
  ("File has unexpected size... Mirror sync in progress?"), which used to fail the
  install outright.

### Documentation
- The Debian/Ubuntu host-prep step now lists `util-linux` explicitly instead of relying
  on it being present by default: the installer requires `runuser` on both families. A
  new guard fails the build when a package the installer's preflight maps a required
  command to is missing from the docs' host-prep line, in either locale.

### Testing
- The event and export tests no longer pin fixtures to fixed past dates: the events
  table has a 90-day TTL, and the hardcoded August 2026 timestamps expired on
  November 18 — ClickHouse drops expired rows on insert (TTL applies per data part),
  so those tests had been failing deterministically on main regardless of code
  changes. Anchors are now derived from the current time; assertions already derived
  from the anchors, so what the tests prove is unchanged.

## [1.9.0] - 2026-09-28

### Breaking
- The Docker-free installer no longer installs or configures a web server or TLS: nginx,
  certbot, EPEL, the SELinux boolean and firewalld are gone from it. Gotcha listens only
  on `127.0.0.1:8080`; external access is your own reverse proxy, per the "External
  access and TLS" section of the documentation, which has requirements and examples for
  nginx, angie, Apache and Caddy.
- `--domain` and `--email` refuse with exit code 2 and a hint. `--no-proxy` and
  `--no-firewall` are accepted and do nothing.
- `--base-url` is required for a fresh install: without it, the script asks for the
  address on the terminal, and refuses before any host changes with `--yes` or without a
  terminal. After that, the address is read from `/etc/gotcha/gotcha.env`.
- Upgrading from 1.8.x: drop `--domain`/`--email` from the command; the nginx site and
  certificate a previous version set up are left as they are and remain yours to
  maintain.

### Added
- Re-running with a different `--base-url` rewrites the address in the env file, without
  touching passwords or the secret key, and restarts the service.
- Missing base utilities (`tar`, `curl`, `runuser` and others) are installed by the
  script itself instead of aborting the install.
- The install prints a summary at the end: version, the `/readyz` answer, the address and
  what's left to do.

### Fixed
- Behind a reverse proxy on the same host, the login rate limiter was shared across all
  users: the env had no `GOTCHA_TRUSTED_PROXIES`, so every request looked like it came
  from `127.0.0.1`. The installer now writes `GOTCHA_TRUSTED_PROXIES=127.0.0.1/32,::1/128`
  on install and adds it to an existing env on a re-run; a value already set by the
  operator is left untouched.
- Under CPU load, requests to PostgreSQL could fail with an i/o timeout because the
  connection pool's liveness check timed out too eagerly.

### Documentation
- On RHEL 10 and its rebuilds, `runuser` needs the full `util-linux` package installed;
  the EL host-prep step now says so.

## [1.8.1] - 2026-09-22

### Changed
- The bare-metal installer and the manual steps that mirror it now act as the
  `postgres` user through `runuser` rather than `sudo`. `sudo` is no longer a
  requirement for the install; `runuser` is, and it ships in `util-linux` —
  present by default on Debian, Ubuntu and EL 9, but not on RHEL 10 and its
  rebuilds, which install only `util-linux-core` and need the full package
  added. The preflight names it like any other missing command.

### Fixed
- The bare-metal install on AlmaLinux/Rocky/RHEL 9 could abort at the first
  contact with PostgreSQL with `sudo: PAM account management error` followed by
  `failed to create/reset the gotcha role in PostgreSQL`. `sudo` runs the full
  PAM stack, whose account phase can still be waiting on NSS right after the
  system user is created; `runuser` does not go through that phase at all.
- The bare-metal install on arm64 AlmaLinux/Rocky/RHEL failed while adding the
  PGDG repository, because PostgreSQL signs the aarch64 metadata with a key of
  its own and the installer imported the x86_64 one. The key and its
  fingerprint are now chosen by host architecture, in both the script and the
  manual steps.

## [1.8.0] - 2026-09-21

### Added
- Bare-metal (Docker-free) install now supports AlmaLinux, Rocky Linux, and
  RHEL 9 and 10 on amd64 and arm64, alongside the existing Debian/Ubuntu
  support. A new `--no-firewall` flag skips opening ports 80/443 in
  firewalld on that family.

### Changed
- On AlmaLinux/Rocky/RHEL, the installer sets the `httpd_can_network_connect`
  SELinux boolean and opens ports 80/443 in firewalld when nginx is
  installed under an enforcing policy / a running firewalld — neither
  change is reverted by `--uninstall`.
- A failed certbot run no longer aborts the bare-metal install on either
  distribution family; the HTTP setup on port 80 stays up and the
  certificate can be obtained later with the same command.
- On AlmaLinux/Rocky/RHEL, the installer now says so instead of staying
  silent when it skips opening firewalld ports 80/443: a clear warning if
  firewalld isn't installed or running, a different one (with the command
  to run) if the operator declined the interactive prompt, and no message
  at all with `--no-firewall`, since that's an explicit choice. The same
  applies to the SELinux boolean: if the enforcement mode is `Enforcing`
  but the SELinux tools aren't installed, the installer now warns that
  nginx may fail to reach the app.

### Fixed
- A request landing right after a PostgreSQL restart could fail with a
  `500` even though `/readyz` reported the database as ready: the
  connection pool could hand out a connection the server had already
  closed. The pool now checks each connection before handing it out and
  transparently replaces a stale one.

## [1.7.1] - 2026-09-18

### Fixed
- The manual (script-free) bare-metal installation no longer breaks on a package
  prompt. On a live terminal the `clickhouse-server` post-install script asks for
  a password for the `default` user, and any password set there made the very
  next documented step — creating the database — fail with
  `516 AUTHENTICATION_FAILED`. The page now installs packages non-interactively,
  the way the installer script already did. The generated password of the
  ClickHouse `gotcha` user is printed during the same step, since the config
  keeps only its SHA-256 hash and the password cannot be recovered afterwards,
  and the troubleshooting section now covers both authentication failures and
  how to issue a new password.

## [1.7.0] - 2026-09-18

### Added
- An alternative to Docker Compose: a bash installer
  (`install-bare-metal.sh`, downloaded from the release page) that sets up
  PostgreSQL, ClickHouse, and the application as a systemd service on a plain
  Debian or Ubuntu host, plus a documentation page with the same steps run by
  hand for anyone who wants to skip the script. Releases now also ship
  per-architecture binary tarballs and, alongside the existing HTML docs, a
  PDF bundle of the operational pages (installation, configuration,
  hardening, backup/restore, upgrade) in each locale.

## [1.6.1] - 2026-09-17

### Changed
- The installation docs now say what "light load" means as a number, and the figures for
  the small-hardware overlay were re-measured on the current release. Both had been taken
  on an early version, before log ingestion and host metrics existed. The requirements now
  name the stream the 2 GB minimum was verified against — 10,000 events, 200,000 log lines
  and 5,000 traces per day, four hours of continuous load with no rejected requests — along
  with the memory each of the three containers takes and the share of the disk the data
  itself occupies.

## [1.6.0] - 2026-09-17

### Changed
- `/healthz` and `/readyz` no longer ping PostgreSQL and ClickHouse on every request.
  Both endpoints now share one probe whose result is reused for up to five seconds, so
  an unauthenticated request to either no longer costs two round trips to the databases.
  The response body gained `checked_at`, the RFC3339 time of the measurement it carries,
  so a caller can tell how fresh the reported state is. Response codes and the meaning of
  both endpoints are unchanged.

## [1.5.3] - 2026-09-16

### Changed
- The installation guide now names the Go version the application image is built with,
  next to the PostgreSQL and ClickHouse versions it already named.

## [1.5.2] - 2026-09-16

### Changed
- Installation docs now state the disk headroom a source build needs on top of the
  running set, with the actual image sizes, and how to reclaim the build cache
  afterwards. Troubleshooting gained the case where ClickHouse fails its health check
  and the app never starts: it points at memory and disk first, because the kernel's
  out-of-memory kill can leave nothing useful in ClickHouse's own log. The
  `operation not permitted` section now says what to do when both probes pass — the
  image itself was faulty and a clean rebuild clears it.

## [1.5.1] - 2026-09-15

### Fixed
- A rare ClickHouse query failure (`use of closed network connection`) under concurrent
  telemetry writes. On batch context cancellation the ClickHouse client tears down the socket
  directly, bypassing the pool: by then the connection is back in the pool and may belong to an
  unrelated query, which is what failed. The writers' flush context is no longer cancellable, and
  the flush budget is held by the timeouts of a separate writer connection.
- The troubleshooting section of the installation docs no longer blames
  `exec /usr/local/bin/gotcha: operation not permitted` on Docker installed from snap.
  That explanation shipped in 1.3.1 on circumstantial evidence and a direct probe did
  not confirm it: on a host where the symptom reproduces, a container with
  `no-new-privileges` starts fine. Instead of naming a cause, the section now gives two
  probes that separate "the container restrictions are refused" from "the image or the
  binary is broken"; the same claim is gone from the `docker-compose.yml` and
  `.env.example` comments.

## [1.5.0] - 2026-09-15

### Security
- Organization invitations are now rate-limited and capped: 60 per hour per
  organization, 3 per hour per destination address, and at most 200 pending
  invitations per organization (revoking one frees a slot). Without a limit an
  organization admin could send instance email to arbitrary outside addresses in
  any quantity — a mail amplifier running on the instance owner's domain
  reputation, and a cheap way to probe which addresses already have an account.

### Fixed
- The escalation log of an open incident is no longer purged out from under it.
  Retention removed rows from `incident_escalations` by record age alone, so a
  long-running incident lost the history of its own escalation steps while it was
  still open. A row is now removed once its incident is closed and was closed
  before the cutoff, or once the incident is gone from its table entirely; the
  number of rows kept because their incident is still open is reported in the
  janitor's tick log.
- Chart axis labels no longer jump in size when the window crosses 700px. Between
  561 and 699px they stayed on the base tier intended for phones but without the
  compensation phones get, so the labels there were more than twice the size of
  those just past the boundary.

## [1.4.1] - 2026-09-14

### Fixed
- Interface pages open again instead of being downloaded as a file. In 1.4.0 a
  compressed response was sent with an archive content type instead of HTML, and
  a browser that is not allowed to guess the type from the body saved the page to
  disk. Every page over a kilobyte was affected; stylesheets and scripts were served
  correctly.
- A project's notification budget and per-issue throttle are no longer spent
  when there is nowhere to deliver — a project with no notification channel,
  or only channels that are disabled or otherwise undeliverable, now leaves
  the budget and throttle untouched instead of quietly burning through them
  on every alert-worthy event.

## [1.4.0] - 2026-09-14

### Added
- The retention window actually applied to each ClickHouse dataset (events,
  spans, metrics, profiles, logs) is now visible at runtime: it is logged at
  startup and exposed as the `gotcha_retention_days{dataset="…"}` metric,
  reflecting whichever replica last applied it — useful when replicas run
  with different `.env` files or with `GOTCHA_AUTO_MIGRATE_ENABLED=false`.
- `GOTCHA_SMTP_REQUIRE_TLS` refuses to send an email if the server didn't
  offer STARTTLS, instead of falling back to a plaintext connection. Default
  is `false` (unchanged behavior); enable it if you need protection against
  an active tamperer stripping STARTTLS from the server's `EHLO` reply.
- A new `increase` aggregation for metric alert rules on monotonic counters
  computes the actual increase over the rule's window, instead of the
  average per-second rate the other aggregations give you — a threshold like
  "10 errors in 5 minutes" now means that, rather than depending on how often
  the metric happens to be scraped. Existing rules are unaffected; three
  built-in service-recipe rules on counters now use it out of the box. A
  counter resetting to zero when its exporter restarts no longer shows up as
  a negative increase or as a spike equal to the whole pre-reset value —
  only the one second the reset happened in is lost. The rule form now
  labels the unit honestly: for an ever-growing counter, every aggregation
  but `increase` is the average per-second rate between scrapes.
- Startup now logs which endpoints serve without any authentication
  (`/healthz`, `/readyz`, `/version`, `/metrics`) and points at the
  [Hardening](internal/docs/en/hardening.md) guide for restricting them at
  the network layer — the app has no way to tell whether its port is
  actually reachable from outside, so this is logged unconditionally on
  every start.
- A `/forgot-password` page lets a user set a new password on their own,
  without operator help: it emails a one-hour, single-use link to the
  account's address, and setting the new password ends every one of that
  account's existing sessions. The page has its own rate limit, separate
  from sign-in and sign-up, so someone who only knows another user's email
  address can't lock them out by spamming reset requests; the response
  doesn't reveal whether the address exists, and the email is sent in the
  background so response time can't be used to tell the two cases apart
  either. On an instance without SMTP configured, the page says so honestly
  instead of showing a form that would silently do nothing. For operators: a
  new `gotcha set-password --email=<address>` subcommand sets a password
  directly, reading it from standard input rather than a command-line
  argument, so it never lands in shell history or a process listing.
- A public status page's address can now be changed without deleting the
  page and losing its monitors and history along with it. Changing it asks
  for confirmation and says plainly that the old link stops working
  immediately; a collision with an existing address gets three attempts
  before the change fails outright.

### Changed
- Self-registration and email-based auto-linking through a generic OIDC
  provider (`GOTCHA_OIDC_ENABLED`) now require explicitly opting in with
  `GOTCHA_OIDC_TRUST_EMAIL=true`. Without it, that provider only works for
  accounts already linked to it — new accounts and auto-linking by email stay
  disabled, because an arbitrary generic OIDC provider can forge
  `email_verified`. Enable the new variable only for a single-tenant IdP you
  control yourself; never for a public multi-tenant one. Yandex ID and VK ID
  are unaffected — they already confirm the address themselves.

### Fixed
- **Export subject data** now reports, per table, how many rows were exported
  against how many exist, and flags the export as truncated when the
  ten-thousand-row-per-table cap was hit — in the file itself, in the log, and
  next to the export form — instead of silently handing over a partial export
  as if it were complete. Deletion and export now walk the same table list, so
  a subject's spans are exported as well as deleted, and a request scoped to
  only an IP address no longer skips tables that had no matching key.
- An instance running against a PostgreSQL replica that only accepts reads,
  with `GOTCHA_AUTO_MIGRATE_ENABLED=false`, now starts and serves reads
  instead of crash-looping. Sign-in and sign-up still don't work there — both
  need to write a session — and a failed session write is now logged instead
  of failing silently. Restoring a backup older than the current retention
  window now warns, naming the affected table, instead of quietly losing that
  data.
- An incident opened for a missed check is no longer opened, or notified,
  twice when two replicas or two evaluation ticks observe the same miss.
- Project-level alert settings — the silence badge on the hosts list, closing
  an already-open incident, and escalation renotification — now consistently
  use a host's own override or its group's threshold instead of falling back
  to the project-wide setting in some of those three places.
- The performance page's endpoint list, and the "problems" listed for a given
  endpoint, are now capped in row count and execution time, with a note next
  to the table when the cap was hit, instead of silently showing whichever
  rows happened to come back first; per-endpoint problems are now filtered by
  that endpoint before the cap is applied rather than after, so they no longer
  show unrelated problems from elsewhere in the project. The logs page now
  rejects a filter with more than 20 attribute conditions or more than 4 KB of
  combined filter text, with a clear error pointing at resetting filters,
  instead of building an unbounded database query.
- The Go agent now counts the metric points it drops when the collector is
  unreachable for a long time, distinguishing "batch too large to buffer" from
  "buffer full", and says so both in its own log and in the "delivery resumed"
  message it used to send unconditionally on recovery. The dropped-point count
  is exported to the server as the `gotcha.agent.metrics_dropped` metric, so
  the gap is visible and can be alerted on.
- An SLO evaluation window with no check results at all is no longer treated
  as a healthy window: previously, a monitor that stopped reporting for a few
  ticks could resolve an open burn-rate incident and send "SLO recovered"
  everywhere. A short evaluation window also no longer picks up a stale bucket
  whose interval merely overlaps it, as if it were current data.
- An ingest request's quota was charged before its body was parsed, so a
  malformed or oversized request cost quota without accepting anything. An
  envelope made up entirely of profiles, on an instance with profile ingest
  disabled, answered `200` and vanished without a trace — it's now counted as
  dropped like any other disabled sink. A remote uptime probe result
  submitted for a check whose lease had already expired or been re-issued to
  another probe used to be counted as `accepted`; it now gets its own
  `dropped` count, so the three counts in the response always add up to the
  batch size.
- The metric and profile writers now count the rows they drop when their
  ClickHouse write buffer overflows and refund the ingest quota already
  charged for them — the same drop accounting and quota refund the event and
  transaction writers already had, now on all four. A trace page with no
  spans no longer always blames the retention window for their absence; it
  now says so only when the trace is actually old enough, and reports that
  the spans didn't arrive otherwise (including when checking is itself
  unavailable).
- A suppressed-alerts digest whose delivery failed used to disappear for
  good, because its counter had already been reset to zero before the send
  was attempted; it's now restored and picked up by the next run. The digest
  and spike-detection background loops now report their last-tick time and
  duration like the other evaluators, so a stalled or dead loop is visible
  instead of looking identical to "nothing to report". A delivery could
  previously be marked as sent by a retry attempt that wasn't the one that
  actually sent it, occasionally causing a duplicate email, webhook, or
  Telegram message. The retention purge across ClickHouse's nine tables now
  runs under the same lock as deletion processing, instead of every replica
  running a redundant full pass at the same time. A degradation-alert
  channel with a broken secret could hold its hourly notification slot
  forever instead of releasing it for the next attempt.
- The host, metric-rule, and SLO evaluators, and the escalation scheduler,
  now resume where the previous tick left off instead of always starting
  from the top of their list. Previously, once there was more to check than
  fit in one tick's time budget, whatever came after the cut-off point was
  never evaluated at all — and during an incident storm, the scheduler kept
  re-escalating the same oldest incidents while newer ones waited
  indefinitely. How much was skipped in the last tick is now visible as a
  metric. The escalation scheduler's per-tick maintenance-window and
  escalation-ladder lookups are now cached in memory instead of hitting the
  database again for every open incident, but only once they succeed — a
  single failed lookup no longer freezes the rest of the project's incidents
  for the remainder of the pass.
- A host's recent-incidents list and a project's regression list only looked
  at the last 500 database rows and filtered further in the application; on
  an active project, those 500 rows could contain none of the ones actually
  wanted, showing an empty or incomplete list even though matching data
  existed.
- The 256 MiB memory profile no longer hardcodes the ClickHouse writer
  buffer size in its Docker Compose override — it's derived from the memory
  limit again, the same way the heap ceiling already is; the hardcoded value
  had pushed real buffer usage to about 70% of the heap ceiling instead of
  the documented 60%. Warnings about the configuration logged at startup now
  use the configured log level and format instead of always printing in the
  default one before it took effect. The HTTPS-required warning for
  `GOTCHA_HSTS_ENABLED` no longer fires on a default install using a local
  base URL.
- Two text/background color combinations (the warning banner and the
  danger-outline button's hover state) fell slightly short of the contrast
  ratio the product otherwise requires; both now use the token meant for
  text on that background.
- A modal closed by navigating to a server-rendered page could leave stale
  open-state behind, permanently breaking keyboard navigation to the next
  modal, or showing two modals open at once. Log-search suggestions could
  disappear the instant a keyboard user reached them, because hiding them
  was tied to the search field losing focus rather than to focus leaving the
  widget entirely.
- The SMTP configuration example used port `465` (implicit TLS), which this
  client cannot speak at all: a server on that port never sends a plaintext
  greeting, so the connection just hangs until it times out and no email is
  delivered, with no error anywhere. The example now uses port `587`.
- Spans trimmed for space inside an over-long trace were counted as dropped
  transactions, muddying that count with an unrelated kind of loss; span
  trims are now logged with the organization they belong to instead of
  being folded into the transaction-drop count. The metric write buffer's
  byte budget didn't account for per-attribute overhead, letting the
  buffer grow past its configured memory limit under
  high-cardinality labels; the budget now includes it. A buffer that filled
  up during a burst waited for the next five-second tick to drain further
  even with data still queued; it now keeps draining immediately.
- A webhook (or other channel) payload's routing fields — event kind,
  project id, target, channel kind — could be silently overwritten by a
  same-named field in the event-specific extra data merged into it, since
  the extra fields were merged in last. The base fields now always win, and
  a same-named extra field is logged instead of silently overriding
  anything.
- The registration form cleared the email address and lost the "invite
  only" notice on any rejection — someone who only mistyped their password
  confirmation had to retype everything and lost the explanation of why
  they were blocked; both now survive. Password and short-name (slug) rules
  were enforced only on the server, so the form gave no hint of the
  required length or allowed characters, and a rejected organization or
  project name didn't say which of the two fields was invalid; the form now
  shows the same rules the server enforces, and the error names the field.
  A project's issue list past the end of the available data showed the
  "connect your SDK" empty state as if there were no data at all; it now
  offers to go back to page one, keeping the active filters. Time windows
  are computed in UTC, which was never stated; and "today" in a date picker
  used to be computed once when the page loaded, so a tab left open for a
  day or more kept showing yesterday as "today" until refreshed — both are
  fixed. The uptime tile on the overview screen captioned itself with a
  fixed period even though it reflects whichever window the tabs above it
  select; the caption now follows the window.
- The "not found" and "internal error" pages never actually rendered their
  explanation text — the same string was substituted for both the heading
  and the explanation, so the explanation was silently dropped every time;
  both now show what happened and what to do about it. A self-dismissing
  notification banner is supposed to pause its countdown while hovered or
  focused, but under "reduced motion" the shorthand animation rule used for
  that case reset the paused state, so hovering or focusing it no longer
  stopped it from disappearing. A TLS certificate a few
  hours from expiring showed "expires in 0 days" instead of "expired". A
  trace id containing characters unsafe in a URL path produced a broken link
  to its flamegraph instead of opening it; it's now percent-encoded. Service
  names on the public status page were truncated on narrow phone screens,
  and a project card's platform badge stretched across the full width of
  its row and looked clickable without being one.
- Several empty and error screens now explain themselves instead of just
  showing nothing: the metrics list says why when every metric is hidden by
  a filter, an issue's event list says why when its events have aged out of
  retention, and an error page shown to a signed-out visitor now links to
  sign-in directly instead of to the home page (which just redirects to
  sign-in anyway). An invitation link opened while signed into a different
  account is no longer lost — accepting it used to require signing out
  first, and signing out cleared the pending invite; the page now also
  links directly to switching accounts. The profile page's linked-logins
  section no longer offers to link an OAuth provider that isn't configured
  on this instance. A long value like a token or URL could run off the
  right edge of the page instead of wrapping, because the wrapping rule was
  a list of per-usage exceptions rather than a property of the shared
  element itself; it's now on the element, so every place that reuses it
  wraps, including new ones. A failed clipboard copy — the browser refused
  permission, and the fallback method also failed — used to fail silently;
  both the failure and, for screen readers, a successful copy are now
  announced. Event labels rendered in an unpredictable order; they're now
  sorted.
- Eleven confirmation dialogs now name the specific thing they're about to
  act on — export, maintenance window, status page, metric rule, SLO
  target, probe, single sign-on, leaving an organization, removing an
  organization member, removing a team member, revoking an ingest key
  (masked, as in the key list) — instead of asking a bare "are you sure?";
  the name is only looked up after the permission check, so the
  confirmation page itself can't be used to learn the name of an
  organization you don't have access to. Several terms in the Russian
  interface that meant the same thing were worded differently on
  neighboring screens — severity/criticality, latency/delay,
  tolerance/window, target/object — and are now consistent with whichever
  term already dominates the product and its docs; the English interface
  had one change of this kind, a regressions table column renamed from
  "Target" to "Item". The logs severity filter's label promised "All
  severities" while only one was selected, and an escalation error
  message counted steps from zero while the interface counts from one;
  both are fixed.
- The environment filter's query parameter was `env` on the hosts and
  issues pages but `environment` everywhere else (logs, metrics,
  performance, profiles, web vitals); it's now `environment` on all of
  them, and `env` is still accepted on hosts and issues so existing links
  and bookmarks keep working.
- The warning that a project is approaching its quota used to appear only
  for events; it now appears for all five kinds of ingested data (events,
  transactions, metrics, profiles, logs), so running low on any of them is
  no longer a surprise at the hard limit.
- The Y-axis label width on charts was estimated from a larger screen size
  than the one actually rendering, so on a narrow screen the widest label's
  left edge ran past the image and its number could be clipped by nearly
  half; the estimate now always comes from the size step with the largest
  labels, on every screen width. The error-budget burn chart didn't get a
  minimum width when scrolled and could show overlapping axis labels at
  in-between widths; it's now keyboard-scrollable and sized like the charts
  next to it. A waterfall label rendered at the size meant for a desktop
  screen even on a phone, larger than the surrounding text; a long one is
  now truncated, with the full text available on hover.
- When the suppressed-alerts digest's scan ran out of its per-tick time
  budget partway through, projects it had already claimed but not yet
  reached were dropped instead of deferred — their suppressed count had
  already been reset to zero for the send that never happened. Unprocessed
  projects are now returned for the next run instead (bounded by their own
  timeout, so a stuck database doesn't stretch one tick indefinitely); a
  return that itself fails is now counted as a loss rather than
  disappearing unnoticed. Both the suppressed-digest and spike-detection
  loops also now publish how many they didn't get to in the last tick, the
  same way the other evaluators do.
- Profile weights, export sizes, and export-ready emails now label sizes over
  1024 bytes as `KiB`/`MiB`/`GiB`, not `KB`/`MB`/`GB` — the value was always
  computed by dividing by 1024, the label just claimed the decimal unit.
- A zero duration in the performance tables printed with no unit at all,
  the only branch of duration formatting that didn't include one.
- When an error was a chained exception (a wrapped error, or one re-raised
  from a handler), the issue card's heading, culprit, and grouping
  fingerprint were taken from the outermost exception while the stack
  trace shown was the innermost (root) one — nothing on screen said these
  were two different exceptions. The same mismatched pairing went into the
  event's exported copy. Both now show the frames of the same exception
  named in the heading.
- Password-reset and invitation emails were sent in the language of
  whoever clicked the button rather than the recipient's. Both now use the
  recipient's own language when they have an account with one explicitly
  set; otherwise, invitations fall back to the language of whoever sent
  the invite, and password-reset emails fall back to the instance's
  configured language (`GOTCHA_LOCALE`), since an anonymous reset request
  has no language of its own to fall back to. The export-ready and
  invitation emails now quote the link's actual lifetime instead of a
  separately maintained number that could drift from it. The export-ready
  email had the same problem on its own: it was sent in the instance's
  configured language instead of the requester's; it now follows the same
  recipient-language rule as the other two.
- A regression whose target — an endpoint, or a profiled function — stopped
  appearing in the traffic sample (decommissioned, renamed, or simply
  crowded out by a busier neighbor) was never evaluated again: its incident
  stayed open forever, and the escalation ladder kept sending steps for a
  target that no longer exists. A target with an open incident is now
  looked up by name even after it falls out of the sample, and is only
  closed once it's genuinely absent from both the sample and that lookup —
  a displaced target that's still degrading stays open instead of being
  reported as recovered. Separately, the baseline window used to detect a
  regression could reach into days an incident was already open for,
  teaching the baseline the degradation itself instead of normal behavior.
  The minimum-observations check also compared a noisy snapshot's total row
  count against the whole evaluation window rather than against that
  target's own count in it, so a single busy snapshot could pass the check
  for a target that appeared in it only once, while a target with rare but
  steady occurrences could never trigger it at all.
- An SLO burn-rate window shorter than five minutes silently behaved like
  five minutes, because the rollup it's computed from is aggregated at
  that step; creating one is now rejected, and existing targets below the
  floor were raised to it by migration so the stored value matches what's
  actually applied. A corrupted regression-detector project setting fell
  back to defaults with the detector enabled, so a project that had
  deliberately turned it off could start paging again on a bad read; a
  parse error now skips the project for that evaluation pass instead of
  falling back to the default. Rounding a size or duration crossed a unit
  boundary before the unit was chosen, so a value could print as `1000k`
  next to `1M`, or `1000ms` instead of `1.0s`; the unit is now chosen after
  rounding.
- The "issues" navigation section briefly showed the raw translation key
  instead of its label, in both the side rail and the breadcrumb, after
  the catalog key it referred to was renamed elsewhere.
- After a burst filled a buffer to exactly one full batch, the event
  pipeline and the trace writer both waited for the next five-second tick
  to send the remainder, even though it could go out immediately — delaying
  an event's or a span's appearance right when it's most wanted during an
  incident. A flush that leaves a tail behind now triggers the next one
  itself.
- A trace id is supplied by the client in full, so two different projects
  could send the same one; which project it resolved to was
  non-deterministic, so a project that guessed or copied another project's
  trace id could end up shadowing that project's own trace. Resolution is
  now deterministic and no longer depends on which project wrote to it
  last.
- An alert's throttle claim and its rate budget are charged before the
  delivery channels are looked up, so a lookup that failed outright — a
  database error, not a rule with no channels configured, which is ordinary
  quiet — left both spent although delivery was never even attempted: the
  project's alert budget shrank silently, and that issue could not alert
  again until the throttle window ran out. A failed lookup now releases the
  throttle claim and refunds the budget.
- An uptime monitor suppressed because its dependency was down stayed
  suppressed until its own next check ran, even after the dependency had
  recovered — unlike host suppression, which already releases on its own
  once the dependency is healthy again. Uptime dependency suppression now
  releases the same way.
- Ingest split one time budget between writing an event and evaluating its
  alert rules; a slow write could leave the alert step only milliseconds,
  so an alert silently never fired even though its event had already been
  saved. Alert evaluation now has its own budget, separate from the write.
- A loss that happened in the last seconds of a month could be attributed
  to the following month instead, because the month was read when the loss
  counters were flushed rather than when the loss actually occurred; this
  affected both places that tally losses per project. Losses on the log
  writer's ClickHouse buffer weren't attributed to a project at all, unlike
  the metric and profile writers — on an instance that had already lost
  logs to a full buffer, there was no way to find out how many; log writes
  now report drops per project the same way the other writers do.
- A stack frame's own field separator wasn't escaped, unlike the other
  separators used in the same encoding, so a value that happened to contain
  it could misalign the frame's fields on display. The PostgreSQL recipe's
  deadlock threshold collected across every database on the server and
  compared against the busiest bucket, so a deadlock spike in a small
  database could be buried under a bigger database's own count and never
  cross the threshold; the recipe now requires naming a single database,
  with a separate copy of the recipe for each database that needs one. A
  recipe rule created in a disabled state was labeled "Created" as if it
  had already been turned on.
- Three more irreversible actions — unlinking a login method, deleting a
  saved log filter, and dismissing the first-steps checklist — now ask for
  confirmation like the other twenty-five already did; the filter-deletion
  confirmation preserves the current view's filters, so confirming doesn't
  reset the list back to unfiltered. The "90% of quota used" check
  multiplied two large numbers and could overflow, flipping the result so
  a project near its limit could look far from it and vice versa; the
  comparison no longer overflows.
- A log-search filter value that came from clicking an attribute key
  skipped the origin check a neighboring value from the same attribute
  already had. An unrecognized web vitals sort order was passed into the
  template raw, so no column header was ever marked as sortable for it; the
  web vitals card's several storage queries, previously made one after
  another, are now made together. Deleting a metric rule or a maintenance
  window returned to the list with no success message, unlike three
  neighboring kinds of deletion — indistinguishable from a stuck button on
  a slow connection. The profile link in the side rail was read by screen
  readers as its initials instead of its name. Why a saved log filter
  couldn't be applied was visible only as a hover tooltip, and that same
  filter, when set as the default, silently wasn't applied at all. The
  cardinality-limit help text existed but was never wired up to show
  anywhere. A stack frame with no line number of its own gave the frames
  next to it negative line numbers.
- A single-point metric series was drawn flush against the axis, and the
  vertical scale could overflow on values near the top of its range. The
  public status page's uptime bar tooltip named only the state, so on a
  busy status page ninety neighboring bars had indistinguishable tooltips;
  it now also shows the success ratio. A cyclic segment tree produced no
  root at all, so the trace page showed empty space with no explanation
  instead of the flamegraph. Day-label thinning on an eight-day window
  produced four labels where at most seven was promised; labels are now
  chosen by position, with "no more than seven" following from the number of
  iterations rather than from step arithmetic. The end of a day in a date
  range picker was one minute before midnight, so events in a day's last
  minute fell outside the window; the boundary is now midnight itself, and
  the issue list's upper bound is now exclusive so a record exactly on the
  boundary doesn't land in two neighboring windows at once.
- The public status page didn't set a browser theme color, unlike every
  other page since a light strip became visible on it in dark mode. The
  logs filter lost an expanded attribute key when "Apply" was pressed. The
  clipboard fallback copy method didn't work on a phone, because the field
  it used was read-only and mobile browsers won't select read-only text.
  The flamegraph's title showed an English placeholder in a Russian
  interface. A light-theme control border color fell slightly short of the
  contrast ratio it exists for. Long unbroken values ran off the edge in
  the documentation, the side rail's captions, and settings explanations.

### Performance
- Pages are now served gzip-compressed when the browser supports it. Only
  HTML markup goes through the compressor; export downloads and agent
  binary distribution stream past it untouched, so partial downloads,
  resuming, and range requests still work exactly as before.
- The host evaluator queried each threshold metric once per host; a host
  isn't part of the storage table's sort key and the host filter applies
  after reading its granules, so five hundred hosts meant five hundred
  queries each scanning the whole project's window — one five-hundredth of
  what was read was actually useful. It's now one grouped query per
  project per threshold kind: measured against a live query log at five
  hundred hosts, 500 queries and 750,000 rows read became 1 query and
  1,500 rows. Every host now also sees the same data snapshot for a given
  pass instead of whatever was current when its own turn came up during
  the sweep.

### Documentation
- The hosts guide twice recommended taking the ingest key for host
  registration from a project's connection string — that key works for
  metrics but not for registering the host itself: points get written, the
  request succeeds, and the host simply never appears, with no error
  anywhere. Both instances are corrected, and this case is now in the
  troubleshooting section alongside the access-denied one.
- The self-monitoring guide suggested alerting on a metric this product
  doesn't have, so a rule built from the example would never fire; it now
  names the metric that actually confirms the instance is responding.
- The webhook events reference documented 8 of the 23 event kinds a webhook
  channel can receive; all 23 are now documented, and a check now keeps the
  list from drifting out of sync with the code again.
- The logs guide still called exclude filters and saved filters unreleased,
  though they've shipped since 1.1.0; both are now documented, along with
  who can see a personal versus a shared filter, the limits that apply,
  what a "deprecated format" notice means, and why not everyone who can use
  a filter can make it shared.
- None of the four pages describing ingest warned that a saturated buffer
  answers with a 503 asking the client to retry; all four now say so,
  together with the fact that a rejected request doesn't consume quota and
  retrying is safe.
- The versioning policy didn't cover the remote probe's protocol at all,
  though the agent's environment variables have been covered for a while;
  the `GOTCHA_PROBE_*` contract (`/probe/lease`, `/probe/results`) is now
  named alongside it.
- The process-modes guide described splitting into roles as a way to run
  multiple replicas without saying which roles actually tolerate it. It now
  says so directly: the scheduler, check runner, and watchdog do (queuing
  is idempotent, execution and claims split fairly across replicas), while
  the six evaluators don't share their candidate set between replicas — a
  second `uptime`/`all` replica only doubles their database load without
  adding throughput.
- The ingest rate limit and the cardinality guard were documented as
  project-wide, but each is tracked in a single ingest replica's own
  memory, unsynchronized with the others. Both are now described
  correctly, including why the same value can end up both collapsed and
  intact in the data when more than one ingest replica is running.
- The restore guide explained 2 of the 12 rows ClickHouse's `SHOW TABLES`
  lists for this schema, leaving an operator mid-incident unsure whether
  the rest were safe to ignore; all 12 are now explained, along with what
  to do with each. The upgrade guide never mentioned that ingest now
  answers `503` (asking for a retry) instead of `200` on a saturated
  buffer; a new section covers both versions this changed in and what to
  check on an existing integration.
- The single sign-on login page (`/sso`) was described only in general
  terms. The docs now explain how it differs from the ordinary login page,
  what fields its setup form needs, exactly what turning on `enforced`
  breaks for a domain's members, and why an existing member's role doesn't
  change on a repeat sign-in through it.
- Revoking an ingest key doesn't take effect immediately — key resolution
  is cached for about thirty seconds, so a revoked key keeps being
  accepted briefly — and this wasn't documented anywhere; someone who
  revoked a key and then saw telemetry keep arriving could reasonably
  conclude the revocation hadn't worked. The docs now name the delay and
  its cause. Ending another user's session from the interface was never
  possible — the "sign out everywhere" button only ever affects your own
  account — and this limitation wasn't named either; it's now documented
  alongside what actually accomplishes each related goal: changing a
  password ends all of that account's sessions, removing a member cuts
  off project access immediately, and revoking keys stops telemetry but
  doesn't touch an existing login session.
- The "new issue" rule card was renamed in the interface a while ago;
  three Russian documentation pages (rule listings, the rules table, and
  the permissions table) still quoted its old name, sending a reader
  looking for a caption that's no longer on screen. The regression row in
  the rules table is now also quoted exactly rather than abbreviated.
  English pages were unaffected — their caption never changed.
- The agent install hint shown for an address without HTTPS suggested
  routing through the collector as a workaround without naming its cost:
  its config carries the project's ingest key in an `Authorization` header
  and sends it in plain text on every tick. The hint now names that cost,
  in both locales — the trade-off is still the installer's call, but no
  longer a blind one.

### Security
- **Signing in through an organization's single sign-on no longer auto-links
  to an existing password account by matching email address.** Previously,
  anyone who came to own an address in the organization's domain — a
  freshly created mailbox, or one reassigned after its previous owner left
  — could sign in as that address's existing account without ever knowing
  its password. Such a sign-in is now rejected outright; linking single
  sign-on to an account is a deliberate action its owner takes from their
  own profile, while signed in to that account. Single sign-on providers
  now appear there in the list of linkable logins — they used to be
  resolved separately by prefix, so the old rejection message pointed at a
  linking path the interface didn't actually offer. **This is a behavior
  change on existing installs**: anyone who used to get in with a single
  click now needs to sign in with a password once and link single sign-on
  by hand afterward.
- A failed notification's delivery-log entry showed the target's full error
  response to anyone who can see the delivery log — not just the address
  and token, which were already redacted, but anything else the target
  service happened to return, including internal-network details when a
  webhook to a private address is allowed via
  `GOTCHA_SSRF_ALLOW_PRIVATE_WEBHOOK`. Someone without permission to manage
  channels now sees a note that the error is visible to the owner and
  administrator, instead of the error itself.
- The ingest-key hint on the hosts page — shown both with and without hosts
  registered — grants registering arbitrary hosts against the whole
  organization's shared quota, so it's now shown only to roles that can
  manage hosts; other project members keep the rest of the page, just not
  the key itself.
- The OAuth/SSO callback that completes a sign-in wasn't rate-limited, even
  though starting one already was; both ends now share one public budget
  keyed by client address, sized with room to spare for sign-ins from a
  single office address. Separately, if the server ever ran with an
  empty signing key for this flow's state parameter — unreachable in the
  distributed build, since the key is always supplied there, but possible
  for anyone building the exported handler type themselves — it silently
  fell back to a literal built into the source instead of refusing; it now
  refuses outright, and an unconfigured key shows up in the log rather than
  as a working sign-in.
- A metric value at the extreme edge of what `float64` can represent could
  hang the handler rendering its chart forever — burning a CPU core per open
  page until the process was restarted — while a value near the opposite edge
  overflowed the chart's axis to infinity and rendered every point on the zero
  line with "Infinity" labels. Ingest reachable with a project's public key
  (the one embedded in browser-side SDK snippets) now rejects such values the
  same way it already rejects NaN.
- The only sign an instance was running without `GOTCHA_SECRET_KEY` used to be
  a line in the startup log, which does not survive container log rotation —
  an instance could keep alert-channel tokens, SSO client secrets, and HTTP
  monitor headers in the database as plain text for months without the
  operator noticing. This is now also visible as the
  `gotcha_secret_key_insecure` gauge on `/metrics` and as a warning right on
  the form where such a secret is entered. **If this ever applied to your
  instance, re-encrypting after setting the key is not enough** — anything
  written under the dev key has already reached the WAL and backups in plain
  text; revoke and reissue every affected secret (alert channel tokens, SSO
  client secrets, HTTP monitor auth headers) instead of only re-encrypting.
  The agent install script now checks the install URL's scheme the same way
  the web UI does, so a plain-HTTP address can't be used to fetch the checksum
  over the same unauthenticated channel as the binary.
- A rate limiter whose key map filled up used to reject every request,
  including unrelated ones, until entries expired — exactly the outcome it
  exists to prevent. It now evicts its oldest entry instead, so a flood of
  distinct keys no longer takes sign-in, sign-up, or public status pages down
  for everyone else.
- Parsing a performance profile, including one embedded in a monitoring
  envelope, is now bounded by a fixed memory budget, the same kind already
  used for envelope parsing — a crafted or malformed profile could previously
  exhaust server memory, inflating a few kilobytes of input to several
  gigabytes of heap and multiple seconds of CPU time in one parse. Parsing
  that hits its budget now fails fast and is logged with the reason, rather
  than silently truncating or stalling. That budget covered stacks and
  frames but not two other ways to inflate a parse: the older text-based
  profile format the same library also accepts (31 MB of text produced a
  gigabyte of heap), and a valid protobuf profile with a single inflated
  sub-message — a packed list of millions of elements inside one sample,
  with a top-level count of one. A parse now makes one linear pass over the
  input before decoding, counting nested sub-messages and packed lists
  together with a depth cap, and input whose shape isn't confirmed as
  protobuf hits a separate byte ceiling. The number of profile parses
  allowed to run at once is now also a memory-in-flight budget, taken as a
  share of the heap ceiling the same way write buffers already are, instead
  of a raw count — under saturation, a request now waits for room in the
  budget until its own deadline passes rather than being refused outright,
  except when its own weight is larger than the entire budget, in which
  case waiting is pointless and it's refused immediately. A truncated
  profile is now logged with its reason and counted per parser like an
  oversized one already was.
- No ingest route enforced any rate limit before authenticating the DSN key,
  so a flood of requests carrying random keys reached the key cache and the
  database — which has a small, instance-wide connection pool — before being
  rejected. Every ingest route except the CORS preflight now rate-limits by
  the client's connection IP address before authentication (configurable via
  `GOTCHA_INGEST_PREAUTH_RATE_PER_SEC`). Separately, the "invalid key" signal
  shown to a project's owner used to be recorded against whatever project id
  appeared in the request URL, checked before the key itself was validated —
  scanning project ids could show an owner an alert for an attempt that was
  never actually theirs. That signal now has its own, much tighter rate
  limit (`GOTCHA_INGEST_SIGNAL_RATE_PER_SEC`) that a real misconfigured
  client won't hit but an enumeration attempt will.
- The "invalid key" signal's trigger count accumulated for the entire life
  of a project, while the screen shows it next to the time of the last
  trigger and filters by recency — so it could read "triggered N times,
  last time just now" where N was mostly a year old. The count now resets
  when more time has passed between triggers than the window the signal is
  shown for.
- The password-reset request's response time used to depend on whether the
  address belonged to a registered account: an existing address ran a
  full delete-then-insert transaction to issue the token, while a
  nonexistent one did nothing beyond the one lookup query that found no
  match — and looking up the recipient's language (see Fixed, above)
  added yet another query, but only on the existing-address path,
  widening that gap further. The response is now produced before any of
  that address-dependent work runs, with the rest deferred to the
  background — and the same guard now covers the organization invitation
  email, which had no address-dependent database work at all until the
  language lookup introduced some.

## [1.3.1] - 2026-09-11

### Added
- `GOTCHA_COMPOSE_NO_NEW_PRIVS` switches the app container's
  `no-new-privileges` flag off for hosts that cannot run with it. It is on by
  default and should stay that way: the one host that needs it off is one
  where `dockerd` itself is confined by AppArmor — the snap build of Docker —
  because the kernel then refuses the container's profile switch and the
  container dies on exec with `operation not permitted` before writing a
  single log line. Installation troubleshooting now names that symptom, gives
  a one-line check that does not involve Gotcha at all, and points at the real
  fix (Docker not from snap) with the switch as the stopgap.

## [1.3.0] - 2026-09-11

### Changed
- Profiles in a Sentry envelope are no longer silently lost once an
  organization has exhausted its event and transaction quotas — profiles now
  get their own capacity and quota decision on equal footing with events and
  transactions, instead of being handled only after those two are settled.
  One visible consequence: an envelope made up entirely of profiles against
  an exhausted profile quota now answers `429`, where it used to answer `200`
  and drop the profiles unseen.
- A request that enqueued nothing at all because the ingest worker had no
  room to write it now gets `503` instead of `200` — retrying it is safe,
  since nothing from it was actually accepted. A request that got part of
  its envelope queued still answers `200`; retrying a partially-accepted
  envelope would duplicate the part that already went through, and there is
  no event-id deduplication to catch that.
- An ingest worker now waits briefly for room in a saturated write buffer
  (the event batcher or the span writer) before writing to it, instead of
  writing immediately and letting drop-oldest evict an item the client
  already got a `200` for. Two new self-metrics,
  `gotcha_pipeline_backpressure_waits_total` and
  `gotcha_pipeline_backpressure_wait_seconds_total`, expose how often and how
  long this wait fires.

### Fixed
- A client retrying an ingest request that got rejected for lack of capacity
  no longer has its organization's monthly quota charged again on every
  retry. Quota is now charged only for items that actually made it into the
  write queue; items dropped for lack of capacity have their charge refunded,
  while items rejected for the client's own fault (a malformed payload) are
  never refunded — quota in this product also acts as an abuse limiter, and
  refunding garbage would make flooding it free.

## [1.2.0] - 2026-09-11

### Changed
- When any in-memory buffer on an ingest signal's path (the pipeline queue,
  the ClickHouse batcher, a span/metric/log/profile writer) is saturated,
  ingest now answers `503` with a `Retry-After` header instead of `200` —
  accepting nothing from the request rather than accepting it and then
  dropping the oldest buffered data to make room. This applies to every
  ingest input, including all of them while ClickHouse is unreachable and the
  buffer behind it fills up. `gotcha_ingest_rejected_total` gained a new
  `reason=overloaded` value for this case.

## [1.1.0] - 2026-09-08

### Added
- The logs page now supports exclude conditions alongside the existing
  positive filters — a chip next to each severity, service, environment, and
  attribute value, plus a text exclusion for the body — so a known-noisy
  line (a recurring nginx warning, say) can be removed from the view instead
  of only narrowed down to. Filters can also be saved, personal or shared
  with the whole project, and one saved filter can be set as the default
  applied on a bare visit to the section; a "show all" link always overrides
  it for that visit.

## [1.0.0] - 2026-09-06

### Added
- **1.0: the compatibility contract is now frozen.** Environment variable
  names, ingest addresses and request body formats, the migration schema, the
  backup format, the names of non-temporary self-metrics, the outgoing webhook
  body, the `GOTCHA_AGENT_*` contract and already-published status page URLs
  change only in a backward-compatible way from here on — anything else waits
  for a major version. The full promise, and what deliberately stays outside
  it, is on the [versioning policy](/docs/versioning) page. Before 1.0 the
  contract could change between releases; it no longer can.

### Fixed
- The organization projects page (`/orgs/{id}/projects`) no longer lists
  projects from other organizations. Operator precedence in the access
  predicate — `AND` binds tighter than `OR` — left the team-membership branch
  unscoped, so anyone belonging to a team in another organization saw that
  organization's projects on this page as well. Access itself was never
  widened: every project shown was one the viewer could already open. The
  predicate is now parenthesized at the source, which also protects the two
  other queries built from it.

## [0.37.1] - 2026-09-06

### Security
- `golang.org/x/crypto` bumped to v0.56.0 (from v0.54.0), closing GO-2026-6354
  and GO-2026-6355 — two denial-of-service advisories in the SSH package. The
  shipped binary was never exposed to them: the only path reaching that code is
  the test harness (`internal/testenv` → testcontainers → ssh), and gotcha
  serves no SSH itself. `golang.org/x/text` moves to v0.41.0 along with it.

## [0.37.0] - 2026-09-06

### Added
- Documentation page for the project **"Overview"** screen (`/docs/overview`,
  both locales) — what each of the three status tiles counts and over which
  window, what the 24h/7d switch does and does not affect, how the three
  timeline sections are filled and capped, and when the empty state shows.
  The screen has been the project's entry point since 0.29.0 but had no page
  of its own; its "More in the documentation" link now leads to that page
  instead of the incident groups guide.

### Changed
- The three deprecated ingest aliases (`/logs`, `/profiles/pprof`,
  `/api/{project}/deployments/`) are now scheduled for removal in 2.0 instead
  of 1.0, matching our own deprecation policy of at least one full major
  release between announcing a deprecation and removing it. Nothing about the
  aliases themselves changes — same headers, same counter, same responses —
  only the documented removal date. The `gotcha_ingest_deprecated_path_total`
  metric's help text was updated to match.

## [0.36.0] - 2026-09-05

### Fixed
- Rolling the binary back onto a database with a newer schema now shows the
  prepared schema-version error at startup instead of a crash loop, including
  with automatic migration enabled (the default) — the schema-ahead check now
  runs before the migration step, not only after it.

## [0.35.0] - 2026-09-05

### Added
- The project settings page now shows when a sender is still using a
  deprecated ingest address. Key rejections from the last hour — an invalid
  or revoked key, a key from another project, a key of the wrong type — are
  now shown on the empty issues list and in the getting-started checklist.
- The profile regressions page now has an entry in the sidebar navigation, so
  it no longer requires typing the URL directly; it stays read-only regardless
  of permissions.
- Export metadata now includes a schema version, covering both the file's
  column set and the metadata fields; it's available the same way as the
  rest of the metadata.

### Fixed
- An escalation step running on two replicas could be delivered twice; a channel
  claims its step before it is sent now, not after, so only one replica ever sends
  it. A single failing delivery channel in the suppressed-alerts digest no longer
  stops the rest of the channels in the same digest from receiving it. An incident
  suppressed because its dependency was down now resumes escalation once the
  dependency recovers, instead of staying silent for good.
- While other users exist on the instance, the instance administrator's account
  can no longer be deleted until the role is transferred; the transfer form
  lives on the profile page. The sole user on an instance can still delete
  their own account freely.
- The issue export masks the assignee's email by default, like every other
  direct user identifier. Truncating an event export now drops the least
  active issue groups instead of arbitrary ones. A ClickHouse cursor that
  breaks mid-stream during a subject data export is surfaced as an error
  instead of a silently truncated file. The export janitor now runs under a
  tick budget and reports its own liveness.
- Startup configuration errors are all reported together instead of one per
  restart. The SLO evaluator now runs under a tick budget, like the other
  periodic evaluators — a hung ClickHouse query no longer holds it forever.
  A failure to release the migration lock is now logged instead of being
  silently dropped. The migration test suite now checks that rolling back
  each individual migration restores the exact prior schema shape, not just
  that rolling back the whole set leaves an empty database.
- An uptime incident's reminders now stop when a maintenance window starts
  after the incident opened, and resume once the window ends; the window is
  checked live before each reminder, not only from a snapshot taken when the
  incident opened. Pausing a monitor now silences both reminders and the
  escalation ladder for its open incident without closing the incident —
  checks resume and close it as usual once the monitor is enabled again.
  Incident list pages no longer count the whole incident history on every
  page load.
- Metric points with a timestamp from the future are clamped to the receive
  time instead of being accepted as-is (up to a day) or dropped (beyond it):
  charts and threshold rules only read up to the server's clock, so a host
  whose clock ran ahead was silently invisible to them. The new
  `gotcha_metric_points_clock_skew_total` counter and a rate-limited warning
  with the host name make the skew visible. Histograms with more than 512
  buckets are truncated consistently, keeping one more count than bounds and
  folding the tail into the last bucket, so their percentiles no longer read
  shifted bounds. Percentiles over histograms with negative bounds no longer
  fall back to zero as the first bucket's lower edge.
- Documentation caught up with the code: rolling back below 0.25.0 needs the
  pre-upgrade backup because of the secrets envelope; the production checklist
  and hardening page require changing the default database passwords; metric
  alert rules and suppression edges document editing and disabling (0.33.0),
  and rule deletion states that it removes the rule's incidents; the flame
  graph page describes click-to-zoom (0.31.0); the host name is documented as
  the identity key; the backup script registers its `trap` before the first
  command that can fail; the configuration page gained a table of what each
  `--mode=` runs; the dependency gate's host-only scope and the heartbeat URL
  as the sole ping secret are spelled out.
- Form validation errors are now shown in the interface language instead of
  an English literal. The maximum size of a submitted form is now an explicit
  64 KiB limit, and exceeding it returns an honest oversize error on every
  route that checks it — including the confirmation step for dangerous
  actions (deleting an account, organization or team, transferring instance
  administrator rights, rotating the probe key), which previously showed the
  same confirmation screen as if nothing had been submitted. The login form's
  own oversize response no longer reads as a generic bad request.
- The "sign in" and "create account" links on the invitation page no longer
  carry the invite token as a URL query parameter, where it could leak into
  browser history, reverse-proxy logs and outgoing request headers; it now
  travels through a short-lived cookie, the same way notification and
  external sign-in redirects already do. The same token no longer resurfaces
  on the placeholder screen shown when registration is closed or declined.
- The sign-in form now keeps the entered email address after a failed login
  instead of clearing the whole form — a wrong password is by far the more
  common mistake, and the password field is never returned.
- Deleting your own account at the same moment someone else was registering
  could, in a rare race, leave the instance with no administrator and no way
  back through the normal role-transfer flow; the two operations now share a
  lock so this can no longer happen.
- Erasing a data subject's information on request now also removes the spans
  belonging to that subject's trace transactions, not just the transactions
  themselves, and the erasure can be safely retried if interrupted partway
  through.
- The profile regression gate now requires a minimum number of samples in a
  window before it can flag a regression, instead of a minimum combined
  weight, which let a handful of CPU-profile samples pass as though they were
  billions and effectively never blocked anything.
- Setting the escalation log retention to zero no longer wipes its entire
  history table, and a negative value no longer computes a cutoff date in the
  future — both now require a positive retention period. A delayed
  dependency-suppression lookup could briefly overwrite a newer cached
  snapshot with an older one under concurrent load; the cache now only moves
  forward in time.
- Database containers are now pinned to a specific image digest instead of a
  moving tag, so a deployment can no longer silently pick up a different
  image between two runs. Stopping the stack now gives both databases enough
  time to shut down cleanly instead of risking termination mid-write.

## [0.34.0] - 2026-09-03

### Changed
- **Breaking.** Seventeen server environment variables have been renamed ahead
  of the 1.0 contract freeze: the listen address is distinguished from the
  published port, the logging subsystem is spelled out so it stops colliding
  with the log-ingest one, a modifier variable now sits next to the setting it
  modifies, and several booleans and enums lost names that read like the
  opposite of what they do. The old names are no longer read — update your
  `.env` and compose variables before upgrading. An old name set to a
  non-empty value now refuses to start, naming the new variable, instead of
  silently applying a default. `GOTCHA_PROBE_KEY` also changed the docker run
  snippet shown in the probe registration UI.

  | Before | After |
  |---|---|
  | `GOTCHA_ADDR` | `GOTCHA_LISTEN_ADDR` |
  | `GOTCHA_LOG_LEVEL` | `GOTCHA_LOGGING_LEVEL` |
  | `GOTCHA_LOG_FORMAT` | `GOTCHA_LOGGING_FORMAT` |
  | `GOTCHA_LOCAL_REGION` | `GOTCHA_UPTIME_LOCAL_REGION` |
  | `GOTCHA_REGISTRATION` | `GOTCHA_REGISTRATION_MODE` |
  | `GOTCHA_EXPORT_TTL_HOURS` | `GOTCHA_EXPORT_RETENTION_HOURS` |
  | `GOTCHA_SCRUB_KEYS` | `GOTCHA_SCRUB_DENY_KEYS` |
  | `GOTCHA_SCRUB_ALLOW_KEYS` | `GOTCHA_SCRUB_KEEP_KEYS` |
  | `GOTCHA_RUN_EVALUATORS` | `GOTCHA_EVALUATORS_ENABLED` |
  | `GOTCHA_AUTO_MIGRATE` | `GOTCHA_AUTO_MIGRATE_ENABLED` |
  | `GOTCHA_ALLOW_INSECURE_SECRET` | `GOTCHA_SECRET_KEY_ALLOW_INSECURE` |
  | `GOTCHA_MAX_BUFFER_BYTES` | `GOTCHA_MAX_WRITER_BUFFER_BYTES` |
  | `GOTCHA_MAX_QUEUE_BYTES` | `GOTCHA_MAX_INGEST_QUEUE_BYTES` |
  | `GOTCHA_PROBE_TOKEN` | `GOTCHA_PROBE_KEY` |
  | `GOTCHA_EXTERNAL_CHANNEL_DETAILS` | `GOTCHA_EXTERNAL_CHANNEL_DETAILS_ENABLED` |
  | `GOTCHA_OIDC_NAME` | `GOTCHA_OIDC_DISPLAY_NAME` |
  | `GOTCHA_PURGE_RECONCILE_HOURS` | `GOTCHA_PROJECT_PURGE_RECONCILE_HOURS` |

- **Breaking.** Three environment variables of the `gotcha-agent` binary have
  been renamed in the same wave — one with a type change: the collection
  interval is now a whole number of seconds (range 10–300), not a duration
  string like "30s" (the old format under the new name is a parse error, not
  a silent reinterpretation). The old names are no longer read; the agent
  refuses to start on them, naming the new variable instead of silently
  applying a default. The install command shown in the UI, `install.sh`,
  `.env.example`, and the variable reference ([Hosts](/docs/hosts)) have all
  been updated to the new names.

  | Before | After |
  |---|---|
  | `GOTCHA_AGENT_INTERVAL` | `GOTCHA_AGENT_INTERVAL_SECONDS` |
  | `GOTCHA_AGENT_KEY` | `GOTCHA_AGENT_INGEST_KEY` |
  | `GOTCHA_AGENT_TLS_SKIP_VERIFY` | `GOTCHA_AGENT_TLS_INSECURE_SKIP_VERIFY` |

- **Breaking.** Eleven Docker Compose and build variables have been renamed
  in the same wave, into their own namespace: eight Compose substitution
  variables (database container passwords and memory ceilings, the app
  container's memory ceiling and network MTU, the published port and bind
  address) now carry a `GOTCHA_COMPOSE_` prefix, and the three build
  metadata variables the `Makefile` passes into `docker-compose.yml`
  (`DOCKER_BUILD_ENV`) now carry a `GOTCHA_BUILD_` prefix. None of these
  eleven are read by any gotcha process — only Docker Compose itself and
  `make` ever see them — but an old name is still caught: `.env` is loaded
  wholesale into the app container, so an old name left there refuses
  startup the same way a server variable would, naming the new one instead
  of silently doing nothing. `:-` defaults are unchanged, so a fresh clone
  with no `.env` still starts.

  | Before | After |
  |---|---|
  | `GOTCHA_PG_PASSWORD` | `GOTCHA_COMPOSE_PG_PASSWORD` |
  | `GOTCHA_CH_PASSWORD` | `GOTCHA_COMPOSE_CH_PASSWORD` |
  | `GOTCHA_PG_MEM_LIMIT` | `GOTCHA_COMPOSE_PG_MEM_LIMIT` |
  | `GOTCHA_CH_MEM_LIMIT` | `GOTCHA_COMPOSE_CH_MEM_LIMIT` |
  | `GOTCHA_MEM_LIMIT` | `GOTCHA_COMPOSE_MEM_LIMIT` |
  | `GOTCHA_NET_MTU` | `GOTCHA_COMPOSE_NET_MTU` |
  | `GOTCHA_PORT` | `GOTCHA_COMPOSE_PORT` |
  | `GOTCHA_BIND` | `GOTCHA_COMPOSE_BIND` |
  | `GOTCHA_VERSION` | `GOTCHA_BUILD_VERSION` |
  | `GOTCHA_COMMIT` | `GOTCHA_BUILD_COMMIT` |
  | `GOTCHA_DATE` | `GOTCHA_BUILD_DATE` |

- Startup now refuses an unrecognized `GOTCHA_*` variable in the environment,
  naming the closest known variable if one is within a couple of letters —
  a typo in a variable name (`GOTCHA_HSTS_ENABLE` without the `D`) used to
  pass silently and apply a default, the same class of mistake the renamed-
  variable check above already caught for old names. `GOTCHA_COMPOSE_*` and
  `GOTCHA_BUILD_*` are exempt: Compose and the build itself read those, not
  the gotcha process. `gotcha-agent` gained the matching check for its own
  `GOTCHA_AGENT_*` namespace (a foreign `GOTCHA_*` variable — the server's,
  say, on a shared host — is still ignored, same as before).
- **Breaking.** A number of previously silent misconfigurations now refuse to
  start the process instead of falling back to a default or failing later,
  somewhere less obvious, the first time the value is used. If your `.env`
  hits any of these, fix it before upgrading:
  - a garbled boolean (`GOTCHA_SCRUB_IP=ture` and the like) used to disable
    the setting silently; it's now a startup error naming the variable;
  - `GOTCHA_MAX_WRITER_BUFFER_BYTES=0` / `GOTCHA_MAX_INGEST_QUEUE_BYTES=0`
    used to fall back to the package default; an explicit `0` (or a
    negative value) is now a startup error — if you meant "no limit", that
    was never the convention here;
  - an unrecognized `GOTCHA_LOGGING_LEVEL` or `GOTCHA_LOGGING_FORMAT` used
    to fall back to `info`/text silently; it's now a startup error;
  - `GOTCHA_SMTP_PORT` outside `1..65535` is now a startup error,
    unconditionally — including a stray `GOTCHA_SMTP_PORT` left over with no
    `GOTCHA_SMTP_HOST` set;
  - the four export limits (`GOTCHA_EXPORT_MAX_ROWS`, `_MAX_BYTES`,
    `_DISK_BUDGET_BYTES`, `_RETENTION_HOURS`) are now validated at startup;
    an instance already running with a broken limit (previously swallowed
    into a `slog.Warn` at first use) will not come back up after this
    upgrade until the value is fixed;
  - `GOTCHA_PG_DSN` / `GOTCHA_CH_DSN` are now parsed (not connected to, just
    parsed) at startup — a typo surfaces immediately instead of on the first
    database connection;
  - a whitespace-only `GOTCHA_SECRET_KEY` / `GOTCHA_PG_DSN` / `GOTCHA_CH_DSN`
    used to fall back to the (wrong, for a real deployment) default; it's
    now a startup error naming the variable;
  - **worse than the rest:** `GOTCHA_SECRET_KEY` is now trimmed of
    surrounding whitespace — it used to be taken verbatim, space and all.
    If your key was ever copy-pasted with a trailing space, everything
    encrypted under it at rest (delivery channel secrets, SSO client
    secrets) stops decrypting after this upgrade, silently — the symptom is
    alerts to Telegram/webhook going quiet and SSO login breaking, with no
    error at startup naming the cause. See the next entry for the recovery
    path, and [Upgrade](/docs/upgrade) for the full procedure.

  Before upgrading a real instance, run the new binary against a copy of
  your `.env` on staging first — see the new section in
  [Upgrade](/docs/upgrade) for a command that exercises every one of these
  checks without touching production.
- **Breaking.** `GOTCHA_SECRET_KEY_PREV` (the rotation key, see
  [Privacy and 152-FZ](/docs/privacy)) is now read verbatim, with no
  trimming of surrounding whitespace — unlike `GOTCHA_SECRET_KEY` (previous
  entry), which is now trimmed. This is deliberate, and it's what makes
  rotation an actual recovery path for the previous entry: if your old key
  had a trailing space, set `GOTCHA_SECRET_KEY_PREV` to that exact old
  value (space included) alongside a new, trimmed `GOTCHA_SECRET_KEY`,
  restart once, then unset `GOTCHA_SECRET_KEY_PREV` — see
  [Upgrade](/docs/upgrade) for the full steps. Trimming `_PREV` the same
  way `GOTCHA_SECRET_KEY` is trimmed would have made the two identical and
  the rotation refuse to start (`must differ from GOTCHA_SECRET_KEY`),
  closing off the only recovery path.

## [0.33.0] - 2026-09-03

### Changed
- Monitor page for heartbeat monitors no longer borrows the polling layout: the
  latency chart with DNS/TCP/TLS/TTFB phases and the "Recent checks" table are
  gone (a heartbeat monitor never runs a check), the SSL tile is now shown for
  HTTP monitors only, and the uptime tiles are replaced by heartbeat facts —
  last beat, grace period and the time the next beat is expected by. The ping
  card also got the missing gap above the action buttons.
- The latency section heading now follows the selected range — "Latency (30 d)"
  instead of a hardcoded "(24h)" that contradicted the picker below it.
- Host thresholds and suppression rules are edited in modal dialogs instead of forms
  unfolded across the page. In the dependency form only the fields of the selected
  parent and child type are shown, rather than all of them at once.
- A suppression dependency can now be edited, not only deleted and recreated. Edits
  apply to new suppression decisions; incidents already suppressed stay suppressed
  until they close — the form says so.
- Metric alert rules can be edited and switched off without deleting them. Switching
  a rule off closes its open incident: previously such an incident would hang forever
  while the escalation ladder kept sending steps for it.
- "Storm suppression" and "Escalations" got the collapsible "What is this section?"
  panel instead of a wall of intro paragraphs, spacing between blocks, and action
  buttons in a single consistent style.
- Escalation steps are laid out as a grid — on a wide screen the whole ladder is
  visible instead of several screens of scrolling; the rule about step continuity
  moved to the top of the form.
- Webhook targets in channel lists no longer print the secret path in full: the host
  and dictionary path segments stay readable while the token is masked — including
  short keys and query values.
- Host and project thresholds are shown as cards in a row; recipe cards and setup
  page blocks got spacing between them.
- The "DSN keys" block in project settings shows keys as cards instead of a table
  where every record spanned two rows. The public key is no longer printed twice
  (on its own and inside the DSN): the card header shortens it when the full key is
  visible in the DSN, and shows it in full when there is no DSN. The copy button is
  labelled with the action ("Copy DSN") rather than a field caption, a revoked key
  says what that means, and the type of a new key is picked with a segmented control
  that describes the selected type.

### Fixed
- The "No active key — issue a new one" warning in project settings now also shows
  when every key is revoked, not only when there are no keys at all: event ingestion
  is broken for such a project and the page used to say nothing about it.
- Three pages ran off the side of the screen on a phone. The top bar of the pages
  without the rail (sign-in, sign-up, project setup, error pages) now wraps instead
  of pushing the "Sign out" button past the edge; on the logs page the column holding
  the list and the facets no longer sizes itself to the longest facet value; and the
  public status page address wraps instead of stretching its card. Pagination wraps
  when it does not fit on one line.

## [0.32.1] - 2026-09-02

### Changed
- Availability bar palette (monitor list "History (24h)", monitor page,
  status pages): the three states are now told apart by hue — green / amber /
  red, saturated in both themes — instead of the previous lightness-graded
  fills, and the diagonal hatch on the "intermittent" bucket is gone. The
  lightness spread was hard to read as a traffic light; the product owner
  chose hue over the monochrome-safe scheme knowingly. Fills still keep at
  least 1.5:1 against the card so buckets never merge with the background.

## [0.32.0] - 2026-09-02

### Added
- Dependency map and table now show the data direction for every dependency:
  arrows on the map edges and a "Data" column in the table — ← the service
  reads from it, → writes to it, ⇄ both. The direction is derived from the
  operation verb of the spans (`SELECT`/`INSERT`, `GET`/`SET`, `GET`/`POST`…);
  a legend under the map explains the glyphs.

### Changed
- Dependency map layout: data stores in a column on the left, HTTP
  dependencies on the right, the service in the middle, curved edges with
  a full metrics tooltip. Each node carries its own metrics line (calls, p95,
  error rate) instead of a label on the edge, long names are truncated with
  the full name on hover, and the map fits up to 16 dependencies (was 8).

## [0.31.0] - 2026-09-02

### Added
- Flamegraph zoom: every frame is a link — clicking it expands the frame to
  the full width (ancestors stay on top, dimmed, as the way back); the "all"
  row restores the full profile. The zoom lives in the URL (`focus=`), so a
  zoomed view can be shared; a stale path falls back to the full profile.
  Frames are keyboard-focusable; a hint under the chart explains the gesture.

### Fixed
- Flamegraph labels no longer spill out of their frames: label size is now
  tied to the row height instead of the viewport (the axis-label sizing rules
  made them 2–4× too large on tablets and phones), every frame clips its own
  text, and a truncated name ends with an ellipsis instead of looking whole.

## [0.30.0] - 2026-09-02

### Changed
- Issues list: bulk actions (resolve, ignore, unresolve) moved from below
  the table into a toolbar above it, next to the export controls; filters
  reordered (search first, sort last). Nothing is left under the table but
  the pager.
- Form controls: text inputs and selects now share one height, and selects
  draw their own chevron instead of the browser's edge-hugging arrow — the
  same look in both themes and on every page.

## [0.29.0] - 2026-09-02

### Added
- New "Overview" screen for a project (`/projects/{id}/overview`): what
  needs attention right now — a status line (uptime, hosts over threshold,
  new issues today), open incident groups, and deploy markers — instead of
  dropping straight into the issue list.
- New "All projects" screen for an organization (`/orgs/{id}/projects`): a
  flat list of every project in the organization, reachable from an
  organization switcher rather than nested one level inside a project.
- The sidebar is now split into three tiers: work areas (Overview, Issues,
  Performance, Logs, Metrics, Hosts, Uptime), setup (Alerts), and a footer
  (Settings, Documentation). The context column groups related pages under
  each area, and the top bar now shows where you are: organization, project,
  page.
- New index supporting the "new since" error counter on the Overview screen;
  the migration applies automatically on the next start.

### Changed
- Several sections were renamed to describe what's actually inside them
  instead of repeating their parent's name: "Transactions" is now
  "Performance"; under the Issues area, the subsection that used to just
  repeat the area's own name is now called "Errors"; "Performance issues"
  is now "Bottlenecks"; uptime "Incidents" is now "Availability incidents";
  the alerts subsections are now "By errors" and "By metrics"; the
  "Organization" area is gone, folded into the project/organization
  switcher and settings; "Projects" is now the "All projects" entry in that
  switcher.
- No page changed address: every screen kept its URL, so old bookmarks and
  links keep working. Two exceptions changed behavior rather than address:
  `/projects` now redirects to your organization's project list instead of
  showing its own page, and a project's old incident-feed link now
  redirects to its Overview.
- Signing in without a remembered project now lands on your organization's
  project list instead of the first project's issue list — you pick a
  project instead of the app guessing one for you.

## [0.28.0] - 2026-09-01

### Added
- Strict-Transport-Security is now configurable: `GOTCHA_HSTS_ENABLED`,
  `GOTCHA_HSTS_MAX_AGE_SECONDS`, `GOTCHA_HSTS_INCLUDE_SUBDOMAINS` and
  `GOTCHA_HSTS_PRELOAD`. Defaults keep today's behaviour (one year, no
  subdomains, no preload); set `GOTCHA_HSTS_ENABLED=false` when the reverse
  proxy already sends the header. See /docs/hardening.
- New documentation page "Hardening your install": what the reverse proxy
  closes and what the app closes, which service endpoints to keep off the
  public internet, TLS/HSTS, security.txt and a curl self-check.

## [0.27.1] - 2026-09-01

### Fixed
- Project settings: a key's DSN is shown on its own full-width line under the
  key instead of a narrow column, so the address no longer wraps one character
  per line and the revoke button no longer slides under a horizontal scrollbar.

## [0.27.0] - 2026-09-01

### Added
- Ingest DSN keys now have a type: `browser`, `server`, `agent`. A key is
  granted access only to what its source actually needs; keys issued before
  this release keep working unchanged and are marked as untyped in the
  project settings. See /docs/keys.
- `gotcha_host_registrations_scope_skipped_total` counter, and a `key_scope`/
  `scope` value on the ingest rejection metrics.

### Changed
- A new project now gets three keys right away — one per source class —
  instead of a single shared one.
- A host now registers only through a key of type `agent`. Metrics exports
  with other key types are still accepted, but no longer register a host.
- The single "project DSN" field in project settings is gone; each key's DSN
  now shows in its own row of the keys table.

## [0.26.0] - 2026-08-31

### Added
- Ingest endpoints now live in gotcha's own `/api/v1/*` namespace:
  `POST /api/v1/logs` (NDJSON logs), `POST /api/v1/profiles/pprof` (pprof
  profiles) and `POST /api/v1/{project}/deployments` (deploy markers). The
  deploy path accepts both forms, with and without a trailing slash. The OTLP
  endpoints (`/v1/traces`, `/v1/metrics`, `/v1/logs`) and the Sentry-compatible
  ones (`/api/{project}/envelope|store`) are unchanged — their paths belong to
  those standards, not to us.
- `gotcha_ingest_deprecated_path_total{path="…"}` self-metric, counting requests
  that still arrive on a deprecated ingest path. **Temporary by design:** it is
  removed in 1.0 together with the deprecated paths, so do not build long-lived
  dashboards on it. See /docs/self-monitoring.

### Deprecated
- `POST /logs`, `POST /profiles/pprof` and `POST /api/{project}/deployments/`
  are deprecated in favour of their `/api/v1/*` equivalents above. They keep
  working exactly as before — same authentication, rate limiting and quotas —
  and responses now carry `Deprecation` and `Link; rel="deprecation"` headers.
  **They will be removed in 1.0.** Point your senders at the new paths; the
  `gotcha_ingest_deprecated_path_total` counter above tells you whether anything
  still uses the old ones.

## [0.25.0] - 2026-08-31

### Added
- `GOTCHA_SECRET_KEY_PREV` environment variable to support rotating
  `GOTCHA_SECRET_KEY` without losing access to previously encrypted secrets:
  set it to the old key alongside the new `GOTCHA_SECRET_KEY`, restart, and
  the app re-encrypts everything readable (SSO client secrets, channel
  tokens, monitor headers) under the new key. See /docs/privacy for the full
  procedure.

### Changed
- At-rest encrypted values now carry a format version and the ID of the key
  they were sealed with (`enc:v2:<key-id>:...`), so key rotation can be
  verified directly in the database instead of by trial and error. The
  previous format (`enc:...`, no version) is still read without limit.
- Encryption backfill now runs on every start and upgrades everything
  readable to the new format under the current key, including values that
  were never encrypted because the instance once ran on the default dev key.
  Previously, setting a real key after the fact left existing rows in plain
  text until they were manually re-saved.

### Breaking
- **Downgrading to a version below this one is not supported once any
  secret has been written in the new envelope format.** An older binary
  doesn't recognize `enc:v2:...` as ciphertext, treats it as a legacy plain
  secret, and sends it out as-is — delivery channel and SSO integrations
  will silently break. Roll forward only.
- **During a rolling deploy, keep secret key rotation off until every
  instance is on this version.** An old binary running alongside a new one
  doesn't understand `enc:v2:...` either: it hands the value back as-is as
  if it were live, and writes fresh secrets in the old format, bypassing the
  backfill the new binary already ran.

## [0.24.0] - 2026-08-28

### Added
- New self-metrics: `gotcha_ingest_rejected_total{reason,signal}` — ingest
  rejections by reason (rate limit, quota, body size, malformed body) and
  telemetry signal, `gotcha_i18n_missing_key_total{locale,stage}` and
  `gotcha_uptime_heartbeat_ignored_total{reason}`.
- The public status page now explains itself to an outside reader: the time zone
  of the timestamps is stated and the meaning of the "Paused" status is spelled
  out.

### Changed
- **Breaking.** Ten environment variables have been renamed: the unit of
  measurement is now part of the name, and the agent-distribution and remote-probe
  variables carry the correct subsystem prefix. The old names are no longer read —
  update your `.env` and compose variables before upgrading. An old name set to a
  non-empty value now refuses to start, naming the new variable, instead of
  silently applying a default.

  | Before | After |
  |---|---|
  | `GOTCHA_METRIC_EVAL_INTERVAL` | `GOTCHA_METRIC_EVAL_INTERVAL_SECONDS` |
  | `GOTCHA_PROFILE_EVAL_INTERVAL` | `GOTCHA_PROFILE_EVAL_INTERVAL_SECONDS` |
  | `GOTCHA_HOST_EVAL_INTERVAL` | `GOTCHA_HOST_EVAL_INTERVAL_SECONDS` |
  | `GOTCHA_SLO_EVAL_INTERVAL` | `GOTCHA_SLO_EVAL_INTERVAL_SECONDS` |
  | `GOTCHA_ESCALATION_INTERVAL` | `GOTCHA_ESCALATION_INTERVAL_SECONDS` |
  | `GOTCHA_RETENTION_DAYS` | `GOTCHA_EVENT_RETENTION_DAYS` |
  | `GOTCHA_SERVER_URL` | `GOTCHA_PROBE_SERVER_URL` |
  | `GOTCHA_INGEST_RATE_LIMIT` | `GOTCHA_INGEST_RATE_PER_SEC` |
  | `GOTCHA_AGENT_DIST_DIR` | `GOTCHA_DIST_DIR` |
  | `GOTCHA_AGENT_DIST_RATE_PER_MIN` | `GOTCHA_DIST_RATE_PER_MIN` |

- **Breaking.** The queue self-metrics now follow a single naming canon,
  `gotcha_<subsystem>_queue_*`: `gotcha_export_pending_jobs` →
  `gotcha_export_queue_depth`, `gotcha_export_oldest_pending_age_seconds` →
  `gotcha_export_queue_oldest_seconds`, `gotcha_export_failed_jobs` →
  `gotcha_export_queue_failed`, likewise for `gotcha_notify_*`;
  `gotcha_pipeline_queued_tasks` → `gotcha_pipeline_queue_depth`,
  `gotcha_pipeline_queued_bytes` → `gotcha_pipeline_queue_bytes`. Update your
  dashboards and alerts.
- Export metadata (the group id, the filter code, the pseudonymisation notice) has
  been taken out of the file bodies and is delivered alongside them instead: a
  `?meta=1` response on the download, attributes on the Exports page and a line in
  the "export is ready" email. CSV/JSON/NDJSON files can again be read with
  standard tools, with no special handling of the first line or the first element.
- The recommended heartbeat command is now `curl -fsS -X POST`; `GET` remains
  supported.

### Fixed
- The remote-probe launch command shown in the interface referred to an
  environment variable that no longer existed: a probe started by copying that
  command would not have come up.
- A heartbeat is no longer credited for requests marked as a prefetch or a link
  preview (messenger bots, antivirus proxies, browser prefetch): previously a link
  forwarded into a chat could silence a real alert.
- Posting a deploy marker with a body over the limit now answers `413` instead of
  `400` "malformed JSON", in line with the other ingest endpoints.
- The public status page requested its stylesheet without a version, promising
  caching proxies a different policy than the rest of the interface.
- The export form now validates the status and the level against a closed set:
  previously an arbitrary string was stored in the job and displayed on the list
  page. Form errors now name the reason instead of a generic "Action failed".
- `GOTCHA_DEPLOY_RETENTION_DAYS` rejects a negative value at startup — previously
  it silently disabled the deploy-marker cleanup.
- A missing translation key is now observable: a log warning (at most once per
  minute per key) and a metric. Rendering behaviour is unchanged.
- The `host_incidents.current_value` and `peak_value` columns are now `NOT NULL` —
  the schema no longer allowed a state on which reading an incident failed.

## [0.23.0] - 2026-08-27

### Added
- The log quota is now configurable in organisation settings alongside the other
  quotas. The documentation described this setting, but the form had no row for
  it: the quota was set once at organisation creation and could not be raised for
  an existing organisation afterwards.
- Notifications now name the project — in the email subject, in the body and in
  the webhook payload. Previously the project was identified only by a numeric
  id, which made an alert unrecognisable when one channel served several
  projects.
- New metrics in `/metrics`: `gotcha_ingest_key_rejections_total{reason}`, plus
  liveness and tick-duration metrics for the metric, trace and profile
  evaluators, the escalation scheduler and the uptime monitoring loops.

### Changed
- The constrained profile (`docker-compose.small.yml`) no longer pins `GOMEMLIMIT`.
  The application derives its heap ceiling from the container's cgroup limit on its
  own (80% of `mem_limit`), and the pinned value only overrode that mechanism —
  it predates it. The effective ceiling goes from 200 MiB to 204.8 MiB.
- `docker-compose.yml` no longer publishes the application port on every network
  interface: by default it listens on `127.0.0.1` only. Without this, plain HTTP
  and an open `/metrics` (unauthenticated telemetry) stayed reachable from
  outside, bypassing the HTTPS proxy. **Who is affected:** installations with no
  reverse proxy that opened the interface directly at the server's address — that
  access disappears. **What to do:** the recommended path is a reverse proxy on
  the same host — a loopback bind is enough for it, and
  `proxy_pass http://127.0.0.1:59080` keeps working unchanged; the quick path is
  to add `GOTCHA_BIND=0.0.0.0` to `.env`, which restores the previous behaviour,
  remembering that plain HTTP and `/metrics` then face outwards again.
- Uptime recovery notifications now go only to the channels that received the
  alert for that incident, matching every other incident source. Previously they
  went to every channel deliverable to the monitor or the project at closing
  time, so a channel added after an incident had started could see "incident
  closed" without ever having seen "incident opened".

### Fixed
- Deleting a project left its logs behind in ClickHouse indefinitely (until they
  aged out on their own retention schedule), even though the interface reported
  the deletion as successful.
- Deleting or exporting an end user's personal data (right of access/erasure) did
  not cover logs.
- The backup instructions did not include the logs table. Restoring from a backup
  by the book silently lost the entire log history, with no error to notice it by.
- The issue export could silently skip active groups: it paged through results
  ordered by "last seen", a column that keeps changing while the export is
  still running, so a group that received a new event mid-export could jump
  ahead of the page already read and never get read at all — while the export
  still reported itself complete. The export now takes a fixed snapshot of
  which groups match the filter, in the same "most recently active" order,
  before it starts reading rows, so a group's activity changing mid-export can
  no longer make it disappear. A group created after the export started is not
  included, by design — the file reflects the state at the moment the request
  was made, not a moving target. Row order in the file is unchanged.
- Submitting the "Exports" page's own request form (the one with no period
  selector of its own) silently inherited whatever time window was last set on
  an unrelated screen (logs/hosts/metrics/issues), through a cookie those pages
  share — instead of the "all time" default the page claimed. It now always
  defaults to "all time" unless a period is passed explicitly, and the period a
  request was made for is now shown in the request list.
- Retrying a bulk issue action or a subject data erasure request that ended up
  affecting nothing (e.g. the selected issues were already in the target
  status, or a repeated erasure request) showed the raw, untranslated message
  key (e.g. `flash.subject_purged`) instead of a readable confirmation.
- A monitor's "down" notification that failed to send (a dead email/webhook
  channel) had no real retry: the only retry path was tied to a 5-minute
  dependency-suppression grace period, so an outage shorter than that got no
  notification at all, ever — neither the "down" nor, since it was never sent,
  the eventual "up". A failed delivery is now retried on the very next check,
  independent of that grace period, up to 5 attempts. If the channel is truly
  dead and every attempt is exhausted, the incident now carries a visible
  "notification not delivered" badge in the interface — previously it looked
  exactly like any other open, unacknowledged incident, so a permanently
  broken channel meant nobody found out even by looking.
- Uptime monitors were the only incident source not covered by escalation
  policies or acknowledgment: a site going down could not be escalated to
  further channels over time, and there was no way to acknowledge it to stop
  paging. Both now work the same as for hosts, metrics, traces, profiles, and
  SLOs.
- Escalation-step logging and level advancement could disagree if the process
  died between the two, in either direction (a duplicate page on the next
  attempt, or a silent gap in the escalation log with the level advanced past
  it). Logging is now safe to retry, and a logging failure no longer lets the
  level advance past it.
- Who acknowledged an incident was recorded but never shown anywhere in the
  interface.
- The escalation ladder editor silently dropped a channel from a step the next
  time the form was saved if that channel had stopped being deliverable in the
  meantime (e.g. a webhook's secret broke), with no warning at all. It now
  stays visible in the form, marked as undeliverable and why, and survives
  being saved as-is.
- On the dependency map, an edge label slid under the node rectangle: the text
  was drawn with no anchor and was then painted over by the node drawn next. It
  hit the busiest dependency deterministically.
- The Y-axis label on charts was clipped by the left edge of the image. It is now
  pinned so that it neither runs past the boundary nor intrudes into the plot
  area; with a very long label in a narrow field the plot area wins and the label
  is clipped on the left rather than overlapping the chart.
- The first and second X-axis labels could overlap: switching the anchor on the
  outermost tick shifted that label, and tick spacing did not account for it.
- Date labels on the event-frequency chart could overlap when the observation
  window began shortly before UTC midnight (the "24 hours" preset). The second
  label is now dropped entirely in that case — one date on the axis is better
  than two unreadable ones on top of each other.
- The availability bar on the public status page was drawn at its own 192 pixels
  and centred in the card instead of filling its width.
- The page title in the top bar was cut off hard, with no ellipsis — every title
  without exception on a 360px-wide screen.
- The event-frequency chart on the issue card was an unreadable smudge at 360px:
  the promised horizontal scrolling never engaged and the axis labels piled up on
  top of each other.
- Event context cards pushed the page wider than a phone screen, taking the whole
  page sideways with them.
- The public status page — the only page outsiders see — had no protection
  against wide content: a long monitor name (an FQDN) stretched the incident and
  maintenance-window tables, and the page with them.
- The code sample on the SDK setup page — the first screen a new user sees —
  wrapped in the middle of a token instead of scrolling horizontally.
- Expanding the export form on an issue card tore the page apart: the form stood
  in the flow behind the last button of its row, leaving a hole and pushing
  everything below it down.
- A failed ClickHouse migration alongside a successful PostgreSQL one no longer
  makes rolling the version back impossible. PostgreSQL compatibility markers are
  now written right after its own migration rather than in a common tail after
  both schemas — previously this scenario required restoring the database from a
  backup, even though the PostgreSQL changes themselves were safely additive.
- Ingest rejections caused by a wrong or missing key no longer pass without a
  trace: they are counted in a metric labelled by reason and written to the log.
  An instance could previously turn away thousands of events while the interface
  showed nothing wrong.
- A trailing slash in `GOTCHA_BASE_URL` no longer ends up in generated links
  (invitations, the OAuth return address, the uptime check command).
- Stale-data cleanup now also runs at startup, not only an hour in: with frequent
  restarts, exports, delivery logs, sessions and escalation history were never
  cleaned up at all and the disk budget was never released.
- The PostgreSQL connection pool now has explicit bounds (connection count and a
  statement timeout) — it had none at all.
- The startup warning about running without background evaluators named four
  loops out of six: the SLO check and the escalation scheduler went unmentioned,
  although the flag gates them too.
- Issue alerts were assembled in two different locales at once: the subject and
  the body were built in the instance locale, while the project name and the
  anonymised text for external channels were built in the default one.
- For uptime monitoring, a failure to record which channels had received the
  alert (escalation step 0) was not retried: a channel that genuinely got the
  alert could permanently lose its recovery notification because of a single
  write failure. That record is now retried by the same mechanism as for every
  other incident source, without re-sending the alert itself.
- `install.sh` did not apply `GOTCHA_AGENT_ENVIRONMENT` or `GOTCHA_AGENT_ROLE`:
  the documentation described them alongside the other install-time variables,
  but the script never read them or wrote them into the agent's configuration —
  exporting one before running the installer silently did nothing.

### Security
- An unauthenticated request to the login/signup forms could make the rate
  limiter remember keys that grew with the size of a submitted field, with no
  bound on the resulting memory use. Rate-limiter key length is now capped, and
  the authentication forms' request bodies are now capped in size as well.
- The rate limiters had no ceiling on the number of distinct keys they could
  accumulate: a flood of requests with distinct keys could grow a limiter's
  map without bound. Worse, all three password/SSO login entry points
  (login, registration, and SSO login forms) checked the shared per-account
  limiter before its much cheaper per-IP limiter, so a single IP submitting a
  stream of made-up email addresses to any one of them could fill that map
  in seconds — after which every real login attempt on the installation was
  denied outright once the map was full. All three now check the per-IP
  limiter first, closing that path; every limiter also enforces its own hard
  cap on distinct keys (sized to what it protects) and denies
  previously-unseen keys once at capacity, logging the event, rather than
  growing forever or silently dropping protection. Cleanup — both the
  routine kind and the one triggered by hitting capacity — is rate-limited
  to at most once per window, so it can no longer be turned into a
  full-map scan on every request once an attacker holds a limiter at its
  cap.
- Exporting events with "include PII" turned off still leaked personal data
  through fields the mask never reached: `stacktrace` (local frame variables)
  and `breadcrumbs` (URLs with query strings, HTTP crumbs) were not scrubbed at
  all, `user_id` was written out raw even though SDKs commonly put a login or
  an email address in it, and `message`/`exception_value` skipped the same
  free-text scrubber already used at ingest. All of these now go through the
  same masking as `request`/`contexts`; `user_id` is replaced by a stable
  per-export pseudonym rather than a fixed placeholder, so the file still
  supports counting unique affected users without exposing who they are.

### Documentation
- The privacy page did not mention logs anywhere — not among the personal data
  processed, and not in the description of what the subject data export/deletion
  right covers. Both are now documented.
- Added documentation pages for escalation ladders and dependency-based alert
  suppression — both features shipped without any documentation.
- `GOTCHA_RUN_EVALUATORS` was described as the gate for four background loops
  when it gates six: the SLO evaluator and the escalation scheduler were not
  named. With `web` and `ingest` deployed separately and the flag left off, SLO
  alerts and escalation never fired at all.
- The feature list in the README did not mention logs, SLOs, deploy markers,
  exports, escalations, maintenance windows, service recipes, incident groups or
  the dependency map.
- The permission table in "Teams" and the "operator" entry in the glossary lagged
  behind the role's actual permissions.
- The glossary claimed an alert rule is bound to the channels selected for it; in
  fact a rule notifies every enabled channel of the project.
- Two previously undocumented environment variables are now described:
  `GOTCHA_ESCALATION_INTERVAL` and `GOTCHA_DEPENDENCY_SETTLE_SECONDS`.
- The `GOTCHA_MAX_BUFFER_BYTES` comment in `.env.example` gave the wrong numbers:
  five writers totalling 1.25 GiB at a 256 MiB default. There are six buffers
  (the span writer holds two), and the default is derived from the container's
  cgroup limit rather than being fixed.

## [0.22.1] - 2026-08-27

### Fixed
- Exports: the `url` column of an issue-groups export pointed at a page that does
  not exist, so every link in the file returned 404. It now points at the group's
  actual page.
- Exports: on a single issue's page the export form was laid out as a row inside a
  narrow popup — the format dropdown was clipped and the submit button stretched
  into a vertical slab. The "Export PII unmasked" checkbox sat on a line above its
  own label on all four export forms.
- Exports: the button on a single issue's page is now named in Russian throughout
  ("Экспорт событий группы" instead of a half-English "Экспорт событий issue").

## [0.22.0] - 2026-08-27

### Added
- Error and event exports (`/projects/{id}/exports`): queue a background job for a
  CSV/JSON/NDJSON file of a project's error groups or raw events, filtered by time
  range/environment, with download and delete on the page. PII (email/IP) is
  masked by default; raw exports are available only to org admins/owners.
  Finished files email the author and are kept for a limited time (seven days by
  default), then cleaned up by a background janitor.

## [0.21.0] - 2026-08-26

### Added
- Incident groups (alert correlation): an availability incident of a node
  (silent host / down monitor) now anchors a group; incidents of dependent
  nodes (hosts, monitors, host-scoped metric alerts, uptime SLOs) join it
  and stay quiet while the root is informing. Members released by the root's
  recovery re-notify and escalate again — the ladder restarts from the
  moment the group closed. Root notifications carry a "Dependent nodes: N"
  line.
- Groups form around the actual root of a cascade, including failures that
  travel top-down: when a node goes silent under an already-down parent, its
  children's earlier incidents still join the top root's group — even when
  that root is a monitor.
- Incident feed (`/projects/{id}/incident-feed`): open groups with expandable
  composition, out-of-group incidents across all six sources, and a
  recently-resolved section (last 24h). The composition shows who is quiet
  because the root notifies, who is suppressed by an unreachable parent
  (two distinct states that can coincide), and who has already resolved.
  An incident that outlives its group appears among ungrouped ones right
  away, pointing back to the group it came from.

## [0.20.0] - 2026-08-21

### Added
- MariaDB recipe (mysql receiver): config, detection, charts and recommended thresholds.

## [0.19.0] - 2026-08-21

### Added
- Service monitoring recipes: ready-made OTel collector configs, live data detection, preconfigured charts and one-click recommended thresholds for PostgreSQL, nginx, Redis and Docker.

## [0.18.0] - 2026-08-20

### Added
- Node dependency suppression: declare host/monitor dependencies so a failed parent silences its children's alerts (one notification instead of a storm), with a settling grace and storm-free recovery.

## [0.17.0] - 2026-08-20

### Added
- Notification escalation: each project can define a ladder of steps per severity (critical/warning) — every step widens who gets notified after a configurable delay from when the incident opened, for host, metric, trace/profile regression, and SLO incidents alike. An operator can acknowledge an open incident from its screen to stop further escalation, and a severity badge now shows on every incident (metric alert rules can override their severity instead of inheriting the source's default). Recovery notifications go out only to the channels that actually received an escalation step. A new Escalations screen configures both ladders per project, with a dry-run preview of what each would actually send.

## [0.16.0] - 2026-08-20

### Added
- Maintenance windows now silence notifications from every source in the project — uptime, hosts, metrics, regressions, profiles, SLOs, and error alerts — instead of just monitor checks as before. Windows also gained an indefinite type: check "No end date" for a window with no end, useful for maintenance of unknown duration. Data collection and incident tracking are unaffected either way; only outbound notifications are held.

## [0.15.0] - 2026-08-20

### Added
- Host threshold overrides: each of the 4 built-in host thresholds (disk/memory/load/silence) can now be overridden per host or per group of hosts sharing an environment/role label, on top of the existing project-wide setting. The cascade resolves host → role → environment → project → default, per threshold kind, with enabled/value resolved independently — so a level can inherit one and override the other. Every level offers three states: inherit, override, or turn off. Per-host overrides live in a new block on the host's card (read-only for non-operators, showing the effective value and its source); group rules by environment or role live in a new block on the threshold settings page.

## [0.14.0] - 2026-08-19

### Added
- Host labels: hosts can now be tagged with an environment (`deployment.environment` resource attribute or the agent's `GOTCHA_AGENT_ENVIRONMENT`) and a role (`host.role` or `GOTCHA_AGENT_ROLE`), both read-only and sourced straight from telemetry. The hosts list gets environment/role facet filters plus a "new" chip (hosts younger than 24h), an optional group-by-environment/role view, and a "new" badge on both the list rows and the host's own card.

## [0.13.0] - 2026-08-19

### Added
- Seasonal baseline for the regression detector: instead of comparing against a rolling daily average, the detector can compare each metric against the same window on the same day of the week over prior weeks (default 4, configurable 2–12) — cutting false alarms on services with a pronounced daily or weekly load profile, where the rolling baseline goes silent at night and rings during the morning ramp-up. It's a per-project toggle in the "Regressions" settings card, tagged with a "Seasonal mode" badge in the regressions list, and falls back to the rolling baseline automatically for any target that doesn't have enough seasonal history yet.

## [0.12.1] - 2026-08-19

## [0.12.0] - 2026-08-19

### Added
- SLOs and error budgets: define a service level objective (a target such as 99% over a rolling 1–90 day window) on any of three indicator types — availability (share of successful requests to a transaction), latency (share of requests faster than a threshold), or uptime (share of successful monitor checks). Each SLO tracks its attainment and remaining error budget, and a two-window burn-rate alert opens an incident only when both a long and a short window are burning the budget above the threshold (default 14.4) and closes it when the short window cools — notifying through the existing alert channels. A new SLO screen lists every objective with its current attainment and budget; the detail view adds a budget-burn chart and incident history. Maintenance windows are excluded from every calculation, and each evaluation clips its window to the available telemetry retention.

## [0.11.0] - 2026-08-18

### Added
- Deployment markers: CI can report each release with a single request (`POST /api/{project}/deployments/`, authorized with the project's `sentry_key`). Reported deployments show up as version-labelled vertical markers on the performance, metrics, host, and uptime charts, in a "Deployments" list under the Performance area, and as an "after deploy vX" note next to any regression that started within 7 days after a release — so a regression can be traced back to the change that most likely introduced it.

## [0.10.0] - 2026-08-18

### Added
- Dependency map: the new "Dependencies" screen under Transactions shows a service's external dependencies (databases, caches, outbound HTTP calls) with call volume, latency (p50/p95), and error rate — derived from traces you're already collecting, no extra setup required.

## [0.9.0] - 2026-08-18

### Added
- Logs are now cross-linked with errors, traces, and hosts: an error's detail page offers "Logs around this event", a trace's waterfall offers "Logs for this trace", and a host's card offers "Host logs". The logs screen accepts a `trace_id` filter shown as a removable chip.

## [0.8.0] - 2026-08-18

## [0.7.0] - 2026-08-18

### Added
- Log ingest: OTLP/HTTP (`POST /v1/logs`, protobuf and JSON) and newline-delimited JSON (`POST /logs`) both accept structured log records, authorized with the project's public key the same way as metrics. Severity is canonicalized to a fixed six-level scale (`trace`/`debug`/`info`/`warn`/`error`/`fatal`) from either OTLP's `SeverityNumber` or a free-text level. Logs are stored in ClickHouse with their own monthly quota (`GOTCHA_DEFAULT_LOG_QUOTA`) and retention (`GOTCHA_LOG_RETENTION_DAYS`, 14 days by default). The log body goes through the same unconditional URL scrub (query-string tokens, basic-auth) as error messages, and drops from an exhausted log quota now show up in the organization's usage banner alongside events/transactions/metrics/profiles.
- A new logs screen (`/projects/{id}/logs`) makes stored logs browsable: filters for time range, severity, service, environment, and full-text search over the body; a newest-first list with expandable rows (full body, attributes, trace/span IDs); keyset ("show older") pagination; a stacked volume-by-severity histogram; built-in facets (severity, service, environment) with counts and click-to-filter; auto-discovered attribute-key facets with lazily loaded top values; and a typeahead autocomplete endpoint for attribute keys. Attribute filters (`?attr=[res:]key:value`) support exact match only, and the time window is clamped to `GOTCHA_LOG_RETENTION_DAYS`.

## [0.6.2] - 2026-08-17

### Changed
- Building the image no longer reaches the internet for Go modules: dependencies are vendored (`vendor/`) and the build runs with `-mod=vendor`, so `make up-rebuild` works in closed networks with no outbound access. Previously the build ran `go mod download` against `proxy.golang.org`, which failed behind a restricted network.

## [0.6.1] - 2026-08-17

### Fixed
- The endpoint list (`/performance`) no longer issues one ClickHouse query per row to build sparklines — all rows are fetched in a single grouped query, so the page opens without delay on projects with many endpoints.
- Clicking a "slowest trace" whose spans have already passed their retention no longer returns a bare 404: a clear "trace details are unavailable" state is shown instead (span-level detail is kept for a shorter time than the transaction summary). The retention window is read from `GOTCHA_SPAN_RETENTION_DAYS`, so the message and the link removal are correct for any configured retention, including "keep forever".
- The "Apdex threshold" field on the endpoint page described the Apdex index (0..1); its help now explains the threshold — the target response time in milliseconds. The 0..1 explanation stays on the Apdex index column.
- `GOTCHA_AGENT_DIST_RATE_PER_MIN=0` now removes the agent distribution rate limit (consistent with `0` meaning "no bound" elsewhere) instead of blocking distribution with a 429 for everyone.

### Documentation
- Added `GOTCHA_HOST_EVAL_INTERVAL` to the configuration reference (previously linked from the Hosts guide but missing). The README and upgrade guide now cover the second `gotcha-agent` binary and that host agents are updated separately from the instance.

## [0.6.0] - 2026-08-15

### Added
- A native `gotcha-agent` is now the default, recommended way to connect a host: a single dependency-free binary installed with one command run from the instance (`GOTCHA_AGENT_ENDPOINT=... GOTCHA_AGENT_KEY=... sh -c "$(curl -fsSL <base>/install.sh)"`), running as its own unprivileged systemd service. It collects the same `system.*` metrics as the shipped OpenTelemetry Collector config, plus `system.uptime`, and buffers roughly an hour of undelivered data in memory so a brief instance outage doesn't lose metrics. The binary and installer are served by the instance itself (`GOTCHA_AGENT_DIST_DIR`), so installation works in closed networks with no outbound internet access. Updating is the same command run again without the environment variables. A host's card now shows the installed agent's version and an "update available" badge when it's behind the instance.
- `system.uptime` was added to the collector config the "Hosts" onboarding hands out, so uptime shows on a host's card regardless of which collection path (agent or `otelcol-contrib`) is in use.
- The instance serves the installer and the binaries at two new public routes, `GET /install.sh` and `GET /agent/{file}` — unauthenticated (installation would be impossible otherwise) and rate-limited, with the binary route (`GET /agent/{file}`) behind its own separate per-IP limiter; if a reverse proxy with a path allowlist sits in front of the instance, add these two to it. The distribution rate limit is set by `GOTCHA_AGENT_DIST_RATE_PER_MIN` (120 requests per minute by default — about 60 hosts a minute from one IP, since an install costs two requests).

### Changed
- Host onboarding now leads with the agent as the default connection method; the OpenTelemetry Collector (`otelcol-contrib`) remains a fully supported alternative for platforms or fleets the agent doesn't cover.

## [0.5.1] - 2026-08-14

### Security
- Rebuilt on Go 1.26.6, which closes seven vulnerabilities in the Go standard library that the shipped binary was exposed to: quadratic complexity in `net/url` path resolution (GO-2026-6218), unbounded post-handshake messages in `crypto/tls` (GO-2026-6090), a missing `ReadHeaderTimeout` on unencrypted HTTP/2 in `net/http` (GO-2026-6089), unbounded recursion in the `encoding/xml` (GO-2026-6088) and `encoding/asn1` (GO-2026-5972) decoders, a parser panic on malformed SVCB/HTTPS DNS records in `golang.org/x/net/dns/dnsmessage` (GO-2026-5942), and an IDNA Punycode label check in `golang.org/x/net/idna` (GO-2026-5026). No application code changed; the toolchain floor in `go.mod` moves from 1.26.5 to 1.26.6.

## [0.5.0] - 2026-08-14

### Added
- A new "Hosts" section shows system metrics for the servers your application runs on — CPU, memory, disk, network, load average, and process count — collected via the OpenTelemetry Collector (`otelcol-contrib`) and tagged with `host.name`, kept separate from application metrics. Four built-in thresholds (disk, memory, load, and "went silent") open and notify on incidents out of the box, with sane defaults and per-project fine-tuning — no manual alert rules to write. The empty-state onboarding and threshold settings page hand you a ready-made collector config (base URL and project key already filled in) to copy onto the server. System metric names (`system.*`) are now hidden by default behind a toggle on the project's metrics list, so a connected host's metrics don't drown out application metrics there. The new `GOTCHA_HOST_EVAL_INTERVAL` variable (default 60 seconds) controls how often the background loop evaluates host thresholds. A single project holds up to 1000 hosts, and hitting that ceiling is visible in the log and in the `gotcha_host_registrations_rejected_total` counter. The evaluator's own liveness and host registration failures are now published on `/metrics` — `gotcha_host_evaluator_last_tick_timestamp_seconds`, `gotcha_host_evaluator_tick_duration_seconds`, `gotcha_host_registration_failures_total`, `gotcha_host_registrations_rejected_total`. A "Silence" incident is no longer opened for a host observed for less than the threshold (ephemeral pods), nor opened for every host at once in the first minutes after the product restarts — our own downtime no longer looks like a fleet-wide outage. When a host stops reporting past the metric-retention window it is retired rather than vanishing silently: its still-open incidents are closed with a notification, then the host is removed. When detail delivery to a channel is turned off, host alert notifications no longer carry the host name in their link — they point at the hosts list instead.

## [0.4.12] - 2026-08-12

### Added
- Project team members can now manage a project's day-to-day monitoring — monitors (create, edit, pause/resume, delete), the heartbeat ping token, maintenance windows, status-page content, issue alert rules, and metric alerts — without being promoted to organization admin. Alert channels stay owner/admin only, since a channel's recipient and secret (a bot token, an SMTP address, a webhook URL) are credentials and personal data rather than an operational setting; a team member who isn't owner/admin sees the channel list and delivery log with recipients masked instead. Status-page publication (the "Published" toggle) and project/organization settings are unchanged, also owner/admin only. A member with no team attached to a project gets the same 404 as someone with no access at all when visiting that project's operator pages. Monitor header values (e.g. an `Authorization` header on an HTTP check) are now encrypted at rest, the same way alert-channel secrets already were.
- On an issue's detail page, two buttons copy the selected event's full context to the clipboard as **Markdown** or **plain text** — the exception and message, the complete stack trace (files, lines, functions), the HTTP request (method, URL, query string, headers, body), contexts, tags, and breadcrumbs — ready to paste into an AI model for a fix suggestion, instead of copying the pieces by hand. The copy uses the clipboard API with an `execCommand` fallback for bare-HTTP LAN deployments, and works without page-level JavaScript beyond a small progressive-enhancement script.

### Changed
- A status page's public address is now an immutable, opaque key (`/status/p_...`) instead of a human-chosen slug. A slug was unique across the whole instance, so picking names at creation time doubled as a probe for whether another organization already held a given name — a cross-org leak — and let short, desirable names get squatted on; the key removes both. Existing `/status/<slug>` links keep working, answered with a 301 redirect to the new address. The slug field is gone from page creation; the page's public name is now its title.

### Fixed
- The default deployment could be OOM-killed under sustained load with a slow ClickHouse. The event and span writer buffers were capped by row count, but a client controls row size, so the buffers could outgrow the container's memory limit before that cap engaged. The buffer byte-ceiling is now derived automatically from the detected memory limit (still overridable with `GOTCHA_MAX_BUFFER_BYTES`), and the ingest queue's byte accounting now includes the span data and tags it previously ignored.
- Dropped events no longer disappear from usage. Events lost to a full queue, a storage error, or a handler panic — and events dropped when a writer buffer overflows under overload — are now attributed to the organization in `org_usage.dropped_*`, so usage reflects real losses instead of hiding them.
- A delivery-channel secret that can't be decrypted (for example after `GOTCHA_SECRET_KEY` is rolled back to a development key) is no longer treated as a live secret: the channel is flagged as needing attention instead of silently shipping ciphertext and failing delivery.
- The alert for an issue's first occurrence is no longer lost when throttling runs before the alert is enqueued, and the notification worker now recovers from a sender that panics instead of taking the delivery loop down with it.
- Monitor fixes: an HTTP `HEAD` check combined with a response-body assertion no longer always fails validation; maintenance-window and uptime-consensus edge cases were corrected; and the surface that could expose a monitor's stored header values to a non-admin operator was narrowed and is now covered by a regression guard.
- An OAuth invitation is no longer consumed when identity linking fails after the invite was accepted: the just-created account is rolled back and the invitation stays pending, so the invitee can sign in again without being re-invited.
- `?period=all` no longer renders an empty page on the issue, monitor, and other time-ranged views.

## [0.4.11] - 2026-08-10

## [0.4.10] - 2026-08-05

### Testing
- The shared PostgreSQL and ClickHouse containers are no longer swept out from under a running suite. The container reaper owns containers per session — one `go test` invocation — and removes them ten seconds after that session's last process disconnects. Ours are shared and reused by name, both across the packages of one run and across runs, so neither boundary fits that ownership: between two package binaries nobody is connected to the reaper, and with `-p 1` (mandatory, since starting containers in parallel brings the machine down) that gap is the compilation of the next binary — tens of seconds under `-race`. It swept two CI runs on 2026-08-05 mid-flight, in packages nothing had touched. The reaper is now off for these containers and `make test-env-down` removes them, so their lifetime is stated rather than raced for.

## [0.4.9] - 2026-08-05

### Interface
- Checkboxes and radio buttons are drawn by the product instead of the browser. The native control's own border measures about 1.06:1 against the surface — a third of the contrast WCAG 1.4.11 asks of a control boundary — so an empty checkbox was barely visible, and the previous remedy drew a border around the native square. That never sat right: the browser paints its fill inset from the element's edge, so the extra line ran around the control with a gap instead of along it, and read as a stray frame. With the control drawn from scratch the border *is* its edge, the checkmark is a shape rather than a font glyph, and both states look deliberate in either theme. The 18×18 target size now also survives inside labelled checkboxes, where an override had been quietly restoring the browser's 13×13.
- A checkbox with an explanatory hint gets a layout of its own. Reusing the text-field wrapper put the box above its own caption in dimmed small type, because that wrapper stacks a label over its input — correct for a text field, wrong for a checkbox.

## [0.4.8] - 2026-08-05

### Documentation
- The `GOTCHA_NET_MTU` section called the MTU mismatch almost always harmless because the kernel reports the narrow link and the connection adapts. That holds for the outbound direction only. Inbound packets are sized by the remote end from the MSS the container advertised, and it shrinks them only on an ICMP "fragmentation needed" from a router on the path — which is neither your side nor your control. The section now derives the symptoms from that: some destinations work while others hang, the failure can vanish for ten minutes and return with the route cache, and the host always works because its own interface is already narrow. That last point is the trap, so the check is now the one that discriminates — a TLS request from inside the container, not from the host.

## [0.4.7] - 2026-08-05

### Fixed
- Checked checkboxes and radio buttons no longer carry a grey frame around them. The resting border exists so that an *empty* control stays visible — the browser's own is far below the contrast floor (WCAG 1.4.11) — but it was drawn in every state, and on a checked control the browser paints its fill inset from the element's edge, so the line landed around the fill with a gap rather than along it. It now applies only while the control is unchecked; the focus ring is unaffected.

## [0.4.6] - 2026-08-05

### Added
- A channel can be marked as **"This recipient is inside my perimeter"**, and details then reach it regardless of what its address looks like. The detail policy decides per recipient, and a Telegram `chat_id` carries nothing to decide on, so such a channel stayed external forever — on a self-hosted instance, where the operator and the recipient are the same person, the only lever left was `GOTCHA_EXTERNAL_CHANNEL_DETAILS`, which opens details to every channel of every project at once. The box is ticked by hand, one channel at a time, and is off by default, like the rest of the policy; channels carrying it show a "With details" badge in the table, so who receives personal data is visible without opening each channel in turn.

### Documentation
- The privacy page claimed the Telegram API endpoint could only be changed by editing the code. It has been a setting since 0.4.5 — the sentence outlived the release that made it false.
- `GOTCHA_NET_MTU` presented the MTU mismatch between the host uplink and the container network as the diagnosis. The mismatch is ordinary and almost always harmless: when the narrow link is the host's own interface, the kernel reports it and the connection adapts. The page now says so, and names the pair of signs that means the MTU really is at fault — large exchanges timing out while small ones pass, *and* an uplink below 1500 — plus what to do when the change doesn't help.

## [0.4.5] - 2026-08-05

### Added
- `GOTCHA_TELEGRAM_API_BASE` points Telegram delivery at a Bot API address of your choosing — your own `telegram-bot-api` server, or a reverse proxy on a network from which Telegram is reachable. Instances behind traffic filtering or a closed egress had one remedy, pinning `api.telegram.org` to whichever IP still answered through `extra_hosts`, which holds only until the addresses or the filtering rules change. An invalid value stops the instance at startup instead of turning into a timeout on every delivery.

- `GOTCHA_NET_MTU` sets the MTU of the container network, which Docker fixes at 1500 without looking at the host's uplink. A VPS behind a tunnel commonly has 1450, and then the container advertises an MSS the path cannot carry: small exchanges work, the first large one — a TLS handshake — is dropped silently, and the failure reads as a timeout on a connection that plainly exists. It affects everything outbound at once, so a monitored site can be reported unreachable because of the MTU of the container watching it.

### Documentation
- The app container's compose-only variables are documented: `GOTCHA_NET_MTU` with the symptom, the check (`ip -o link show`) and the fix, and `GOTCHA_MEM_LIMIT`, which existed since the ceilings were introduced but appeared in no reference file.
- The Telegram troubleshooting section explained the symptom through a single cause — IPv6 resolution without global IPv6 — and presented the IP pin as the cure. It now separates name resolution from reachability, gives the check for each, and orders the three remedies by how long they last, saying plainly that the pin is a stopgap. Outbound proxies (`HTTPS_PROXY`/`HTTP_PROXY`/`NO_PROXY`) are documented for the first time, including where they deliberately do not apply: webhook channels and uptime checks dial their targets directly so the SSRF filter keeps deciding on the address actually connected to.

## [0.4.4] - 2026-08-04

### Security
- The redirect guard at the `Location` header rejects control characters, closing a third form of the open-redirect bypass it already blocked in two others. Browsers strip tabs and newlines from a URL before parsing it (WHATWG URL), so `/<TAB>/evil.example` reaches the parser as `//evil.example` — a protocol-relative address pointing at another host — while passing the checks for `//` and `/\`. Go leaves such a byte in the header: only non-ASCII is escaped, and the `\r\n`-to-space replacement happens in the header serializer. No reachable exploit existed, because both callers pass the value through `url.Parse` first (it rejects control bytes), but that made the guard depend on its caller — exactly what it exists not to do. Reported by CodeQL as `go/unvalidated-url-redirection`.

## [0.4.3] - 2026-08-04

### Fixed
- Anonymized notification subjects are human-readable. A recipient outside the trusted perimeter used to get the raw event enum with a lowercase prefix — `[gotcha] new_issue` — instead of the `[Gotcha]` prefix and human captions every other subject carries. Redacted subjects and bodies now say what happened («[Gotcha] Новая проблема», "[Gotcha] Monitor is down") in the instance language, still without any details; a completeness test holds the label dictionary to every alert kind of every notifier.
- The sign-up page copy matches the registration mode. In `invite` mode the form warned about nothing and the dead end surfaced only after submitting; it now says up front that sign-up is invite-only and to use the link from the invitation email — the warning disappears when the visitor arrives by such a link. In `closed` mode the info page borrowed the invite-mode text and advised getting an invitation, which does not help there — it now honestly says new accounts are not created. A rejected submission shows one message instead of two nearly identical paragraphs.
- The invitation email names the organization and the inviter. The subject read "Invitation to a Gotcha organization" — on the Russian locale it read as an organization literally named «Gotcha» — and the body did not say who invites or where; on a multi-organization instance the recipient could not tell what they were joining.
- Large metric values are written compactly — `910M`, `1.25G` — instead of scientific notation: thresholds and incident values on the metric alerts page showed `avg > 8e+08`, unreadable for bytes. Chart axes shared the defect one step later (a value from a billion rendered as `1e+03M`) and use the same compact format now.
- The transactions table indicates its default sort. The list arrives sorted by throughput, but no column carried `aria-sort` or the arrow until an explicit click on a header.

## [0.4.2] - 2026-08-04

### Added
- `--migrate-force=N` and `--migrate-force-ch=N` clear the dirty flag an interrupted migration leaves behind. The error used to advise `migrate force N` — a binary the image does not ship. Only two targets are accepted, the current version and the previous one, because anything else is a typo that would silently shift the starting point of every future migration; the flag does not finish the migration, and says so. The startup errors now name the real command, and the upgrade docs walk through the whole situation.
- The compose stack is tunable through four substitution variables: `GOTCHA_PG_PASSWORD` and `GOTCHA_CH_PASSWORD` reach both the database container and the app DSN from one place (changing them on an existing install requires `ALTER USER` first — the procedure is in the configuration docs), `GOTCHA_PG_MEM_LIMIT` and `GOTCHA_CH_MEM_LIMIT` raise the database memory ceilings without editing the file.
- Events dropped because PostgreSQL was unavailable are now counted (`reason="storage_error"`). They were only logged, so the documented rule "no drops means events never arrived" sent operators to check their SDK during a database outage.
- The heap ceiling is derived from the container's memory limit at startup, in any deployment that sets one — compose, Kubernetes, systemd. Go does not read cgroup limits, so buffers used to grow past the limit until the kernel's OOM killer discarded all of them. An explicit `GOMEMLIMIT` still wins. Reported as `gotcha_memory_limit_bytes`.
- `docker-compose.yml` sets `mem_limit` (1 GB by default, `GOTCHA_MEM_LIMIT` to change) and a container healthcheck; the image gained `HEALTHCHECK`. A hung process used to sit `Up` forever, and there was no readiness signal during first-boot migrations.
- Delivery metrics: `gotcha_notify_sent_total`, `_failed_total`, `_retried_total`, `gotcha_notify_pending_jobs`, `_failed_jobs`, and `gotcha_notify_oldest_pending_age_seconds` — the last one is what tells an idle queue from a stuck one.
- Retention now covers summary records in PostgreSQL: issues and performance issues whose last event is older than `GOTCHA_RETENTION_DAYS`, and closed incidents and regressions. Open incidents are never deleted. Deletions are counted by `gotcha_entities_purged_total`.
- Schema versions carry a backward-compatibility marker, recorded in the database as migrations are applied. An older binary can now start against a newer schema when every migration it is missing is additive — rolling a release back no longer requires restoring from a backup. See Upgrading.
- `GOTCHA_INGEST_RATE_LIMIT`: the per-DSN ingest rate limit — previously a hard-coded 500 requests per second per project — is configurable; burst stays at twice the limit, and `0` disables it.

### Changed
- The database containers have memory ceilings (512m for PostgreSQL, 2g for ClickHouse by default). Without a cgroup limit ClickHouse assumes 90% of the **host's** memory is its own — on the recommended 4 GB that is 3.6 GB on top of the app's gigabyte, and the night-time OOM killer picks the fattest process. Both database healthchecks get a `start_period`, so the first boot on a minimal VPS no longer fails as "dependency failed to start" while the database was ten seconds from ready. The app container is hardened: read-only filesystem, all capabilities dropped, `no-new-privileges`, a tmpfs `/tmp`, and a pids limit — the full operator path (registration, project creation, event ingest) is verified to work under all of it.
- A build without git metadata says so instead of impersonating a release. `/version` and `gotcha_build_info` carry a `stamped` field, the About page shows a note, and the version string reads "0.4.1 (no build metadata)" — an image built with bare `docker compose build` produced a string indistinguishable from a stamped release, so "deployed exactly what you think" was unverifiable. The documented build path is `make up-rebuild`, which computes and stamps the git version.
- Each summary record in PostgreSQL is now purged by the retention of the data it describes, not by `GOTCHA_RETENTION_DAYS` alone. Metric incidents follow `GOTCHA_METRIC_RETENTION_DAYS`, profile regressions follow `GOTCHA_PROFILE_RETENTION_DAYS`, and resolved uptime incidents get their own `GOTCHA_INCIDENT_RETENTION_DAYS` (90 days by default) because they have no telemetry of their own while the public status page promises ninety days of history. **Resolved profile regressions are affected visibly:** with the defaults they are now removed after 7 days instead of 90, and on an instance with `GOTCHA_PROFILE_RETENTION_DAYS=1` after a day. A regression card whose samples are already gone shows nothing, which is why they should not outlive them; raise `GOTCHA_PROFILE_RETENTION_DAYS` if you need them kept longer.
- `/healthz` now answers 200 whenever the process serves HTTP, and no longer returns 503 when a database is unreachable. Readiness moved to the new `/readyz`. Pointing a liveness probe at the old behaviour restarted a healthy container on every storage outage, and each restart threw away the buffers that were waiting for storage to come back. Update anything that watches `/healthz` for readiness.
- Notifications are delivered concurrently (`GOTCHA_NOTIFY_CONCURRENCY`, default 4) and the worker keeps claiming batches while the queue is not empty. One dead webhook holding a 30-second timeout no longer delays every other notification.
- `gotcha_pipeline_dropped_tasks_total` gained a `reason` label: `queue_full`, `queue_bytes`, `storage_error`, `panic`, `closed`.
- Retention settings accept `0` as "keep forever": the ClickHouse TTL is removed instead of expiring data, and the configuration docs said so before the code allowed it. `GOTCHA_OUTBOX_RETENTION_DAYS` keeps its `>= 1` floor deliberately — the outbox is a working queue, not an archive.

### Fixed
- Outgoing notifications speak one language, chosen by the operator: `GOTCHA_LOCALE` (`ru` or `en`, default `ru`). The six senders used to write in a random mix — performance regressions in Russian, uptime and metric alerts in English, performance alerts glued an English frame around a Russian title. On a default (`ru`) instance uptime, metric, profile and issue alerts and the suppressed-alerts digest now arrive in Russian; the raw event enum in issue alert subjects (`new_issue: …`) became a human label, and the `[gotcha]` prefix is `[Gotcha]` everywhere.
- Performance finding titles are built at render time in the viewer's language. Detectors used to bake a Russian title into the stored row, which then leaked into the English UI and into notifications as-is. The row now keeps the kind and the parameter (migration `0058` extracts parameters from accumulated rows), so the list, the detail page, `<title>` and notifications agree with the viewer's — or the instance's — locale. Old rows that match no known prefix still show their stored text rather than a caption with no parameter. The i18n leak-debt list is burned down to an empty list with a ceiling of zero.
- The Yandex login button is captioned by locale — "Yandex" on the English UI, «Яндекс» on the Russian one. Provider captions come from the catalog; a generic OIDC provider with a custom display name is shown exactly as configured.
- A user with no accessible projects is not stuck: an owner/admin sees a create-project door instead of "ask your administrator" (they are the administrator), and every logged-in chromeless page — that dead end included — has a log-out button. An empty project list leads to the create-project modal on the same page instead of the first-run wizard.
- The issues list distinguishes "no events yet" from "nothing matches the filters": the second case now says so and offers a one-click filter reset instead of suggesting to connect the SDK to a project that is already reporting.
- Opening `/register` on a closed instance shows one informational paragraph; the same text is no longer duplicated as a red error banner. The banner remains for actual rejected submissions.
- A member whose role is insufficient gets an honest 403 on management pages — they already know the organization exists, and "not found" on a familiar page reads as breakage. 404 stays for non-members, so existence of other people's organizations is still not revealed.
- The performance section is called "Transactions" everywhere — rail, sidebar, heading, page title, breadcrumbs. "Endpoints" remains only as the table heading, where it names the data, not the section.
- The selected time window sticks: picking a preset stores it in a cookie and it becomes the default on the other pages, so navigating no longer silently resets the window. An explicit query always wins; custom date ranges and "all time" are deliberately not persisted.
- Switching projects keeps the current section — from Transactions of one project to Transactions of the other, falling back to issues when the section has no page for the target project. The probes breadcrumb is captioned "Organization settings" — where it actually leads — instead of "Members".
- Teams can be deleted. The action is confirmed on a separate page naming the team; memberships and project links go with it. Detaching a project from a team — which instantly revokes the whole team's access — now also asks for confirmation naming both sides.
- A notification channel can be tested right from the alerts page. The test message is sent synchronously, bypassing the queue: success is a flash, a delivery failure is shown with its reason — no more waiting for a real incident to find out the webhook URL had a typo.
- The invite form survives a validation error: the typed email and chosen role stay in place and the error is shown next to the form, not as a paragraph under the page heading.
- The getting-started checklist can be hidden permanently (a profile flag, migration `0059` — it does not resurrect on another device), and "invite your team or add a monitor" became two separate steps, each linking where it says.
- Platform normalization moved into the domain (`CreateProject`), so both creation paths — onboarding and the projects-page modal — get it; the modal used to store the raw form value.
- Error and flash messages follow one canon: capitalized, no trailing period. 224 catalog values were normalized and a guard keeps new ones in line.
- Without JavaScript a flash message no longer self-destructs: the auto-dismiss animation is gated on JS, matching the close button that never rendered without it — previously the message vanished forever with no way to have read it.
- The probe run command explains the `<gotcha-image>` placeholder and links the probes documentation; the checkbox column of the issues table has a screen-reader caption.
- The availability bar states are distinguishable without colour vision. The three fills used the text status tokens, which are all pinned to the same 4.5:1 text contrast and therefore nearly identical in lightness — under any colour-vision deficiency the bar read as one solid colour. The fills now have their own tokens spread apart in lightness (every pair at 3:1 or better, held by a test), and the "intermittent" bucket additionally carries a diagonal hatch pattern — a second channel that survives even monochrome rendering.
- An availability bucket where most checks passed is no longer captioned "down". The bar class and the tooltip caption were computed by two separate switches that had drifted apart: a bucket with 9 of 10 checks passing was painted yellow but announced as down. Both now derive from the same class-to-caption table, with a new honest caption for the intermittent state, and a completeness check fails the build if a class ever lacks a caption.
- The latency phase colours (DNS → TCP → TLS → TTFB) are readable in the light theme. The four fills were dark-theme literals baked into two places — the chart and its legend could not drift apart visually, but the lightest phase gave 1.81:1 against a white card. The phases are theme tokens now, each at 3:1 or better against the card, with the lightness still growing monotonically along the request timeline in both themes.
- The selected segment of the "One-off / Weekly" control meets text contrast. Its caption was painted with the accent token — designed as a button background under white text, not as text itself — giving 2.98:1 on the tinted background. The active segment now uses the link colour plus a translucent link-coloured border, the exact treatment of the language and theme switchers.
- Interactive control borders meet the 3:1 non-text contrast requirement everywhere. Seventeen selectors — the date-range picker family, issue filters, monitor and bulk-action buttons, the segmented control, the global input rule and others — still used the decorative border token (1.4:1 in the dark theme); all of them now use the control border token, and the guard's debt list for this rule is empty with a ceiling of zero.
- Every scrolling container is reachable and announced. Tables, chart panes, waterfalls and flame graphs scrolled only with a mouse: a keyboard user could not reach the container, and a screen reader announced nothing about it. All forty of them now render through one component that adds `tabindex`, `role="region"` and a label naming what scrolls, a visible focus ring, and a guard that rejects any literal scroll-class markup. Documentation tables get the same wrapper from the markdown renderer — and their `display: block` workaround is gone, so they are tables again for assistive technology instead of a stream of text.
- Empty states continue the page's heading structure instead of always rendering an `<h3>` — a list page whose only content was an empty state jumped from `<h1>` straight to `<h3>`.
- The "Window type" radio pair is a `fieldset` with a `legend`, so a screen reader announces what the two radios choose between; visually nothing changed.
- A modal reopened by the server after a validation error moves focus to its heading — the keyboard user used to stay at the top of the page with the error invisible; closing a modal returns focus to the element that opened it, and the error message is linked to the field it concerns via `aria-describedby`/`aria-invalid` instead of a `role="alert"` that never fired.
- The language switcher carries `aria-pressed` like the theme switcher; the three status-filter tab bars on the performance pages have accessible names instead of being anonymous "navigation" landmarks (a guard keeps them named).
- The pending-invitations block styled its hint text and revoke button with classes that do not exist in the stylesheet (`muted`, `btn-sm`) — the text now uses the standard hint style and the button the outlined danger style, and both classes left the undefined-class debt list.
- The date-range picker popup is no longer clipped on short pages. The content column carried `overflow-x: auto` — which by CSS rules also turns vertical overflow into a scroller — so on a page shorter than the calendar the popup was cut off inside a barely-scrollable column. Now that every wide element sits in its own scroll region the column-level scroller is gone: the page grows and the whole calendar is visible. Removing it also surfaced a set of narrow-screen (375px) overflows that the column scroller had been masking; all are fixed at the source — the issue events and endpoint web-vitals tables joined the scroll regions, tab rows scroll within themselves, the quota banner and issue meta wrap, long inline code breaks, and the screen-reader-only span no longer widens the document.
- Issue and performance-issue pages showed the literal text `@relativeTime(...)` instead of the "first seen / last seen" timestamps: the component call sat on the same line as the label text, where the template engine treats it as plain text.
- Transaction quota is charged for what is stored, not for what arrived. Both ingest paths debited the organization for every parsed transaction and only then dropped the ones deterministic sampling had not selected, so a project sampling at 0.1 paid ten times over — and `org_usage`, the source of truth for consumption, was wrong by the same factor. With tracing disabled the envelope path charged for transactions that were never written at all. Sampled-away transactions are not counted as quota drops either: they are discarded by the project's own setting, so the drop counter now subtracts from the number selected rather than the number received.
- Quota debiting takes one round trip instead of five. The row lock that keeps two concurrent ingests of the same organization from diverging is still there — it is now taken and released inside a single statement rather than across three network pauses. Migration `0057` adds the pre-image columns this needs on PostgreSQL 17, where `RETURNING` yields only the new row; they go away when the project moves to 18.
- Deleting a project or an organization no longer runs ClickHouse mutations inside the HTTP request. The request used to issue eight synchronous mutations per project with the execution-time cap lifted, so deleting an organization with twenty projects meant up to a hundred and sixty of them in one request; a write timeout left the telemetry of the remaining projects in ClickHouse forever, unreachable — their ids were already gone from PostgreSQL. The deletion now enqueues a purge request in the same transaction that removes the row, a background worker carries it out and drops the request only after every mutation confirms, and a daily reconciliation queues telemetry of projects that no longer exist (`GOTCHA_PURGE_RECONCILE_HOURS`). Queue depth and the age of the oldest request are exported as metrics, so an unfulfilled deletion is visible.
- Copying `.env.example` to `.env` no longer breaks the very first POST. Compose reads `.env` twice — for `${…}` substitution and through `env_file` — so five uncommented variables overrode the values compose sets itself: `GOTCHA_BASE_URL` came out with port 8080 against the published 59080, and every form submit, the first-user registration included, answered `403` with nothing in the log. The five are now commented out, each with a note on when uncommenting is right, and a guard fails the build if a variable that compose sets ever comes uncommented in `.env.example` again.
- A rejected cross-origin POST is visible now. 58 of the 60 origin-check branches answered a bare text/plain `forbidden` — the operator saw a 403 on registration with a green `/readyz` and an empty log. Every branch now goes through one path that renders an error page naming `GOTCHA_BASE_URL`, writes a throttled log line with the received `Origin` (suppressed repeats are counted, not lost), and increments `gotcha_web_cross_origin_rejected_total`; a guard keeps all branches on that path. Error pages also carry an explicit `Content-Type` — they used to ship without one.
- The container healthcheck follows `GOTCHA_ADDR`. Changing the listen port used to leave the probe knocking on the dead default `:8080`, marking a healthy instance unhealthy — a second, independent symptom of the same one-line change.
- Reminder notifications carry the full monitor, `retries` included; the query built it from its own column list and silently left the field at zero.
- Migration versions are parsed with an explicit ceiling (2³¹−1), and a name without a parsable version among the embedded migrations is an error rather than a silent skip: the number lives in a platform-sized `uint` and ends up in a `bigint` column, and a silently skipped file would carry no compatibility marker — which the schema gate reads as "start forbidden".
- Regression durations were shown a thousand times too high in the regression cards, alert emails, webhooks, and Telegram: the batched endpoint p95 query returned the raw microsecond value while every reader treated it as milliseconds. The same mix-up meant the absolute floor that suppresses false alarms on small values never engaged. Migration `0030` recomputes the affected rows; web-vital metrics were already in milliseconds and are untouched.
- The notification-budget summary email printed a raw timestamp (e.g. `2026-07-31T18:00:00Z`) instead of a human one.
- A public status page never shows more history than is actually retained: the window is capped by `GOTCHA_RETENTION_DAYS`. Shortening retention used to leave the page drawing 90 cells, most of them empty, which reads as a monitoring failure rather than a retention setting.
- Changing retention now logs a warning naming the old and new values. TTL is a property of the installation but is configured per replica, so replicas that disagree flip it back and forth — and every flip rewrites every part of the table.
- Shutting the process down no longer leaves up to five notifications waiting for the claim lease: the result of an attempt that already happened is written regardless of cancellation.
- The next retry time for a notification is computed by the database clock rather than the process clock.
- Claim windows for the notification outbox, alert throttling, and the alert budget are now computed by the database clock. A process whose clock ran fast could take another worker's lease and send an alert twice.
- Weekly maintenance windows keep the duration you configured across daylight-saving transitions. A 02:00–04:00 window collapsed to one hour on the spring transition and started an hour late on the autumn one, missing the first check.
- Open registration mode now provisions an account on the first OAuth sign-in without an invitation, as the docs promised — OAuth used to demand a pending invitation even under `open`. A pending invitation for the address, if any, is accepted along the way; `invite` and `closed` are unchanged.
- An event carrying a NUL byte (0x00) in any string field is stored instead of being lost. JSON allows NUL, PostgreSQL text columns do not: ingest accepted such an event with `200 OK` and then dropped it on the issue write — the sender believed it was delivered. NUL bytes are now stripped from every untrusted string on all ingest surfaces (events, transactions, OTLP, profiles).

### Security
- OTLP span attributes are capped before the maps are built, not after. A 10 MiB body (about 30 KB gzipped) carries roughly 1.2 million attributes, and parsing them cost about 100 MB on top of the body — measured at 184 MB for a million attributes. The cap is 256 attributes per span; `maxDataKeys` still applies among those.
- `hostOfURL` requires an absolute http(s) URL, so a webhook target like `ftp://…` or `//evil.example/x` no longer resolves to a trusted host when deciding whether event details may be sent.
- The post-login redirect is validated where the `Location` header is set, not only where the form field is parsed: `next` was sanitised on the way in and handed to `http.Redirect` unchecked twenty lines later. Both checks now share `isLocalPath`.
- Removing a member from an organization now revokes access to their teams' projects too. Removal used to clear only the organization membership row; the matching row in `team_members` stayed behind and kept granting access to issues, traces, profiles, and ingest keys. The invariant is now enforced by the schema (migration `0029`): a team membership cannot exist without the matching organization membership. The migration deletes any dangling team memberships that had already built up.
- Password registration by invitation now requires the token from the invite link, not just a matching email. In `invite` mode, an email match against a live invitation alone used to be enough — anyone who knew the invited address could register and receive the invitation's role without proving they controlled that address.
- OTLP/JSON request bodies nested deeper than 100 levels are now rejected with `400`. The body walk was unbounded recursion, so a gzipped body of a few kilobytes could crash the whole process with a fatal stack overflow.
- `POST /onboarding` now applies the same rule as `GET`: onboarding is for someone who has no project yet. Only the form was gated, so an invited member could create organizations, projects, and ingest keys in a loop.
- Ingest and service routes (`/healthz`, `/readyz`, `/version`, `/metrics`) answer with `X-Content-Type-Options: nosniff` and `X-Frame-Options: DENY`. They are registered on the root mux and by Go 1.22 routing precedence they shadow `/`, so they bypassed the security-header middleware entirely — while ingest also sends `Access-Control-Allow-Origin: *`.
- A monitor can only be assigned to a region the organization actually has. The form offered only valid regions, but the POST accepted any string, and a monitor in a region nobody leases is never checked — which looks like "no failures" rather than "no monitoring".
- The "back" breadcrumb rejects protocol-relative referers in the `/\` form, matching the three sibling functions that already did.
- Delivery channel secrets no longer travel in the notification outbox payload: the worker fetches the secret by channel id at send time, and migration `0025` strips the values already sitting in queued jobs. Upgrading from older versions calls for a one-off secret rotation — see /docs/upgrade (recorded retroactively: shipped in an earlier release).
- Alert notification detail exposure switched to a per-recipient trust policy: event details reach trusted recipients only, everyone else gets an anonymized message with a link; `GOTCHA_EXTERNAL_CHANNEL_DETAILS=true` lifts the restriction (recorded retroactively: shipped in an earlier release — see /docs/alerts).

### Performance
- The spike detector now asks ClickHouse once per rule instead of once per active issue. A project with 10,000 active issues cost 10,000 round trips every minute — and the number of issues is set by whoever sends events, through unique fingerprints.
- Regression evaluators batch their queries: profiles go from 1 + 2K queries per service to two, and traces from over two hundred per project to six. The profile evaluator also stopped walking every project in the installation — it now works from the services that actually have data.
- The cardinality guard caps the number of distinct field NAMES per project (200) and the total number of remembered values (about a million, `gotcha_cardinality_tracked_values`). Field names come from the sender just like values do, so "one field per event" bypassed the guard entirely.

### Accessibility
- Interactive controls use the contrast-checked border token again. Issue filters, monitor-type tabs, chips, and the language/theme switches had it overridden back to the decorative one — measured 1.40:1 in the dark theme against the 3:1 required by WCAG 1.4.11.
- Muted text meets 4.5:1 in both themes: "Unassigned" and the weekday headers in the date picker were at 2.70–3.12:1.
- Error and notice banners take the ink tokens (4.15:1 and 3.65:1 before), user initials and the quota-banner link take a new `--accent-ink` (4.05:1 and 4.45:1 on their pale backgrounds).
- The auto-dismissing flash leaves the accessibility tree instead of only fading out — keyboard focus used to land on an invisible close button — and its timer pauses while hovered or focused (WCAG 2.2.1).
- Language and theme switches, and row checkboxes, meet the 24×24 target size (WCAG 2.5.8); they were 33×22, 30×22, and 13×13.
- The assignee select and the four role selects have accessible names; focus is visible after the skip link; duplicate element ids are gone.
- Chart colours come from theme tokens rather than a hard-coded brand hex, and gradient ids are unique per document.

### Interface
- Pending invitations are listed on the organization settings page and can be revoked. Mistype an address and the link went to a stranger — with no way to see it or take it back, though the service could already do it.
- The issue list uses the same time-range control as every other page, including the hour preset and custom ranges, plus an "all time" option. A window picked on Performance no longer resets when you open Issues.
- Monitor validation errors are shown in the interface's language and next to the reason, instead of "монитор: uptime: invalid monitor: http url must be a valid http(s) URL".
- One-off maintenance windows are shown in their own timezone; incident durations and delivery timestamps are shown in words instead of "23m0s" and "2026-07-29T08:22:27Z".
- A relative timestamp ("5 hours ago") now shows the exact moment too, in all nineteen places it appears: hover it for the precise time, or read the `datetime` attribute for tooling.
- A custom date range typed by hand ("01.02") used to render as `DD.MM`, indistinguishable in either language from January the 2nd; it now renders as `YYYY-MM-DD HH:MM ZONE`, unambiguous and consistent with every other absolute timestamp in the interface.
- A metric alert rule's window showed raw seconds ("3600s", "86400s"); it now reads as a duration ("1 hour", "1 day").
- Monitor type, project platform, metric type, and rule aggregation are shown as human labels instead of their raw programmatic names, in both languages.
- A closed incident's duration on the public status page — visible to the instance owner's own customers, not just staff — is shown in words in the visitor's language, instead of the raw duration baked into the cached page.
- Reissuing a heartbeat token now asks for confirmation: it breaks a working cron job and cannot be undone.
- Consensus options, the search placeholder, the empty-issues title, the heartbeat grace period, and the alert throttle field are no longer English fragments in the Russian interface. Uptime columns no longer carry two names for the same thing.
- Web Vitals columns state their units in the header rather than only in a hover tooltip.
- The "Change assignee" control no longer looks disabled; modals close with Escape; soft hyphens no longer break Ctrl+F in the navigation rail; the quota banner breaks the rejected count down by kind; the incidents and teams pages gained the "What is this section?" panel.

### Documentation
- OTLP trace ingest (`POST /v1/traces`) is documented: it was fully implemented while the SDK page listed protocols exhaustively without naming it, so a team on OpenTelemetry would read that traces require a Sentry SDK.
- Headings carry anchors, and the anchors are transliterated rather than numbered — a link to a section no longer breaks when a paragraph is inserted above it.
- The difference between `invite` and `closed` registration is stated: under `closed` no account is created even against a valid invitation.
- The probe run command no longer references a non-existent `gotcha` image, in the UI as well as in the docs.
- Corrected: what `GOTCHA_SCRUB_ALLOW_KEYS=email` actually does, the full list of IP field names, the note that allow-keys is checked before the email/IP rules, the backup instructions (materialized views must not be restored), the `/healthz` and `/readyz` split, the evaluator interval being a default rather than a constant, and a field name in the uptime docs.
- `.env.example` is monolingual again and the scrubbing comment sits with its variables; `configuration.md` gained "Limits and evaluators" and "Observability and logs" sections so variables live where they belong.
- The installation steps set the secret key and `GOTCHA_BASE_URL` **before** creating the first user: registration is a POST, and with a wrong `BASE_URL` that very first POST answered 403 — the explanation lived in Troubleshooting instead of the path itself. The `.env` file is created with `chmod 600` in the same command: it holds the master key that encrypts channel and SSO secrets, and the backup docs already required 600 for its copy.
- What an `unhealthy` container does and does not get: `docker compose` does not restart one — the label in `docker ps` changes and nothing else (reacting to unhealthy is Swarm/Kubernetes). How to watch it from the outside (an uptime monitor on `/readyz` from another instance — exactly what the product does), and why there is deliberately no auto-healer holding the Docker socket: socket access is root on the host. The compose comment about the healthcheck now says the same instead of implying a restart.
- The `/version` field list names `stamped` and `go` — it claimed to be complete without the latter.
- Documentation reconciled with actual behavior across the board: retention semantics (including the shared `check_results` TTL and the status-page window), ingest rate limiting, registration modes at OAuth sign-in, `/readyz` versus `/healthz` in README and CONTRIBUTING, supported versions in SECURITY.md, time-range stickiness on the issues list, Russian labels for alert throttling, heartbeat grace and region consensus, the invite lifecycle, the container healthcheck URL flag, and the self-monitoring metrics list.

### Testing
- Route tests check that the route is actually registered: 43 of them asserted a 404 that an unregistered path returns just as well, so deleting any registration kept them green.
- A guard now fails when a key used in code is missing from both catalogs — a page rendering raw keys instead of column headers used to pass the whole suite. Dynamically built keys (issue levels, probe statuses, range presets, help sections, monitor error codes) are pinned by tests that read their value sets from the code.
- `internal/auth`, `internal/org`, and `cmd/gotcha` have coverage floors; `cmd/*` is measured as its own group rather than diluting the backend number. Thresholds can no longer be lowered by an environment variable — the ratchet is enforced, not agreed upon.
- Reusable test containers carry the image tag in their name: bumping the PostgreSQL version silently reused the old container, so the whole suite validated a different engine.
- Template tests assert column order, not just that a substituted value appears somewhere.
- The Cyrillic-literal guard matches «ё» and no longer treats `catalog.` or `dialog.` as a logging call.
- Guards that used to check a hand-picked list of known cases now walk the whole tree and check everything, with an explicit, capped exception list for anything not fixed yet. This catches, wherever it occurs rather than only where the old guard happened to look: a raw i18n key reaching a page in either language, an interactive control left on the decorative border instead of the contrast-checked one, a class referenced in markup but never defined in CSS, light- and dark-theme rule pairs drifting out of sync, a destructive SQL form the migration-safety check doesn't recognize, a mutating route with no `Origin` check, and a coverage floor lowered through an environment variable.
- A guard now fails on time or duration formatted outside `internal/humanize` — a literal or variable-held `.Format(...)`, `.Sub(...).String()`, or a literal `Duration.String()` — walking the whole tree with a capped, per-line exception list rather than a hand-picked set of known cases. It caught a place no past audit had: the notification-budget summary email.
- CI builds the Docker image the way the docs tell the operator to (`make build`, with full git history so the version gets stamped), validates both compose files, and boots the whole stack, waiting on every healthcheck and then asking `/readyz` — none of the compose file, the Dockerfile, or the healthchecks were exercised by CI before. `govulncheck` and a `go mod tidy` drift check gate every push. New guards parse the compose files: every service must carry a restart policy, log rotation, a memory ceiling, and a healthcheck with `start_period` — the class of defect where a service is added without its limits, which is exactly how the unbounded ClickHouse memory and the missing `start_period` appeared.

## [0.4.1] - 2026-07-27

### Documentation
- Docs pages for the time-range control and for reading a performance issue.

## [0.4.0] - 2026-07-27

### Added

- **One time-range control on every chart page.** Issues, performance and
  endpoint views, Web Vitals, metrics, profiles and the monitor latency chart
  now share a single time-window control — presets (1h / 24h / 7d / 30d) plus a
  custom range — where each page used to have its own fixed or ad-hoc window.
  The issue frequency and monitor latency charts, which had no window control at
  all, gain one.
- **Single-popup date-range picker.** Choosing a custom range opens one popup
  with a two-month calendar and the quick presets: click the start, click the
  end. It is a progressive enhancement — with JavaScript off the control falls
  back to the preset dropdown and two native date fields, still fully working.
- **Performance issues now explain the problem.** A perf-issue page opens with a
  plain-language "What's happening / How to fix" for its kind (N+1, slow query,
  HTTP flood), shows the full, un-truncated query from the offending span (with
  its operation, database and duration), and — when the SDK reports it — the
  code location (file, line, function) behind the query.
- **Tooltips that explain the numbers.** Hover any endpoint metric (p50 / p75 /
  p95 / p99, failure rate, Apdex, throughput) on the endpoint list and detail to
  see what it means; Web Vitals (LCP / INP / CLS / FCP / TTFB) and the
  performance and regression settings fields get the same hints.
- **Full request details on issues.** The request that triggered an error —
  method, URL, query parameters, body and headers — is captured (scrubbed for
  PII) and shown on the issue page.
- **"Back where you came from" navigation.** The back-link on a detail page now
  returns to the page you actually arrived from, not a fixed parent.
- **Pagination** on the incidents list and on a monitor's incident feed.
- The **issues list defaults to the "unresolved" filter**, still overridable.

### Changed

- **Charts span the selected window.** A 30-day window now draws all 30 days,
  with gaps where there is no data, instead of squeezing the axis to whatever
  range happens to contain data (Grafana/Elasticsearch behaviour); time labels
  thin adaptively so a wide window no longer overlaps them into an unreadable
  strip.
- Clicking a project name in the projects table opens its settings.
- A pass of UI-consistency polish: a distinct colour for "partial outage",
  chart x-axis and flamegraph fixes, equal-height alert-rule cards, a responsive
  docs index, and a centred status-page settings column.

### Fixed

- **Dark-theme contrast.** The time-range preset dropdown rendered white-on-white
  and the trace-waterfall span labels rendered black-on-dark — both now follow
  the theme, and native date pickers render in the active theme.
- Spacing above the quota and SSO save buttons in organisation settings.

## [0.3.2] - 2026-07-25

### Added

- **Per-check retries** for uptime monitors: a monitor can retry a failed check
  up to N times (0–10, 1s apart) before recording it, absorbing transient blips
  — such as a periodic front-side TLS-handshake tarpit that passes on an
  immediate retry — without raising false incidents. Orthogonal to the fail
  threshold (which counts already-recorded failures). Set it when creating or
  editing a monitor.

## [0.3.1] - 2026-07-25

## [0.3.0] - 2026-07-24

### Added

- **Low-resource deployment overlay** (`docker-compose.small.yml`) for minimal
  servers (2 vCPU / 2 GB): caps ClickHouse memory and event ingestion to fit
  constrained hardware. On a 2-core / 2 GB VPS it cut ClickHouse memory
  880 → 295 MB, disk 12 → 9.2 GB and load average 1.15 → 0.79. Apply it only on
  weak hardware — on a server with headroom it would throttle ingestion.

### Fixed

- **Uptime latency chart** now renders with axes, a millisecond scale, time
  labels, a phase legend (DNS/TCP/TLS/TTFB) and per-hour tooltips. Its scale
  is set by the drawn phase timings rather than the average total, so a single
  request timeout no longer flattens healthy bars into an unreadable row of
  stubs; hours above the scale are flagged with a marker whose tooltip shows
  the real total.
- **Availability bar** gained a distinct "partial" (amber) state: a monitor
  that is mostly healthy but has occasional failed checks no longer shows as
  fully red, so a ~90 %-up monitor reads as "occasional blips", not "down".
- Hardened integer parsing in configuration and migration-version handling
  (bounded conversions), clearing CodeQL incorrect-conversion warnings. No
  behaviour change — inputs are trusted operator env config and embedded
  migration filenames.
- ClickHouse system logs now carry a retention TTL and the PostgreSQL planner
  assumes SSD storage — universal defaults added to the base compose file;
  previously ClickHouse system-log disk usage grew without bound on any server.

## [0.2.1] - 2026-07-23

## [0.2.0] - 2026-07-23

## [0.1.0] - 2026-07-22

Initial feature set of the self-hosted release:

### Added

- **Issues / error tracking**: Sentry-SDK-compatible event ingestion,
  automatic grouping into issues, stack traces, breadcrumbs, tags/contexts.
- **Performance / tracing**: distributed traces and transactions, Web
  Vitals, performance-issue detection, and regression detection.
- **Metrics**: OTLP metrics ingestion, metric queries, threshold-based
  alert rules and incidents.
- **Profiling**: CPU/flamegraph profiles from Sentry profiling payloads and
  pprof, with profile regression detection.
- **Uptime monitoring**: HTTP checks from a built-in local region or remote
  probes (`--mode=probe`), incident detection, public status pages.
- **Alerting**: delivery via email, webhook, and Telegram; rules for new
  issues, spikes, metric thresholds, and performance/uptime regressions.
- **Organizations, teams and RBAC**: multi-tenant organizations, projects,
  and membership roles.
- **SSO**: generic OIDC, Yandex ID, and VK ID login, each independently
  configurable.
- **Privacy and safety defaults**: server-side PII scrubbing (IP/email
  zeroing, key-based redaction) and SSRF protection for outbound
  webhook/uptime requests, both on by default.
- **Configurable retention** per signal type (events/transactions, spans,
  metrics, profiles) via ClickHouse TTLs.
- **Per-project performance settings** and span retention overrides.
- Single-binary deployment (`gotcha`) with `--mode=ingest|web|uptime|probe|all`.
- In-product documentation (`/docs`) in English and Russian.
- Open-source project files: README, LICENSE (Apache-2.0), CONTRIBUTING,
  SECURITY, CODE_OF_CONDUCT, `.env.example`.
- Build version surfaced in the UI footer, an About page, `--version`, and
  `/version`.
