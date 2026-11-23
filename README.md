# PolyForge Gateway and Portal

PolyForge Gateway is the loopback-only owner of the unified local Portal, deterministic portfolio projection, and the fixed per-project delivery Pipeline definition/run history.

**Do not deploy this process on a LAN, public interface, reverse proxy, or public host.** The control token is intentionally an in-memory same-origin bootstrap credential for one local browser session, not internet authentication. The listener rejects every non-loopback address at startup, and control requests additionally enforce loopback `RemoteAddr`, exact `Host`/same-origin `Origin`, JSON media type, bounded bodies, and the startup token.

## Run

Go 1.27.3 is required.

```bash
cp configs/inventory.example.json configs/inventory.json
# Replace the example project and verify every endpoint/repository path.
export POLYFORGE_GATEWAY_DATA_DIR="$PWD/.local/polyforge-gateway"
go run ./cmd/polyforge-gateway -inventory configs/inventory.json
```

`POLYFORGE_GATEWAY_DATA_DIR` must be an absolute path. Pipeline definitions, runs, and append-only sequenced event arrays are atomically persisted under its `definitions/` and `runs/` directories. A Gateway restart changes any Gateway-owned `running` run to `interrupted` with `gateway_restarted`; existing owner job IDs are retained and no downstream work is resumed or cancelled.

The default listener is `127.0.0.1:8930`. The startup-generated control token exists only in memory, is never logged or persisted, and is available to the same-origin Portal through the guarded bootstrap endpoint.

## Surfaces

- `GET /` - production Portal: overview, projects/issues, delivery, tests, services/evidence, and appearance
- `POST /mcp` - read-only `polyforge.status`
- `POST /control/mcp` - protected `pipeline.get/put/start/status/list`
- `GET /api/v1/overview`
- `GET /api/v1/projects/{project_id}`
- `GET /api/v1/projects/{project_id}/issues`
- `GET /api/v1/projects/{project_id}/issues/{issue_key}`
- `GET/PUT /api/v1/projects/{project_id}/pipeline`
- `POST /api/v1/projects/{project_id}/pipeline-runs`
- `GET /api/v1/pipeline-runs?project_id=&limit=`
- `GET /api/v1/pipeline-runs/{run_id}`
- `GET /api/v1/pipeline-runs/{run_id}/events?after=`
- `GET /api/v1/service-jobs/{build|test|publish}/{job_id}/{status|result|log}`
- `GET /healthz` - process liveness only

Mutation REST calls require `Content-Type: application/json`, `X-PolyForge-Control-Token`, and an `Idempotency-Key` exactly matching body `request_id`. Browser requests never submit repository paths, artifact paths, or commands. Job log reads call only the owner service's bounded `{service}.log` contract with a validated service/job ID and byte cursor; Gateway never opens an evidence path supplied by a browser.

## Delivery Orchestration

Each inventory project has one `delivery` Pipeline. Its topology is fixed to Build, optional Test, optional Publish. The only accepted targets are `macos-electron` and `macos-developer-id`; there is no generic DAG, queue, cancel, retry, or resume operation.

Run creation is durable before execution leaves the HTTP request. Gateway then calls `build.start` with `<run_id>:build`, polls `build.status`, and persists the exact `build.artifact`. Enabled Test and Publish nodes receive only that artifact path and SHA-256, with deterministic `<run_id>:test` and `<run_id>:publish` request IDs. Publish also receives the validated run version and returns a separate signed artifact. Each owner is read through its bounded log contract; Test additionally persists `test.report`.

Owner `state` and `stage` remain separate. Stable owner errors such as idempotency conflicts, invalid inputs, and service busy are retained; busy errors include the active owner job ID when supplied. Failed or interrupted nodes stop the chain and mark pending downstream nodes `skipped/upstream_not_succeeded`. Gateway never selects a latest artifact, resumes a run after restart, or cancels an independently created owner job.

The Portal renders persisted Pipeline nodes, stages, errors, artifacts, reports, and bounded log snapshots, plus live owner `list/status/artifact/report/log` reads. Missing tools return `unsupported`; unavailable services and partial/truncated/unlinked/ambiguous/unknown facts remain visible. Team data remains `self_report`.

## Inventory

Inventory is strict JSON. Unknown fields, duplicate IDs, missing required sources, non-loopback source URLs, URL credentials, relative repository paths, and paths that are not Git worktrees fail startup. Inventory contains connection and identity configuration only; it must not contain tokens or cached status.

## Linux Docker Compose

The included Compose stack packages PostgreSQL, PM, and Gateway for a Linux host-network environment. It does not containerize or claim build/publish/test/team workers. Docker Desktop or Colima on macOS runs containers inside a VM, so this topology is not guaranteed to reach workers on the macOS host.

```bash
export POLYFORGE_POSTGRES_PASSWORD='choose-a-local-password'
docker compose build
docker compose up -d
```

The Gateway data volume persists only orchestration state. Control tokens remain process-memory-only. Missing external workers are reported as unavailable; the stack never invents healthy results.

## Mako Client Handoff

Mako remains an external read-only MCP client of `http://127.0.0.1:8930/mcp` using `polyforge.status`; Gateway does not embed mako-core. The existing `skills/polyforge-status/SKILL.md` handoff remains valid. `/control/mcp` is a separate protected local endpoint and must not replace the read-only status connection.

## Verify

```bash
go test ./...
go vet ./...
node --check web/app.js
git diff --check
```

The offline prototype at `docs/design/ui/prototype.html` is retained only as design input. Its sample entities and timers are not part of the production Portal.
