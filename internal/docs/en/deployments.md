# Deployments

A record of your releases: each deployment — reported by your CI or recorded
automatically from the telemetry — shows up as a vertical marker on the
project's charts, in a dedicated list, and next to the regressions it
precedes — so "what changed right before this went wrong" becomes a link
instead of a guess.

## What you get

- **Markers on the charts.** Every deployment draws a dashed vertical line at
  its timestamp on the performance, metrics, host, and uptime charts, labelled
  with the version. A latency spike that lines up with a release is visible at
  a glance.
- **A deployments list.** The **"Deployments"** subsection of the Performance
  area lists every release newest-first: version, environment, when, the
  changelog, and a link back to the CI run or release page.
- **Regression attribution.** On the regressions list, a regression that
  started within 7 days after a deployment is annotated with "after deploy
  vX" — the most likely change to have introduced it, one click from the
  deployments list.

Nothing is required for the rest of the product to keep working: if no CI
reports deployments and the telemetry carries no release, there are simply no
markers and the list is empty.

## Pushing a deployment from CI

Report a deployment with a single HTTP request at the end of your deploy job.

```
POST https://<your-gotcha-host>/api/v1/<PROJECT_ID>/deployments
```

### Authentication

Like the event ingest endpoint, this path is authorized with the project's
DSN key — the **public key** (`<PUBLIC_KEY>`, the segment of the DSN between
`https://` and `@`) plus the **project id** (`<PROJECT_ID>`, the last segment
of the DSN). See [SDK & integrations](/docs/sdk) for where to find your DSN.

Pass the key either as a query parameter:

```
POST https://<your-gotcha-host>/api/v1/<PROJECT_ID>/deployments?sentry_key=<PUBLIC_KEY>
```

or in the header used by the Sentry protocol:

```
X-Sentry-Auth: Sentry sentry_key=<PUBLIC_KEY>
```

A missing key returns `401`; a key that doesn't belong to `<PROJECT_ID>`
returns `403`. The key needs the `server` type (or an untyped `legacy` key) —
deployment markers aren't part of what a browser key is allowed to send; a
key of the wrong type also gets `403`. See [Ingest keys](/docs/keys) for the
full type breakdown.

The request body is capped by the same variable used for the rest of ingest,
`GOTCHA_MAX_EVENT_BYTES` (see [Configuration](/docs/configuration)) — a body
larger than the cap is rejected with `413`. A body that doesn't parse as JSON
returns `400`.

### Request body

A single JSON object describing one deployment:

| Field | Required | Description |
|---|---|---|
| `version` | required | The release identifier (`v1.4.2`, a git SHA, a build number). An empty or missing value returns `400`. |
| `environment` | optional | The environment the release went to (`prod`, `staging`, …). Used to tell releases of different environments apart. |
| `deployed_at` | optional | When the release happened — an RFC3339 string (`"2026-08-18T12:00:00Z"`) or unix time in seconds as a number. Missing, empty, or unparsable — a new record gets the server's receive time; an existing record keeps its time. |
| `url` | optional | A link back to the CI run or the release page. Rendered as an outbound link in the list (only `http`/`https` become a link; anything else stays plain text). |
| `changelog` | optional | Free-form text of what changed. Shown in the list with line breaks preserved. |

On success the response is `200 OK` with the body `{"id": <n>}`, the id of the
stored record. If a record with the same `environment` and `version` already
exists — one recorded automatically, say — the request enriches it instead of
adding a duplicate (see "Automatic records" below).

### GitHub Actions

A step at the end of the deploy job — the DSN parts live in repository secrets:

```yaml
- name: Notify Gotcha of the deployment
  run: |
    curl -sf -X POST \
      "https://gotcha.example.com/api/v1/${{ secrets.GOTCHA_PROJECT_ID }}/deployments?sentry_key=${{ secrets.GOTCHA_PUBLIC_KEY }}" \
      -H "Content-Type: application/json" \
      -d "$(jq -n \
        --arg v "${{ github.ref_name }}" \
        --arg url "${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}" \
        --arg log "${{ github.event.head_commit.message }}" \
        '{version:$v, environment:"prod", url:$url, changelog:$log}')"
```

### GitLab CI

A job in the `.gitlab-ci.yml` deploy stage — `GOTCHA_PROJECT_ID` and
`GOTCHA_PUBLIC_KEY` are CI/CD variables:

```yaml
notify-gotcha:
  stage: deploy
  needs: [deploy]
  script:
    - |
      curl -sf -X POST \
        "https://gotcha.example.com/api/v1/${GOTCHA_PROJECT_ID}/deployments?sentry_key=${GOTCHA_PUBLIC_KEY}" \
        -H "Content-Type: application/json" \
        -d "{\"version\":\"${CI_COMMIT_TAG:-$CI_COMMIT_SHORT_SHA}\",\"environment\":\"prod\",\"url\":\"${CI_PIPELINE_URL}\",\"changelog\":\"${CI_COMMIT_TITLE}\"}"
```

> **Migrating from `/api/<PROJECT_ID>/deployments/`.** The deployments intake
> used to live at `/api/<PROJECT_ID>/deployments/`. That path still works and
> behaves identically — same authentication, same rate limit, same quota —
> but it is deprecated: responses to it carry `Deprecation` and
> `Link; rel="deprecation"` headers, and it will be removed in 2.0. Point your
> CI at `/api/v1/<PROJECT_ID>/deployments`. If you run gotcha yourself,
> `gotcha_ingest_deprecated_path_total{path="/api/{project}/deployments/"}`
> tells you whether anything still uses the old path.

## Automatic records

Besides the explicit request from CI, gotcha keeps deployment records on its
own — from the project's incoming telemetry. As soon as the server accepts
the first event or transaction with a non-empty release, a deployment record
appears for the (environment, version) pair:

- `version` — the release from the telemetry, as is;
- `environment` — as in the project's events; an empty value is valid;
- `deployed_at` — the moment the server accepted the first event with that
  release (UTC), not the moment of the actual rollout: the marker means
  "first sighting of the release";
- `url` and `changelog` — empty until an explicit POST fills them in.

Repeated events with the same release don't create duplicates. Events whose
environment is `<cardinality-limit>` (see [Cardinality](/docs/cardinality))
don't create an automatic record. Records appear from any accepted traffic —
server-side and browser SDKs alike. There is no separate setting: automatic
recording works as long as the server accepts telemetry.

An explicit POST with the same `environment` and `version` enriches the
automatic record: non-empty `url` and `changelog` are filled in or
overwritten, empty ones don't erase what is already stored; `deployed_at`
changes only when a valid time is explicitly sent in the request body.
A repeated POST is idempotent. The usual flow: the release is out and the SDK
is already sending telemetry with the new release — the marker appeared on
its own, and the deploy job later adds the link and the changelog.

Retention (`GOTCHA_DEPLOY_RETENTION_DAYS`, see
[Configuration](/docs/configuration)) applies to automatic records just like
to ordinary ones.

## Where the markers appear

The version-labelled markers are drawn on every time-series chart of a
project: the [Performance](/docs/performance) endpoint charts, custom
[metric](/docs/metrics) charts, [host](/docs/hosts) resource charts, and
[uptime](/docs/uptime) latency charts. A marker is placed at the deployment's
timestamp along the chart's own time axis; deployments outside the chart's
visible window aren't drawn.

## The deployments screen

`/projects/{id}/deployments` ("Deployments" in the Performance navigation)
lists the project's deployments — reported by CI and recorded automatically —
newest first. Each row shows the
version, environment, when it happened (relative time), the changelog with its
line breaks, and — if a `url` was sent — a link out to the CI run or release
page. An empty project shows an empty state with these instructions.

## Regression attribution

The [regressions](/docs/performance) list ties each detected regression to the
deployment most likely to have caused it: the nearest deployment that happened
**before** the regression started, within a 7-day window. That row gains an
"after deploy vX" note linking to the deployments list. A regression with no
deployment in the window is left unannotated — the attribution is additive and
never changes how regressions themselves are detected.
