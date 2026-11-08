# Polyforge Gateway M0

Polyforge Gateway is a loopback-only, read-only status surface. One deterministic overview use case powers the MCP tool `polyforge.status`, the REST API, and the embedded dependency-free Web dashboard.

It does not store dynamic facts, poll in the background, call a model, write to PM, trigger delivery pipelines, or infer blockers from task state.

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

## Verify

```bash
go test ./...
go vet ./...
/Users/qy/.codex/skills/.system/skill-creator/scripts/quick_validate.py skills/polyforge-status
```
