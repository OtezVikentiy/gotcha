# Monitoring gotcha itself

gotcha watches your services. This page is about watching gotcha — what it
exposes about its own health, and what to look at when you suspect it is losing
data.

## The endpoints

| Path | What it is for |
|---|---|
| `/metrics` | Prometheus-format counters about buffers, drops and insert failures. Never touches the database, so it answers even when PostgreSQL or ClickHouse is down — which is exactly when you need it. |
| `/healthz` | Liveness: answers 200 while the process serves HTTP. The body still carries component state (`postgres`, `clickhouse`, `version`), but it no longer affects the status code — put your liveness probe here. |
| `/readyz` | Readiness: the same fields plus `status`, but 503 while PostgreSQL or ClickHouse is unreachable. Put readiness probes and the container healthcheck here. |
| `/version` | Build metadata: `version`, `commit`, `date`, `go` (the Go runtime the binary was built with) and `stamped` — whether git metadata was baked into the build. `stamped: false` means the image was built outside `make` and the version is the source default, not a verified release. Reveals the exact version to anyone, unauthenticated — worth closing off just like `/metrics` ([Hardening your install](/docs/hardening)). |

Both endpoints share one cached probe: PostgreSQL and ClickHouse are pinged at
most once every 5 seconds, not on every request. The body's `checked_at` field
gives the RFC3339 timestamp of that measurement, so a caller always knows how
stale the state is.

The split matters: a liveness probe on an endpoint that fails during a storage
outage restarts a healthy process, and every restart throws away the buffers —
the very telemetry they were holding while waiting for storage to come back.

None of them require authentication and none expose personal data: `/metrics`
carries counts only, never event contents. The numbers still reveal your
traffic volume, so on a public instance `/metrics` is worth closing off at
the reverse proxy — see [Hardening your install](/docs/hardening) for ready
config snippets and the other service paths.

## When the container goes unhealthy

The stock compose file gives the `gotcha` container a healthcheck on `/readyz`.
The probe is a subcommand of the binary itself — `gotcha --healthcheck` — so it
survives a move to a distroless base where no curl exists. Its target URL is
built from `GOTCHA_LISTEN_ADDR` (host always `127.0.0.1`: the probe talks to itself),
so changing the listen port does not leave the probe knocking on a dead
`:8080`; for non-standard setups — TLS termination inside the container, a
different path — override it with `--healthcheck-url=<url>`.

But be clear about what the healthcheck buys: **`docker compose` does not restart an
unhealthy container.** A failed healthcheck only changes the label in
`docker ps` (reacting to unhealthy is a Swarm/Kubernetes feature); the
`restart` policy catches a crashed process, not a hung one. Check the state
and the last probe outputs with:

```bash
docker ps                                                # STATUS column: (healthy) / (unhealthy)
docker inspect --format '{{json .State.Health}}' gotcha-gotcha-1
```

To make that state visible from the outside, don't watch the label — watch the
service: point an uptime monitor at `/readyz` from another gotcha instance
(uptime monitoring of an HTTP endpoint is exactly what the product does), or
alert on your scraper's standard scrape metric — `up{job="gotcha"} == 0`. The
name `up` and its labels (`job`, `instance`) are written by the scraper
itself under the Prometheus format spec for EVERY target — it isn't one of
gotcha's own self-metrics listed below, and there's no `.Add` call for it in
its code; `job` comes from the scrape config's `job_name` (`gotcha` in the
example below) — adjust the rule if you use a different name or relabel it.

There is deliberately no auto-healer watching the Docker socket in the stock
setup: access to the socket is root on the host, and shipping that would trade
the security of the whole install for a scenario a supervisor solves better.

## Scraping

Any Prometheus-compatible agent works — Prometheus, VictoriaMetrics, Grafana
Agent, the OpenTelemetry Collector:

```yaml
scrape_configs:
  - job_name: gotcha
    static_configs:
      # 8080 is the in-container port; the stock compose publishes 59080
      # (GOTCHA_COMPOSE_PORT). Use whichever port the instance is reachable on for you.
      - targets: ["gotcha.example.com:59080"]
```

## What the metrics mean

**`gotcha_writer_buffered_rows{writer="…"}`** — rows sitting in memory, waiting
to be written to ClickHouse. Writers: `events`, `spans`, `metrics`, `profiles`,
`logs`, `uptime_results`. A healthy instance keeps this near zero and flushes
within a second or two. A number that climbs and stays high means ClickHouse
is not accepting writes.

**`gotcha_writer_insert_failures_total{writer="…"}`** — batch inserts that
failed. This is *not* data loss on its own: the batch goes back into the buffer
and is retried. A rising count with a stable buffer means transient errors are
being absorbed; a rising count *with* a growing buffer means the retries are not
succeeding, and you are heading for loss.

**`gotcha_writer_dropped_rows_total{writer="…"}`** — rows discarded because the
buffer hit its ceiling. **These are gone.** Any non-zero value deserves
attention; a growing one means you are losing telemetry right now.

**`gotcha_pipeline_queue_depth`** / **`gotcha_pipeline_queue_capacity`** — depth
and size of the ingest queue that sits between the HTTP handler and the workers.
Sustained depth near capacity means the workers cannot keep up, usually because
PostgreSQL is slow (every task upserts an issue).

**`gotcha_pipeline_queue_bytes`** — bytes held by tasks waiting in that queue.
The queue has a byte budget as well as a task count (`GOTCHA_MAX_INGEST_QUEUE_BYTES`):
a thousand small events and a thousand megabyte-sized ones are very different
loads at the same depth. When drops show `reason="queue_bytes"`, this is the
budget that ran out.

The naming canon for any queue is `gotcha_<subsystem>_queue_depth` /
`_queue_oldest_seconds` / `_queue_failed` / `_queue_capacity` / `_queue_bytes`
(as needed) — the shape `gotcha_purge_queue_*` already used below, and the
shape `gotcha_export_*`/`gotcha_notify_*` use further down this page. Before
the version where this paragraph was written, three subsystems named the same
"depth + age of the oldest item" pair three different ways
(`_pending_jobs`/`_oldest_pending_age_seconds` for export and notify,
`_queued_tasks`/`_queued_bytes` for pipeline) — the divergence only caught the
eye when reading a dashboard by hand.

**`gotcha_ingest_key_rejections_total{reason="…"}`** — requests rejected during
key authentication, before quotas and before the body is even parsed. None of
this ever reached a project, so it's invisible in that project's own drop
counters — this is the only place it shows up at all. The `reason` label
separates client-side mistakes from each other:

| `reason` | What happened |
|---|---|
| `missing_key` | a Sentry-style request arrived with no `sentry_key` at all |
| `invalid_key` | `sentry_key` was sent but doesn't resolve to any project (typo, revoked key) |
| `project_mismatch` | the key resolves fine, but to a project other than the one in the request path — usually a DSN copied into the wrong project |
| `missing_bearer` | an OTLP request arrived with no `Authorization: Bearer` header |
| `invalid_dsn_key` | the OTLP bearer token doesn't resolve to any DSN |
| `scope` | the key resolves and belongs to the project, but its type isn't allowed on this endpoint (see [Ingest keys](/docs/keys)); the log line carries the endpoint path |

A steady trickle is normal — scanners and stale SDK configs hit this. A step
change after a deploy usually means a DSN or project ID changed and one
sender wasn't updated.

**`gotcha_ingest_rejected_total{reason="…",signal="…"}`** — the same intake,
but coarser and across ALL rejection reasons at once, with a telemetry-signal
label (`signal`: `event`, `transaction`, `metric`, `profile`, `log`,
`deploy`). The metric above only breaks down key rejections and cannot say
which of the six inputs it concerns; rate limiting (`rate_limit`), an
organization's quota (`quota`), body size (`too_large`), and a saturated
ingest buffer (`overloaded`) were not visible in metrics at all — only in
that one endpoint's log. `reason` is a closed set:

| `reason` | What happened |
|---|---|
| `key_unknown` | the ingest key doesn't resolve: missing, mistyped, revoked, or resolves to a different project (all three cases from `gotcha_ingest_key_rejections_total` above collapse into this one reason — see it for detail) |
| `key_revoked` | reserved, never seen today: the key resolver does not distinguish "never existed" from "revoked" (both return `org.ErrNotFound`) |
| `rate_limit` | the per-DSN rate limit was exceeded (see `GOTCHA_INGEST_RATE_PER_SEC`) |
| `quota` | the organization exhausted this signal's monthly quota — the request was FULLY rejected (429); partial quota debits on a mixed envelope do not count here, only a full reject does |
| `overloaded` | this signal's ingest buffer is 95% full or more — the request is rejected WHOLE (503, `Retry-After`), nothing from the body was accepted, and a retry can't create duplicates. Unlike `rate_limit` and `quota` — limits on the client and the organization — `overloaded` is about the receiver's own state: the only one of the three that means "the server can't keep up" |
| `too_large` | the body exceeded the size limit |
| `malformed` | the body was read but did not parse: broken JSON/protobuf, a corrupt gzip/zstd header |
| `key_scope` | the same key-type rejection as `scope` on `gotcha_ingest_key_rejections_total` above, but labeled with `signal` — which telemetry kind that key type was denied |

The two key-rejection metrics deliberately coexist: one is narrow and exact
about the key itself, the other is broad and comparable across telemetry
signals.

The `overloaded` warning in the log is throttled — at most once every 5
seconds per signal, so that a flood of rejections doesn't itself add load
right when the system is already struggling. The counter still increments on
EVERY rejection, no exceptions. Sizing an overload by counting log lines
undercounts by an order of magnitude: under real overload there can be
hundreds of rejections a second, while the log shows at most one line every
five seconds. The metric, not the log, is the only reliable count of
rejections.

**`gotcha_ingest_deprecated_path_total{path="…"}`** — requests that arrived on
an ingest path that has been replaced. Three intake endpoints moved into
gotcha's own `/api/v1/*` namespace; the old paths still work, but every request
to them is counted here and answered with `Deprecation` and
`Link; rel="deprecation"` response headers. The list of paths, their
replacements, and the removal deadline live in the
[Versioning policy](/docs/versioning).

Watch it after upgrading: a non-zero rate means some sender still uses a path
that will be removed. Once every series here stays flat at zero, you are safe
for their removal.

**This metric is temporary.** It exists only to make that check mechanical, and
it will be removed in 2.0 together with the deprecated paths themselves. Do not
build a long-lived dashboard or alert on it — unlike the rest of the metrics on
this page, its name is deliberately excluded from the frozen observability
contract, precisely because the metric is temporary and disappears together
with the aliases in 2.0.

**`gotcha_ingest_profile_truncated_total{parser="…"}`** — pprof/Sentry profiles
that ingest ACCEPTED (200/202) but the decoder trimmed against one of its
internal caps (sample count, frame count per stack, the byte budget for
unrolling frames). The `parser` label is `pprof` or `sentry` — each has its own
decoder and its own caps, cutting independently of the other. This is not a
rejection — it never shows up in `gotcha_ingest_rejected_total` above; that
metric's `too_large` means the request was refused BEFORE decoding, based on
element counts, while this one means the profile was accepted but did not fit
its budget in full.

A non-zero value means a project's profiler data is incomplete: part of the
samples or part of one stack's frames were silently dropped for the client —
the response was a success and its body does not show this. The metric itself
does not carry which specific cap fired; that reason lives in the warn-level
log line next to the same event. The occasional hit on a very deep stack or a
very hot profiler is normal; a sustained rise means the sender's profiler is
configured for more depth/frequency than ingest can accept in full, and that
project's data should be treated as a partial sample until it is retuned.

**`gotcha_metric_points_clock_skew_total`** — metric points that arrived with a
timestamp from the future and were clamped to the receive time. To charts and
threshold rules a point from the future is otherwise as good as lost — a host
whose clock runs ahead would silently drop out of evaluation. Growth means some
sender's clock (an agent, an exporter) is ahead of the server's; which host is
in the log: for a lead of a minute or more the product writes a warning (at
most once a minute) with the host name, the number of points and the largest
lead over the period. The fix is time synchronisation on the sender
(`chrony`/`ntpd`).

**`gotcha_pipeline_dropped_tasks_total{reason="…"}`** — events and transactions
the pipeline threw away. Also unrecoverable. The `reason` label tells you what to
fix:

| `reason` | What happened | What to do |
|---|---|---|
| `queue_full` | processing cannot keep up with ingest | more workers, faster PostgreSQL |
| `queue_bytes` | the queue's byte budget ran out — tasks are larger than usual | check `GOTCHA_MAX_INGEST_QUEUE_BYTES` and event sizes |
| `storage_error` | the write to PostgreSQL failed (usually an upsert timeout) | fix the database; the queue is not the problem |
| `panic` | the handler crashed on one item | a product bug: send it to us with the log |
| `closed` | ingest was already stopping when the event arrived | normal during shutdown; steady growth means a restart loop |

The split matters because the first two are cured by queue size and the third is
not: no queue is large enough to make an unavailable database available.

**`gotcha_pipeline_backpressure_waits_total`** / **`gotcha_pipeline_backpressure_wait_seconds_total`**
— how many times an ingest worker waited for room in a saturated write buffer
(the event batcher or the SpanWriter) before writing to it, and how long it
waited in total. A queue of a thousand already-accepted tasks sits between the
front door and that buffer: without this wait, a worker would push tasks into
the full buffer unconditionally, and the buffer drops the oldest one on
overflow — an event the client already got a `200` for would be gone within
seconds of ClickHouse being down. The wait is capped in seconds (it does not
wait for the store to recover) and is cut short immediately on shutdown, so
stuck workers don't eat into the drain budget.

A nonzero counter is best read together with where ingest's `503` actually
comes from: `Pipeline.EventSaturation`/`TransactionSaturation` is the maximum
of the intake queue's depth and this particular write buffer's fill level,
and the overload preflight (`503` + `Retry-After`) fires on that maximum. So
`503` can perfectly well show up while `gotcha_pipeline_queue_depth` looks
calm and nowhere near `gotcha_pipeline_queue_capacity` — the cause sits in the
write buffer, not the queue, and without the `backpressure_waits`/
`backpressure_wait_seconds` pair it wouldn't be visible at all. A growing
counter is exactly the point: ingest is honestly answering `503` instead of
silently dropping events behind `gotcha_pipeline_dropped_tasks_total`'s back.
Wait time growing noticeably faster than the wait count means workers are
usually using up the whole budget without the buffer ever freeing up — look
at ClickHouse throughput then, not at the pipeline itself.

**`gotcha_cardinality_collapsed_total`** / **`gotcha_cardinality_tracked_values`**
— the cardinality guard at work: how many open-field values (transaction names,
environments, metric names, services, operations) were collapsed into the
overflow bucket because a project hit `GOTCHA_CARDINALITY_LIMIT`, and how many
distinct values the guard is remembering right now. A growing collapsed counter
means part of the names have disappeared from lists — the affected screens show
a notice; the usual cause is an identifier that leaked into a name. The tracked
gauge is the guard's own memory footprint.

**`gotcha_host_evaluator_last_tick_timestamp_seconds`** /
**`gotcha_host_evaluator_tick_duration_seconds`** — when the host evaluator (disk,
memory, load, silence) last completed a pass, and how long that pass took. What
needs watching here is not failure but continuation: a dead evaluator looks
exactly like "all hosts are fine", because silence is its normal output. A gap
between now and the timestamp noticeably larger than `GOTCHA_HOST_EVAL_INTERVAL_SECONDS`
means host thresholds are not being evaluated; a duration approaching the
interval means the evaluator is falling behind — usually a slow ClickHouse or a
fleet that outgrew the interval.

Only a pass that ran to completion moves the timestamp. A pass cut short by its
own deadline (it evaluates part of the fleet and gives up) does NOT refresh it —
otherwise an evaluator that gives up halfway through every single time would
look perfectly healthy from here. The duration is always published: that's what
makes hitting the budget visible. The reason shows up in the log as `tick did
not finish within its budget`.

**`gotcha_host_evaluator_skipped_hosts`** — how many active hosts missed
evaluation in the last pass because the tick budget ran out. Normally 0. The
walk over hosts rotates: the next tick resumes where the previous one gave up
rather than restarting from the top, so a non-zero value does not mean the same
tail of the fleet starves forever — it means the evaluator cannot get through
the whole fleet in one tick.

**`gotcha_slo_evaluator_last_tick_timestamp_seconds`** /
**`gotcha_slo_evaluator_tick_duration_seconds`** — when the SLO burn-rate
evaluator last completed a pass over every enabled SLO, and how long it took.
Same blind spot as the host evaluator: silence is the normal output, so a dead
evaluator looks exactly like "every error budget is fine". A gap between now and
the timestamp noticeably larger than `GOTCHA_SLO_EVAL_INTERVAL_SECONDS` means burn rates
are not being recomputed and error-budget incidents are neither opened nor
closed; a duration approaching the interval means the evaluator is falling
behind.

**`gotcha_slo_evaluator_skipped_slos`** — how many enabled SLOs missed
evaluation in the last pass because the tick budget ran out. Rotates the same
way as the host evaluator: the next tick resumes where the previous one gave
up.

**`gotcha_trace_evaluator_last_tick_timestamp_seconds`** /
**`gotcha_trace_evaluator_tick_duration_seconds`** — when the performance
regression evaluator last completed a pass over every project, and how long it
took. Same blind spot as the host evaluator above: silence is the normal
output, so a dead evaluator looks exactly like "no regressions right now". It
runs every 5 minutes (fixed, no config knob); a gap noticeably larger than
that means regression alerts have stopped firing, and a duration approaching
the interval means ClickHouse is falling behind.

**`gotcha_metric_evaluator_last_tick_timestamp_seconds`** /
**`gotcha_metric_evaluator_tick_duration_seconds`** — when the metric
threshold evaluator last completed a pass over every rule, and how long it
took. Same blind spot again. A gap noticeably larger than
`GOTCHA_METRIC_EVAL_INTERVAL_SECONDS` (default 60s) means metric-rule alerts are not
being evaluated; a duration approaching the interval means the evaluator is
falling behind.

**`gotcha_metric_evaluator_skipped_rules`** — how many enabled rules missed
evaluation in the last pass because the tick budget ran out. Rotates the same
way as the host evaluator.

**`gotcha_profile_evaluator_last_tick_timestamp_seconds`** /
**`gotcha_profile_evaluator_tick_duration_seconds`** — when the profile
regression evaluator last completed a pass over every bucket (service ·
profile type · transaction), and how long it took. A gap noticeably larger
than `GOTCHA_PROFILE_EVAL_INTERVAL_SECONDS` (default 300s) means profile
regression alerts are not being evaluated; a duration approaching the
interval means the pass is running into the tick budget (80% of the interval,
at least 10s), and a budget-hit tick leaves the timestamp stale. The budget
hit is not necessarily "ClickHouse is falling behind": `transaction` is not
part of the `profile_samples` sort key and has no skip index, so every
transaction bucket re-reads the same service window — the recent 60 minutes
and the 7-day baseline — and the tick duration grows with transaction
cardinality. A budget hit shows in the log as the WARN `profile evaluator:
tick did not finish within its budget`; the lever is raising
`GOTCHA_PROFILE_EVAL_INTERVAL_SECONDS`. Unlike the metric evaluator
(`gotcha_metric_evaluator_skipped_rules`), the profile evaluator has no
skipped-bucket counter — budget pressure is observable only through the
duration and that WARN.

**`gotcha_escalation_scheduler_last_tick_timestamp_seconds`** /
**`gotcha_escalation_scheduler_tick_duration_seconds`** — when the
centralized escalation scheduler last completed a pass over all six incident
sources (performance regressions, metric rules, profile regressions, host
thresholds, SLO burn rate, uptime), and how long it took. A dead scheduler
looks exactly like "nothing needs escalating" — every ladder simply stops
advancing. A gap noticeably larger than `GOTCHA_ESCALATION_INTERVAL_SECONDS` (default
60s) means escalation steps and reminders are not firing for any source; a
duration approaching the interval means PostgreSQL is not keeping up. A tick
that runs out of budget partway through skips the remaining bindings for that
pass rather than blocking the next one — check the log for `escalation
scheduler: tick did not finish within its budget`.

**`gotcha_escalation_scheduler_skipped_incidents`** — how many open
unacknowledged incidents missed an escalation check in the last pass because
the tick budget ran out (summed across all sources). Each source rotates its
own walk independently: the next tick resumes where the previous one gave up
rather than starting from the oldest incidents again — otherwise, during a
storm, the scheduler would keep escalating the same old incidents and never
reach the new ones.

**`gotcha_uptime_scheduler_last_tick_timestamp_seconds`** /
**`gotcha_uptime_scheduler_tick_duration_seconds`** — when the uptime check
scheduler last completed a pass enqueuing due checks, and how long it took. A
stale timestamp means monitors show as enabled but nothing is actually being
checked — state freezes at whatever it last was, and missed heartbeats or
expiring certificates go uncounted. This runs in every process with an uptime
service, not just `--mode=uptime`; on `--mode=web` it logs a warning that
checks are scheduled but not executed there.

**`gotcha_uptime_runner_last_tick_timestamp_seconds`** /
**`gotcha_uptime_runner_tick_duration_seconds`** — when the uptime runner
(`--mode=uptime`/`all`) last completed a pass leasing and dispatching due
checks, and how long it took. A stale timestamp means checks are enqueued by
the scheduler above but nobody is executing them.

**`gotcha_uptime_watchdog_last_tick_timestamp_seconds`** /
**`gotcha_uptime_watchdog_tick_duration_seconds`** — when the uptime watchdog
last completed a heartbeat/reminder pass, and how long it took. A stale
timestamp means missed heartbeat checks and incident reminders are not being
evaluated — a heartbeat monitor can go silent indefinitely without ever
raising an incident. Default interval is 1 minute; a duration approaching it
means the watchdog is falling behind.

**`gotcha_host_registration_failures_total`** — background writes to the host
registry that failed. While this grows, host `last_seen` is not refreshed, so
silence incidents may be raised for machines that are alive; the cause is almost
always an unavailable PostgreSQL.

**`gotcha_host_registrations_rejected_total`** — new host names dropped by the
ceiling of 1000 hosts per project. A non-zero value means new machines stop
appearing in the Hosts section: either the fleet really did reach the ceiling, or
an identifier leaked into the host name (pods, autoscaling) and every instance
registers as a separate machine.

**`gotcha_host_registrations_scope_skipped_total`** — metric exports carrying
`host.*` attributes from a key type that is not allowed to register hosts (only
an `agent`-type key may). The export itself is accepted and its data points are
written; only the host registration is skipped. A non-zero value on a `server`
or `browser` key is expected and harmless — those SDKs commonly set `host.name`
via a default resource detector — but a rising count on a key you expected to be
an `agent` points at a misconfigured key type.

**`gotcha_notify_queue_depth`** / **`gotcha_notify_queue_oldest_seconds`** —
delivery queue depth and the age of the oldest waiting notification. The age
matters more than the depth: it is the only number that tells "the queue is empty
because everything was delivered" from "the queue is stuck". A growing age on a
live process means delivery is blocked on a channel — check
`gotcha_notify_retried_total` and the delivery log in the UI.

**`gotcha_notify_sent_total`** / **`gotcha_notify_failed_total`** /
**`gotcha_notify_retried_total`** — delivered, given up on after retries,
rescheduled. **`gotcha_notify_queue_failed`** — how many of those given-up jobs sit
in the queue right now.

**`gotcha_alert_spike_last_tick_timestamp_seconds`** /
**`gotcha_alert_spike_tick_duration_seconds`** — timestamp of the last
completed `spike` rule evaluation pass across all projects, and its duration.
The pass runs once a minute; the interval is not configurable. A dead or
hung loop looks from the outside like "no spikes happened" — spike alerts
simply stop arriving. Duration creeping up to a minute means ClickHouse is
not keeping up.

**`gotcha_alert_spike_skipped_rules`** — number of enabled `spike` rules
skipped in the last pass because the tick budget ran out. The scan is not
rotated — the rule list is rebuilt from the start every tick, so a
persistent budget crunch keeps starving the same tail of rules.

**`gotcha_alert_digest_last_tick_timestamp_seconds`** /
**`gotcha_alert_digest_tick_duration_seconds`** — timestamp of the last
completed pass sending digests of budget-suppressed alerts, and its
duration. The pass runs every 5 minutes; the interval is not configurable.
A dead or hung digester is indistinguishable from "nothing was suppressed" —
the operator never learns that some notifications were eaten by the budget.

**`gotcha_alert_digest_skipped_batches`** — number of suppressed-alert
batches that did not get their digest sent in the last pass because the
tick budget ran out. Their suppressed count was already cleared by the
claim; the skip restores it for the next pass, and a failed restore counts
into `gotcha_alert_digest_suppressed_lost_total` instead.

**`gotcha_alert_digest_suppressed_lost_total`** — suppressed alerts whose
digest summary could neither be delivered nor requeued for retry on the next
pass. A nonzero value is a final, unrecoverable loss (both the channel and
PostgreSQL were unavailable at the same time), not a deferred retry.

**`gotcha_export_queue_depth`** / **`gotcha_export_queue_oldest_seconds`**
— depth of the error/event export queue (requests in `queued` or `running`
status) and the age of the oldest one. The age matters more than the depth —
it is the only number that tells "the queue is empty because every request
was finished" from "the queue is stuck because the worker isn't running or is
blocked on disk". These metrics are only published where the queue is
actually served: `--mode=ingest` has no export worker (there's nobody to hand
the file to), so these metrics are absent there too — that absence is
expected, not a fault.

**`gotcha_export_queue_failed`** — export requests that exhausted every retry
and were closed as `failed`. A non-zero, growing value is exactly the closed
P0 scenario (mass request failures were only visible as `slog.Warn` on the
worker's tick — an operator only learned about them by checking the log): every
request usually fails for the same reason, typically export directory
permissions or an exhausted `GOTCHA_EXPORT_DISK_BUDGET_BYTES` (see the last
attempt's error in the UI's Exports section).

**`gotcha_export_janitor_last_tick_timestamp_seconds`** /
**`gotcha_export_janitor_tick_duration_seconds`** — when the export janitor
(removes expired requests' files and rows, purges history older than the
retention window, sweeps orphan files) last completed a pass, and how long it
took. A dead or stuck janitor looks like "nothing to clean up" from the
outside — the export directory's disk budget never frees up, and the request
history grows without bound. The pass runs once an hour; a gap noticeably
larger than that means cleanup has stopped. These metrics are absent
wherever `gotcha_export_queue_*` is absent (`--mode=ingest`).

**`gotcha_memory_limit_bytes`** — the heap ceiling derived from the container's
memory limit (80% of it). Zero means there is no limit: buffers will grow until
the HOST runs out of memory, and the kernel's OOM killer gets there first — it
throws away everything buffered, not just the excess. If this reads zero, set
`mem_limit` on the container or `GOMEMLIMIT` by hand.

**`gotcha_retention_days{dataset="…"}`** — the retention window actually applied
in ClickHouse (`events`, `spans`, `metrics`, `profiles`, `logs`), not what this
particular replica's `.env` asks for: with auto-migration disabled they can drift
apart. `0` means "kept forever", not "disabled" — read the number literally. The
value is fixed at startup and does not change until the next restart.

**`gotcha_entities_purged_total`** — rows deleted from PostgreSQL once they
outlived `GOTCHA_EVENT_RETENTION_DAYS`: issues, closed incidents, regressions. This is
expected behaviour, not a failure; the counter exists because every disappearance
of data should have a number you can look at. A flat zero while retention is
configured means the purge is not running — and the issue list is showing groups
whose events are already gone.

**`gotcha_purge_queue_depth`** / **`gotcha_purge_queue_oldest_seconds`** — how
many projects are still waiting for their ClickHouse telemetry to be deleted
after the project itself was removed, and how long the oldest request has been
waiting. Deleting a project queues that work in the same transaction that
removes the row, and a background worker carries it out, so the request no
longer holds eight heavy mutations open. There are two numbers because depth
alone says nothing: one request stuck for three days looks exactly like one
queued a minute ago. A growing age means an unfulfilled obligation to delete
data — the reason for the last attempt is in `project_purge_queue.last_error`.

**`gotcha_projects_purged_total`** — projects whose telemetry has been deleted.
Like `gotcha_entities_purged_total`, it exists because every disappearance of
data should have a number.

**`gotcha_storage_free_bytes{store="…"}`** / **`gotcha_storage_total_bytes{store="…"}`**
— free and total bytes on the volume where a store physically keeps its data.
Today only `store="clickhouse"` reports them (ClickHouse's disk system table):
PostgreSQL has no way to learn the size of the underlying VOLUME over an
ordinary connection — it knows the size of its own data, not the size of the
disk under it — so these two never appear under `store="postgres"`; see
`gotcha_storage_used_bytes` below instead. The value is `NaN`, not `0`, while
the poll has never succeeded even once. **This is not "give it a couple of
minutes after startup":** the first poll is synchronous and happens right at
metric registration, before the port even opens — by the time `/metrics` is
readable at all, that first poll has already happened. So `NaN` in the output
means exactly one thing: the poll is failing — for example, the service user
lacks access to ClickHouse's disk system table, or the query to PostgreSQL is
missing its timeout. The log carries a matching entry, `storage metrics: poll
failed`, with `store` and `error` fields that say why. It retries every 5
minutes; zero wouldn't have worked here instead — it would read as "disk is
full", not as "the poll is broken".

**`gotcha_storage_used_bytes{store="postgres"}`** — how much disk space
PostgreSQL's own data currently occupies (the database size). This is **not**
free space and not the volume's total size — see the previous entry for why
PostgreSQL can't report those. To gauge how much headroom is left, compare
this number against the volume size you already know PostgreSQL runs on
(usually one volume per instance) — by hand: gotcha has no way to learn your
disk size on its own.

**`gotcha_storage_used_bytes{store="exports"}`** — how many bytes the error/
event export directory (`GOTCHA_EXPORT_DIR`) currently occupies. Unlike
`store="postgres"`, this isn't an abstract database size — it's the same
directory whose budget the export worker checks before every request
(`GOTCHA_EXPORT_DISK_BUDGET_BYTES`); before this metric, that directory was
the one piece of disk the application manages entirely on its own and had no
external visibility at all. Polled every 5 minutes, same as the neighboring
`gotcha_storage_*` metrics; only registered where the export queue is
actually served (see `gotcha_export_queue_depth` above).

**`gotcha_web_cross_origin_rejected_total`** — POST requests rejected because
their `Origin`/`Referer` did not match `GOTCHA_BASE_URL` (cross-origin
protection for the UI). Occasional ticks are scanner noise; steady growth from
real users usually means `GOTCHA_BASE_URL` differs from the address the UI is
actually served on — for example, behind a proxy that rewrites the scheme.

**`gotcha_build_info`** — always 1; the version and mode are in the labels. Use
it to confirm what is actually deployed. The `stamped` label says whether the
build carries git metadata: `stamped="false"` means the image was built outside
`make`, its version string is the source default, and "deployed exactly what
you think" cannot be verified from it.

**`gotcha_secret_key_insecure`** — 1 while `GOTCHA_SECRET_KEY` is unset (the
built-in dev default): alert channel secrets, SSO `client_secret` and uptime
HTTP monitor headers are stored in PostgreSQL as plaintext. Doesn't depend on
`GOTCHA_BASE_URL` — stays at 1 regardless of which address the instance is
given, unlike the startup refusal (see
[Privacy and personal data](/docs/privacy)), which only fires for a
non-local `GOTCHA_BASE_URL`. The only sign of this state that survives the
container's log rotation — the startup `slog.Warn` doesn't.

**`gotcha_uptime_heartbeat_ignored_total{reason="…"}`** — pings on
`/uptime/hb/{token}` that were received but NOT counted as a sign of monitor
life. The ping URL is a plain link that regularly gets hit by non-humans:
`prefetch_header` — the request itself carries a protocol header
(`Sec-Purpose`, `Purpose`, `X-Purpose`, `X-Moz`) by which the client explicitly
marks itself as a speculative fetch; `bot_user_agent` — the User-Agent matches
a known link-preview bot from a messenger or social network. The response to
such a ping is still `204` (so the bot doesn't retry), but the monitor's
`last_seen` does not move. A growing counter is not a fault — it's the
expected noise wherever the ping link is posted to a channel that unfurls it
(Slack, Telegram).

**`gotcha_i18n_missing_key_total{locale="…",stage="…"}`** — a translation key
lookup miss. Rendering never fails on a miss — see
[Configuration](/docs/configuration) (the section on adding a locale) — but it
does not pass unnoticed either: `stage="fallback"` means the key is missing in
the requested locale but was found in the default locale (the page silently
shows the wrong language); `stage="missing"` means the key is missing
everywhere, and the raw key identifier shows on the page. A non-zero, growing
`missing` almost always means a translation key was recently added to the code
without a matching entry in the locale's JSON catalog; `fallback` on a locale
other than English usually means a translation of an existing key hasn't been
carried over to the third locale yet.

## Alerts worth setting

```
# Losing data right now.
increase(gotcha_writer_dropped_rows_total[5m]) > 0
increase(gotcha_pipeline_dropped_tasks_total[5m]) > 0

# Storage is not keeping up — loss is coming.
gotcha_writer_buffered_rows > 5000
gotcha_pipeline_queue_depth / gotcha_pipeline_queue_capacity > 0.5
```

The first two are the ones to page on: they mean telemetry has already been
lost, and no retry will bring it back.

Disk space needs a separate pair of rules per store, not one for both:
ClickHouse reports a real fraction, PostgreSQL doesn't (see
`gotcha_storage_used_bytes` above), so its threshold has to be built on a
growth forecast instead of a percentage.

```
# ClickHouse: the free fraction is known directly — free and total come from
# the same system.disks row, so the ratio is honest.
gotcha_storage_free_bytes{store="clickhouse"} / gotcha_storage_total_bytes{store="clickhouse"} < 0.1

# PostgreSQL: gotcha doesn't know the volume size, so instead of a fraction
# this forecasts the trend: predict_linear extrapolates used_bytes a day
# ahead from the last 6 hours of growth. The threshold below is an example
# for a 20 GB volume (the minimum from the disk requirement), 90% of it —
# substitute 90% of YOUR known volume size in bytes.
predict_linear(gotcha_storage_used_bytes{store="postgres"}[6h], 24*3600) > 1.8e10
```

A comparison against `NaN` never passes, so while the poll has no value both
rules above stay quiet — they don't fire. That has a consequence worth
spelling out: **the rule itself won't tell you the poll is broken.** It's
built for the case where a number exists and crosses the threshold, not for
the case where there's no number at all. So a failing poll needs its own,
separate signal — not a threshold on the value, but watching for `NaN` itself
in the `/metrics` output, or more reliably, for the log entry (`storage
metrics: poll failed`, with a `store` field).

## When "some events are missing"

1. **`gotcha_writer_dropped_rows_total` and `gotcha_pipeline_dropped_tasks_total`.**
   Non-zero means gotcha dropped them; the `reason` label says what to fix.
2. **Zero drops?** Then the events never arrived. Check the sender's DSN, and
   check whether the organization ran out of quota — a rejected event is counted
   under "dropped" on the organization settings page, which is a different
   counter from these. Check `/readyz` too: with PostgreSQL down, ingest still
   answers but events never reach storage.
3. **Watch the buffer while you investigate.** A flat buffer with no drops means
   ingest is healthy and the problem is upstream of gotcha.

## When disk space is running low

1. **Gauge how full it is.** For ClickHouse, the ratio
   `gotcha_storage_free_bytes{store="clickhouse"} / gotcha_storage_total_bytes{store="clickhouse"}`:
   below 10% means you're close to trouble. PostgreSQL has no ready-made
   fraction — compare `gotcha_storage_used_bytes{store="postgres"}` against the
   volume size you already know by hand; the growth trend matters more than the
   raw number, since it tells you how much time is left, not just how much is
   used right now.
2. **Check that purging is actually running.** `gotcha_entities_purged_total`
   should climb whenever `GOTCHA_EVENT_RETENTION_DAYS` is set; a flat zero means
   PostgreSQL's purge isn't working even though it should be (see above).
   ClickHouse's TTL runs automatically, but each kind of data has its own
   retention period — see [Configuration](/docs/configuration).
3. **Find what's growing fastest.** By default profiles are the heaviest per
   byte (`GOTCHA_PROFILE_RETENTION_DAYS`, which is why its default is shorter
   than the rest — 7 days). If you're sending continuous profiling but not
   regularly looking at the flamegraphs, that's the first candidate for a
   shorter retention or turning it off on the SDK side.
4. **Free space now, rather than waiting on TTL.** Deleting a project
   ("Project settings" → "Danger zone" → "Delete project") wipes its telemetry
   from ClickHouse immediately, not gradually — useful for test or abandoned
   projects that piled up data for nothing.
5. **If space is consistently tight, shorten retention.** Retention is set
   separately per kind of data (`GOTCHA_EVENT_RETENTION_DAYS`,
   `GOTCHA_SPAN_RETENTION_DAYS`, `GOTCHA_METRIC_RETENTION_DAYS`,
   `GOTCHA_PROFILE_RETENTION_DAYS` — see [Configuration](/docs/configuration)).
   The change takes effect on the next start and doesn't retroactively restore
   anything already deleted; and the freed space doesn't appear instantly
   either — ClickHouse removes expired data through its normal background
   merges, not the moment you edit the config.

## What's next

- [Configuration](/docs/configuration) — retention, quotas and log verbosity.
- [Backup and restore](/docs/backup-restore) — including the `.env` file.
