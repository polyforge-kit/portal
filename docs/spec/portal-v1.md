# PolyForge Portal V1 Production Contract

Status: implemented in Gateway on 2026-11-23. This contract supersedes M0-only and prototype-simulation text where they conflict.

## Ownership

Gateway is the only Pipeline definition, orchestration-run, and event persistence owner. The renderer only sends validated intent and renders API facts. No top-level Portal service, browser-side scheduler, generic DAG, queue, retry, cancel, or resume protocol exists.

There is exactly one `delivery` Pipeline per configured inventory project. Revision starts at 1 and increases monotonically. Nodes are exactly Build, optional Test, optional Publish. Build and Test target `macos-electron`; Publish targets `macos-developer-id`. Definition node fields are limited to `enabled`, `target_id`, and `input_from`. Publish version is a run input, not definition or credential state.

## Truth Model

Run state is one of `running`, `succeeded`, `failed`, or `interrupted`. Node state is one of `pending`, `running`, `succeeded`, `failed`, `interrupted`, or `skipped`. Owner `stage` is stored and displayed separately without invented percentages. Failure or interruption stops downstream work and marks pending downstream nodes `skipped` with `upstream_not_succeeded`.

Every owner start request must use deterministic request ID `<run_id>:<node_id>`. An owner busy error fails the run immediately and retains its source code and active job ID. Build success must be followed by `build.artifact`; the persisted artifact includes producer service/job ID, absolute path, byte size, SHA-256, and content type. Test and Publish may consume only that exact artifact. A Publish artifact is a separate output and never overwrites the Build input.

Gateway persists definitions and runs atomically beneath `POLYFORGE_GATEWAY_DATA_DIR`. Each fact change appends a sequenced event. Restart recovery interrupts an active orchestrator run with `gateway_restarted`, preserves existing owner job IDs, and never resumes, cancels, or starts downstream work.

## Idempotency

Definition PUT and run POST require body `request_id` and a matching `Idempotency-Key` header. Repeating the same request ID with identical normalized input returns the original result. Reusing it with different input returns `idempotency_conflict`. A new run requires a new request ID.

## Local Control Boundary

Gateway binds only to an explicit loopback IP and must not be publicly deployed. Control requests require loopback `RemoteAddr`, exact listener `Host`, absent or exactly same-origin HTTP `Origin`, exact JSON content type, bounded request bodies/fields, allowlisted targets/ref/version, an inventory project ID, and the random in-memory startup token. There is no permissive CORS. The token is available only from a same-origin guarded bootstrap route and is never persisted or logged.

The browser never submits repository paths, artifact paths, credentials, or commands. Logs are read through owner-owned bounded `build.log`, `test.log`, or `publish.log` MCP tools by validated job ID and byte cursor. Gateway does not open arbitrary evidence paths.

## Current Compatibility

The current Build MCP facade lacks caller request-id idempotency and bounded `build.log`; Publish's current MCP facade also lacks the final request-id/log surface. Therefore Gateway records a truthful `unsupported_owner_idempotency` failed run before any owner start call. Enabled downstream nodes become `skipped/upstream_not_succeeded`. Test's newer request-id and bounded-log contract is readable, but cannot be orchestrated before Build succeeds safely.

This compatibility failure is expected production behavior until owner contracts land. It must never be replaced with an adapter that invents idempotency, a browser timer, demo job, fake success, latest-artifact lookup, or arbitrary path access.

## Portal

The dependency-free Portal covers overview, projects and PM issue query/detail, delivery Pipeline/runs/artifacts, tests, service capabilities/evidence, and Settings > Appearance. `unavailable`, `partial`, `truncated`, `unlinked`, `ambiguous`, and `unknown` remain explicit. Team facts remain `self_report`.

Theme order is fixed: `laser`, `gradient`, `lavender`, `tiffany`, `orange`, `apricot`, `yellow`, `cabernet`, `glacier`, `blue`, `teal`, `green`, `coral`. Light and Dark remember separate selections, both default to `laser`, and an existing valid `cavo-polyforge-appearance` value wins. Typography uses fixed responsive layout rules, never viewport-scaled font sizes.
