# Polyforge Gateway M0

Polyforge Gateway is a loopback-only, read-only status surface. One deterministic overview use case powers the MCP tool `polyforge.status`, the REST API, and the embedded dependency-free Web dashboard.

It does not store dynamic facts, poll in the background, call a model, write to PM, trigger delivery pipelines, or infer blockers from task state.

Interactive control-platform prototype: [`docs/design/ui/prototype.html`](docs/design/ui/prototype.html) (offline sample data; not the production UI).

## Run

Go 1.27.3 is required.

```bash
cp configs/inventory.example.json configs/inventory.json
# Replace the example project and verify every endpoint/repository path.
go run ./cmd/polyforge-gateway -inventory configs/inventory.json
```

The default listener is `127.0.0.1:8930`. A wildcard, hostname, LAN, or public listen address is rejected because M0 has no inbound authentication.

Endpoints:

- `POST /mcp` — stateless streamable HTTP MCP, exposing only `polyforge.status`
- `GET /api/v1/overview` — portfolio overview
- `GET /api/v1/projects/{project_id}` — project drill-down
- `GET /healthz` — process liveness only
- `GET /` — embedded operational dashboard

Every overview read is current-call-only and carries source observation times, health, truncation, evidence, unknowns, and conflicts. `team` data remains `self_report`; unavailable sources remain explicit and make the overall result partial.

## Inventory

Inventory is strict JSON. Unknown fields, duplicate IDs, missing required sources, non-loopback source URLs, URL credentials, relative repository paths, and paths that are not Git worktrees fail startup. Inventory contains connection and identity configuration only; it must not contain tokens or cached status.

## Linux Docker Compose

The included Compose stack packages only capabilities that are valid in a Linux host-network environment: PostgreSQL 17, the one-shot PM migration, PM service, and Gateway. It does not containerize or claim support for build/publish/test/team workers, Electron, Qt, macOS E2E, Apple signing, mako-core, a model, or Agent Service.

Set a required database password in the environment, then build and start the local images:

```bash
export POLYFORGE_POSTGRES_PASSWORD='choose-a-local-password'
docker compose build
docker compose up -d
docker compose ps
```

Use the equivalent `docker-compose` commands on hosts that install Compose as a standalone binary.

The local image names are `polyforge-pm:local` and `polyforge-gateway:local`; this workflow does not seed PM data and does not push either image. `pm-migrate` accepts its documented exit code `3` (all migrations already applied), so recreating the one-shot container remains successful.

The stack uses Linux `network_mode: host` deliberately because PM and Gateway reject non-loopback listeners. PostgreSQL binds only `127.0.0.1:55433`, PM binds `127.0.0.1:18080`, and Gateway binds `127.0.0.1:8930`; there are no bridge port mappings. Docker Desktop or Colima on macOS runs containers inside a VM, so this topology is not guaranteed to reach build/publish/test/team workers running on the macOS host.

`configs/inventory.compose.example.json` identifies build (`8910`), publish (`8911`), test (`8920`), and team (`8900`) as loopback endpoints, but Compose does not start them. They must already be external services/workers in the same Linux host network. When absent, Gateway reports those sources as `unavailable` and the overview as `partial`; it never invents healthy results. The repository tree is mounted read-only at `/repos`, and Git trust is limited to the four configured evidence paths.

With the stack running:

```bash
curl http://127.0.0.1:8930/healthz
curl http://127.0.0.1:8930/api/v1/overview
# Web: http://127.0.0.1:8930/
# MCP: http://127.0.0.1:8930/mcp
```

Stop the stack without deleting its PostgreSQL volume:

```bash
docker compose down
```

PM migrations create schema only: they do not seed projects or work items. Until real PM data contains the inventory keys, project identity and work counts remain `unknown`, and the overview remains `partial`.

## Mako Client Handoff

Mako consumes the Gateway as an external MCP client; Gateway does not embed mako-core.

- Endpoint: `http://127.0.0.1:8930/mcp`
- Tool: `polyforge.status`
- Portfolio arguments: `{}`
- Gateway project arguments: `{"project_id":"gateway"}`
- Skill: `skills/polyforge-status/SKILL.md`

## Verify

```bash
go test ./...
go vet ./...
/Users/qy/.codex/skills/.system/skill-creator/scripts/quick_validate.py skills/polyforge-status
```
