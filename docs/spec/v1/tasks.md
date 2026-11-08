# Polyforge Status M0 Tasks and Future Gateway Candidate

> 当前只执行 M0-S（Spec 收敛）。实现顺序固定为“事实源 list/query 可运行 -> M0-G 轻量 Gateway/MCP/Web -> M0-K 薄 Skill 与结构化验收”；代码均等待 polyforge 架构 review 放行。后面的原 T1-T9 与最终容器交付是未来候选，不阻塞 M0。

## M0-S：Spec 收敛（当前 spec-only）

- [x] 完整阅读 `xt-line/docs/工程准则.md` 与本仓既有 requirements/design/tasks。
- [x] 只读核对 pm-platform 的 `pm.project_list`、`pm.issue_list`、`pm.issue_get` 最新 Spec/contract，以及 cd-platform 的 `build.list`/`publish.list`、test-platform 的 `test.list` 最新 Spec/README。
- [x] 依据 team-service README 确认实际 MCP URL 为 `http://127.0.0.1:8900`（无 `/mcp`）、tool 为 `snapshot({})`；当前不可连接，agents/blockers 为 unknown 且整体 partial。
- [x] 在现有三份文档内前置唯一当前 M0，保留原完整 Gateway 内容为 future candidate，不新增重复 Spec 或顶层项目。
- [x] 冻结 loopback-only Gateway、固定 Go SDK v1.8.0 MCP server/client、单一 `polyforge.status`、REST drill-down、embed 原生 Web、严格 JSON inventory、确定性 overview、证据等级、失败/超时和无模型验收。
- [x] 明确事实字段继续由 PM/CD/Test/team/Git owner 管理，本仓不提前修改 schema。
- [x] 写入现状矩阵：PM 尚未看到 server/MCP 运行；build/publish/test 现有 3 tool、list 正在实现；team MCP 本机不可用；本仓没有 Gateway 代码、`SKILL.md` 或真实 Web 入口。
- [x] polyforge 架构完成接缝 review，M0-G/M0-K 方向放行并给出本节固定裁决。
- [ ] 本 follow-up Spec commit 经架构确认前，不得创建 Gateway/Web/Skill、fixture、validator 或运行时配置。

本阶段验收仅为 Markdown/术语/交叉引用一致性、`git diff --check`、写入范围和本地 spec-only commit；不运行业务构建，不声明任何 MCP 集成已完成。

## 接缝裁决（已确定）

1. MCP server/client 统一使用 `github.com/modelcontextprotocol/go-sdk v1.8.0`，不手写协议；业务、HTTP 和 Web 仍用标准库。
2. team-service 使用 `http://127.0.0.1:8900` 的 `snapshot({})`，是 agent/blocker 自述的唯一来源与核心分区。
3. PM 只拥有任务状态/assignee；当前 loopback MCP 无 auth，不定义凭据注入，也不读取 blocker。
4. inventory 是 `DisallowUnknownFields` 的严格 JSON，source 对象只有两个字段，project 对象只有四个字段。
5. PM 每类分页最多 10 页、每页 `limit=100`；提前停止即 truncated/partial 且 count unknown。
6. 任一配置来源 unavailable/partial/truncated 都使 overall partial；只有全部完整才 complete，无任何动态事实才 unavailable。
7. 多 repo commit 命中保持 ambiguous，不增加 repo identity；`project_id` 是稳定身份。
8. 薄 Skill 固定 `skills/polyforge-status/SKILL.md`，实现时遵循当前环境 `skill-creator` 指令并验证。

## M0-F：事实源前置条件（各 owner，先完成）

- [ ] PM owner 交付并真实运行 `pm.project_list`、`pm.issue_list`、`pm.issue_get`；官方 Go SDK client 验证 schema、分页、任务状态/assignee 和安全错误。PM 不提供 blocker。
- [ ] CD owners 完成并验证 `build.list`、`publish.list`；Test owner 完成并验证 `test.list`。Gateway 不复制临时实现。
- [ ] team-service 可用时用官方 Go SDK client 调通 `snapshot({})`；不可用不阻塞 M0-G 实现，但 agents/blockers 保持 unknown、整体 partial。
- [ ] 记录每个真实 endpoint 的精确调用结果；默认地址、已有三 tool 或 Spec 均不能替代运行证据。

## M0-G：轻量 Gateway、MCP 与原生 Web（事实源后，架构放行后）

- [ ] 建立最小 Go module 与 `cmd/polyforge-gateway` 单一装配点；固定 Go SDK v1.8.0 为唯一非标准库依赖，启动拒绝非 loopback listen、非严格 JSON inventory、含凭据 URL 与非 Git repo path。
- [ ] 用固定 SDK client 实现受 body/时间限制的事实源读取；project_list 链与每项目 issue_list 链各至多 10 页、每页 100，issue_get 不读 blocker；build/publish/test list；team `snapshot({})` 核心分区。
- [ ] 实现参数化只读 Git adapter：HEAD、branch/detached、dirty、最近 commit 与 commit existence；不经 shell。
- [ ] 实现唯一 overview use case 与 `polyforge.overview.v1`：PM task/assignee verified、team agent/blocker self_report、确定性计数/排序、commit/digest 关联、stale/unknown、来源、更新时间和严格 overall 完整性。
- [ ] 用固定 SDK stateless streamable HTTP handler 暴露 `POST /mcp`，只注册 read-only/idempotent `polyforge.status`，输入仅 optional `project_id`；不手写 JSON-RPC/session/protocol negotiation。
- [ ] 暴露 `GET /api/v1/overview`、`GET /api/v1/projects/{project_id}`、`GET /healthz`；三个入口复用同一 use case，no-store、无 CORS。
- [ ] 新增 `web/index.html`、`web/app.js`、`web/styles.css` 并用 `go:embed` 服务；不引 React/Vite/Tailwind/Radix/npm。
- [ ] Web 展示项目、owner、任务、agent/assignee、blocker 自述、build/publish/test、Git、source health、updated/observed time、evidence ref 和项目钻取；不展示百分比或假成功。

## M0-K：薄 Skill 与结构化验收（Gateway 后）

- [ ] 使用当前环境 `skill-creator` 指令创建 `skills/polyforge-status/SKILL.md` 并运行其 validator；Skill 只调用 Gateway tool、传 optional `project_id`、组织中文 Leader 报告与追问，不复制事实查询或动态状态。
- [ ] 固定 MCP fixtures 与临时 Git repo 覆盖 empty/full/self-report/partial/truncated/corrupt/ambiguous/dirty/deterministic；不调用付费模型。
- [ ] 固定 Go SDK client 验证 initialize/list/call；`httptest` 验证 MCP structured content 与两个 REST 的 overview 深度等价。
- [ ] Web 只做 embed/静态/API 契约检查；不截图、录屏或浏览器取证，视觉由用户验收。
- [ ] 只在真实 endpoint 调用成功后声明来源 integrated；team 仍不可用时如实报告 unknown。
- [ ] 运行相关 Go 测试和静态检查后本地 commit；禁止 push、建分支或 amend。

## Future Gateway Candidate Tasks (not scheduled)

以下原 T1-T9 仅保存未来 Gateway 候选拆分。它们没有优先级、工期承诺或当前退出约束；未经重新裁决不得实施。

## Delivery Rules

- Scope is limited to `gateway/`; do not modify `pm-platform`, `cd-platform`, `test-platform`, or other platform repositories.
- Requirements and design defaults are normative. Do not add provider-specific route branches, model calls, authorization caches, or successful-result replay.
- A task is done only when its acceptance checks and the relevant tests in Requirement 19 pass.
- Registry, Agent Service, and providers may be developed against fakes. A real-integration claim requires exercising the real contract endpoint.
- Each task lands as a reviewable unit with migrations, generated contracts, tests, and documentation updated together.

## Task Summary

| ID | Deliverable | Depends on | Estimate |
|---|---|---|---:|
| T1 | Scaffold, configuration, contracts, migrations | none | 0.75 pd |
| T2 | Maker JWT, Agent Tokens, auth and persistence | T1 | 1.25 pd |
| T3 | Catalog validation, cache, health | T1 | 0.75 pd |
| T4 | Direct invocation, schemas, context, retry, audit | T2, T3 | 1.50 pd |
| T5 | Conversation lifecycle through Agent Service | T1, T2 | 1.25 pd |
| T6 | Resumable WebSocket realtime | T5 | 0.75 pd |
| T7 | Streamable HTTP MCP projection | T2, T3, T4 | 1.00 pd |
| T8 | Chat and Skills React UI | T2, T3, T5, T6 | 1.25 pd |
| T9 | Hardening, operations, end-to-end verification | T4-T8 | 1.50 pd |
|  | **Total nominal estimate** |  | **10.00 pd** |

Expected delivery range is **8-10 person-days** for one experienced Go/full-stack engineer with contract fixtures available. T3 may run after T1 in parallel with T2; T5 may proceed against a fake Agent Service while T4 is in progress.

## T1: Scaffold, Configuration, Contracts, and Migrations

**Requirements:** 1, 5, 14, 17
**Depends on:** none
**Estimate:** 0.75 pd

Deliver:

- Initialize the Go module and process layout from Design section 2, including the single assembly point in `cmd/gateway`.
- Add versioned protobuf contracts for Registry, Agent Service, and the generic provider, plus generated Go bindings and contract-version checks.
- Add the REST OpenAPI source and shared request/response DTOs for errors, catalog metadata, tokens, conversations, runs, and invocations.
- Add the React/Vite/Tailwind scaffold and the `go:embed` production asset pipeline without implementing product screens yet.
- Add strict environment parsing and startup validation for PostgreSQL, Ed25519 public key PEM, issuer, HTTP/MCP addresses, Registry and Agent Service targets, provider targets, timeouts, limits, TLS/proxy mode, and unknown security-critical values.
- Add forward-only PostgreSQL migrations for the Design section 10 schema, including constraints for token digest length, canonical scope count, run status, event uniqueness, and cross-conversation references.
- Add local development configuration and fake Registry, Agent Service, and generic Provider skeletons with deterministic startup.
- Ensure production startup rejects an invalid schema/contract version, malformed key, invalid duration, or malformed provider target.

Acceptance:

- `go test ./...` and the frontend build pass on an empty feature baseline.
- Migrations apply to a dedicated `polyforge_gateway` database and do not reference any other service database or table.
- Contract code generation is reproducible and checked in.
- No platform repository is read at runtime or modified by this task.

## T2: Maker JWT, Agent Tokens, Authentication, and Persistence

**Requirements:** 2, 3, 12, 14, 15
**Depends on:** T1
**Estimate:** 1.25 pd

Deliver:

- Implement local Maker JWT validation for `EdDSA`/Ed25519, exact issuer `maker-cloud/user`, string `sub`, `exp`, `iat`, optional `nbf`, bounded clock skew, and the configured public key.
- Add strict shared authentication middleware for REST and WebSocket that permits Maker JWTs only on user-facing surfaces and rejects caller-supplied identity or scope overrides.
- Implement cryptographically random `pfg_<32-byte-base64url>` Agent Tokens, one-time plaintext reveal, SHA-256-only persistence, non-secret hint, generated `agent_id`, account binding, expiry, explicit scopes, and revocation.
- Canonicalize scopes as sorted unique values; default to `skills.read`; require explicit `skills.write` and provider-specific scopes; validate against `POLYFORGE_ALLOWED_AGENT_SCOPES`; reject malformed, duplicate, unknown, over-limit, or policy-disallowed scopes without partial writes.
- Implement token create/list/revoke REST handlers. Revoke is account-scoped and idempotent; list never returns token plaintext.
- Authenticate `pfg_` tokens by digest, expiry, and revocation on every MCP request, and throttle `last_used_at` updates to at most once per minute per token.
- Add request IDs, structured error mapping, authentication-failure rate limiting, safe logging, and secret redaction at the HTTP boundary.

Acceptance:

- JWT/token matrices cover malformed, wrong algorithm, wrong issuer, expired, not-yet-valid, unknown digest, revoked, and cross-account access.
- Token creation returns plaintext once and no test or log can recover it from PostgreSQL.
- Revocation takes effect on the next request without a cached authorization decision.
- Repository queries include the authenticated account predicate.

## T3: Registry Catalog, Validation, Cache, and Health

**Requirements:** 8, 9, 12, 19
**Depends on:** T1
**Estimate:** 0.75 pd

Deliver:

- Implement the Registry `GetCatalog` gRPC adapter with deadlines, bounded payloads, version checks, and safe status mapping.
- Validate complete snapshots before exposure: exactly one dot in `<provider>.<verb>`, non-empty segments, registered provider, unique names, valid JSON-object schemas, canonical non-empty scopes, and deterministic service/skill ordering.
- Reject invalid snapshots with `catalog_contract_invalid` while retaining the previous cache unchanged.
- Implement the single-flight 30-second refresh, 3-second timeout, plus/minus 20 percent jitter, 5-minute maximum stale display age, atomic snapshot swap, and preserved `cached_at` on failure.
- Expose `stale`, `cached_at`, and `last_refresh_attempt_at` on every catalog and health response. Return `catalog_unavailable` when no usable snapshot exists or the stale display age is exceeded.
- Implement provider `Health` probing at a 30-second interval and 2-second timeout with bounded concurrency and only `healthy`, `degraded`, `unavailable`, or `unknown`.
- Serve `/api/v1/services`, `/api/v1/skills`, and `/api/v1/skills/{skill_name}` from validated discovery data.
- Add unit, contract, and property tests for malformed snapshots, atomic replacement, single-flight behavior, stale transitions, order independence, and health failure projection.

Acceptance:

- No catalog path can grant authorization or present a stale snapshot as fresh.
- Failed refresh never advances `cached_at` or updates a healthy status without evidence.
- Repeated reads of an unchanged valid snapshot preserve stable ordering.

## T4: Direct Invocation, Trusted Context, Schema, Retry, and Audit

**Requirements:** 10, 11, 12, 13, 15, 18, 19
**Depends on:** T2, T3
**Estimate:** 1.50 pd

Deliver:

- Implement `POST /api/v1/skills/{skill_name}/invoke` with Maker JWT authentication and the invocation use case independent of HTTP types.
- Call Registry `ResolveSkill` on every invocation using the current Principal; reject missing/inconsistent fields, unknown Skills, and denied calls before any provider call.
- Require the resolved `provider_id` and `verb` to join exactly to the requested name, and select only the configured provider target for that ID.
- Validate arguments against the current input schema, enforce request/deadline/nesting limits, and return `invalid_arguments` before invocation when validation fails.
- Build the trusted CallerContext and duplicated gRPC metadata, overwriting untrusted internal identity fields. Apply the design's `client_request_id` and `agent_session_id` precedence/equality rules, including PM compatibility arguments.
- Implement generic unary provider `Invoke`, success JSON parsing, optional output-schema validation, and safe mapping for malformed or failed results.
- Implement idempotent-only retries for `UNAVAILABLE`, `DEADLINE_EXCEEDED`, `RESOURCE_EXHAUSTED`, or a provider-declared retryable status: initial attempt plus at most three retries at 100/250/500 ms under one deadline.
- Never retry non-idempotent Skills, schema/auth/authorization failures, invalid results, or cancellation; preserve the same trusted context, arguments, and client request ID across retries.
- Persist non-secret invocation audit metadata with attempts 1-4, safe outcome, internal gRPC code, and duration; emit safe metrics and logs.
- Add fake-provider contract tests and property tests for authorization equivalence, metadata/argument equality, retry matrices, and malformed result rejection.

Acceptance:

- A provider is called only after a fresh successful Registry resolution and local schema validation.
- Maximum attempts are four total and only for an explicit `idempotent=true` descriptor.
- External errors use `code: safe message`, include a request ID, and reveal no endpoint, gRPC method, SQL, token, or hidden identity.

## T5: Conversation Lifecycle Through Agent Service

**Requirements:** 6, 7, 11, 14, 15, 19
**Depends on:** T1, T2
**Estimate:** 1.25 pd

Deliver:

- Implement account-scoped conversation list/create/read and the message-submission transaction that persists the user message, run, and run link before any Agent Service call.
- Implement account-scoped conversation deletion when enabled by configuration, with transactional cleanup of owned messages, runs, and events.
- Return a hard `conversation_persist_failed` failure when the transaction fails; do not submit to Agent Service.
- Implement Agent Service `Submit`, `PollEvents`, and `Cancel` adapters with version checks, deadlines, trusted CallerContext, and identical request/gRPC metadata.
- Generate a non-empty `client_request_id` and immutable run-derived `agent_session_id`; persist the actual Agent run ID and fail safely if the post-Submit update cannot be committed.
- Persist allowlisted display events atomically with sequence/state changes, preserve Agent ordering, reject conflicting/out-of-order events, and accept only safe projections.
- Make terminal status plus terminal event and final assistant content atomic. Stop forwarding on persistence failure, mark the run failed where possible, and never synthesize an assistant answer.
- Implement cancellation propagation once per run and account-scoped access checks for read/append/cancel/reconnect.
- On startup, mark active runs as `interrupted` when no safe reattachment is implemented; never promote interrupted or unknown state to `completed`.
- Add PostgreSQL integration tests for transaction rollback, sequence conflicts, account isolation, terminal atomicity, and restart recovery.

Acceptance:

- No Agent Service RPC occurs before the local user message/run transaction commits.
- No display event is acknowledged or forwarded before its durable insert commits.
- Every Agent failure path ends in a stable hard failure or interrupted state, never a fake completion.

## T6: Resumable WebSocket Realtime

**Requirements:** 5, 7, 15, 19
**Depends on:** T5
**Estimate:** 0.75 pd

Deliver:

- Implement `GET /api/v1/runs/{run_id}/events?after_seq=` with Maker JWT authentication only.
- Support native `Authorization: Bearer` and the documented browser subprotocol form `polyforge.v1, bearer.<base64url-no-padding-maker-jwt>`; select only `polyforge.v1`, never echo credentials, and enforce the origin allowlist.
- Read persisted events after `after_seq` in sequence order, finish replay before live forwarding, deduplicate by `(run_id, seq)`, and connect live events without dropping a sequence at the replay boundary.
- Implement bounded frames, idle timeout, subscriptions, replay volume, and slow-client disconnect.
- Implement one cancel command per run, status reporting, ping handling, and terminal error frames with `request_id`.
- On reconnect or reconnect during a stream, deliver persisted state and never report completion solely because the socket closed.
- Add fake-Agent and PostgreSQL WebSocket tests for auth failure, replay, duplicate suppression, cancellation, persistence failure, and interrupted runs.

Acceptance:

- `after_seq=N` yields exactly persisted sequences greater than N before live events.
- Token material never appears in response frames, selected subprotocols, logs, or URLs.
- A failed stream ends with an explicit safe terminal state.

## T7: Streamable HTTP MCP Projection

**Requirements:** 4, 5, 12, 13, 15, 19
**Depends on:** T2, T3, T4
**Estimate:** 1.00 pd

Deliver:

- Mount the official Go streamable HTTP MCP handler at `/mcp`; reject Maker JWTs and accept only authenticated `pfg_` Agent Tokens for `initialize`, `tools/list`, and `tools/call`.
- Project each visible Skill with the exact Skill name as tool name and exact input schema as input schema. Include provider ID, required scopes, stale, `cached_at`, and `last_refresh_attempt_at` as non-authoritative metadata.
- Filter `tools/list` by every required scope held by the token. Do not treat cached membership as authorization.
- Route `tools/call` through the shared direct-invocation use case so Registry resolution, argument validation, trusted context, retry, and output validation cannot diverge from REST.
- Return text JSON for every success and add `structuredContent` when the descriptor declares an output schema; return an `isError` result with canonical text and `_meta.polyforge.request_id` on failure.
- Enforce MCP request byte size, JSON nesting, per-token concurrent-call limit, call deadline, and bounded session state.
- Add real streamable HTTP integration tests for initialize, scoped list, success, unauthorized call, stale discovery, invalid arguments, malformed result, and provider failure.

Acceptance:

- An Agent Token can access only `/mcp` MCP surfaces; a Maker JWT cannot.
- A stale `tools/list` never bypasses fresh `ResolveSkill` or scope checks on `tools/call`.
- Tool name and input schema are exactly equal to the validated descriptor after canonical JSON parsing.

## T8: React Chat and Skills UI

**Requirements:** 16, 19
**Depends on:** T2, T3, T5, T6
**Estimate:** 1.25 pd

Deliver:

- Build the authenticated app shell with Chat at `/` and Skills at `/skills`, using React 19, TypeScript, Vite, Tailwind, and Radix primitives.
- Implement in-memory Maker JWT handoff with optional `sessionStorage`; never place JWTs in URLs or long-term storage. Provide the compact host-integration session gate.
- Chat: conversation rail, create/search recent conversations, message timeline, streaming assistant text, run/tool status, reconnect/retry affordance, composer, and mobile drawer behavior.
- Show failed, interrupted, and persistence-failed states with stable code and request ID; never render a blank or fabricated successful answer.
- Skills: grouped service/provider catalog; description, health, last check, idempotency, required scopes, readable input/output schema inspector, and authorization visibility.
- Show stale catalog with a persistent badge and `cached_at` converted to the user's local timezone.
- Keep Agent Tokens out of browser storage and do not implement a token reveal surface in v1; token management remains REST-only.
- Provide stable control dimensions, accessible labels/tooltips, keyboard-only operation, visible focus, and responsive layouts without text/control overlap.
- Add component/API tests and Playwright tests for the first-screen chat flow, stream failure, reconnect, stale catalog display, keyboard flow, and desktop/mobile viewports.

Acceptance:

- First authenticated screen is the usable chat workspace, not a landing page.
- All primary text and controls remain contained and non-overlapping at desktop and mobile widths.
- Stale timestamps and failure states are visible without exposing internal details.

## T9: Hardening, Operations, and End-to-End Verification

**Requirements:** 15, 17, 18, 19
**Depends on:** T4, T5, T6, T7, T8
**Estimate:** 1.50 pd

Deliver:

- Add `/healthz` and secret-free `/readyz`; readiness distinguishes PostgreSQL/configuration, critical Registry/Agent state, and informational provider health.
- Add Prometheus metrics for authentication, Registry, provider, retry, persistence, Agent, and request duration; add structured logs with request IDs and redaction tests.
- Implement request-size/rate policies, graceful shutdown, bounded work draining, WebSocket closure, migration metadata checks, and documented retention/deletion behavior.
- Add the complete fake-stack end-to-end suite and the focused property suite from Requirement 19.
- Run `go test ./...`, race tests where feasible, frontend typecheck/build, PostgreSQL integration, MCP conformance, WebSocket replay, and Playwright desktop/mobile tests.
- Record which paths are fake-only and whether real Registry, Agent Service, and provider contracts were exercised. Do not claim external integration without a successful real endpoint run.

Acceptance:

- All Requirement 19 tests pass against fakes and PostgreSQL, with any unavailable real dependency explicitly reported as fake-only.
- Logs, metrics, errors, and readiness output pass secret/endpoint/stack-trace redaction checks.
- Shutdown accepts no new requests, closes streams, safely settles persistence, and releases database resources.

## Requirement Coverage

| Requirement | Primary tasks |
|---|---|
| 1-3 | T1, T2, T9 |
| 4-5 | T1, T2, T6, T7, T9 |
| 6-7 | T5, T6, T8 |
| 8-9 | T3, T7, T8 |
| 10-13 | T2, T3, T4, T7 |
| 14-15 | T1-T9 |
| 16 | T8 |
| 17 | T1, T9 |
| 18 | T4, T9 |
| 19 | T2-T9 |

## Exit Criteria

- All v1 REST, WebSocket, and `/mcp` paths in the design are implemented with the fixed v1 authentication split.
- No provider-specific Gateway route or model fallback exists.
- Direct REST and MCP invocation share one resolution/validation/retry pipeline.
- Conversation history, event replay, interruption handling, and token revocation survive restart without fabricated success.
- Catalog/health cache metadata is complete, bounded, secret-free, and never used as authorization.
- Build, unit, contract, PostgreSQL, MCP, WebSocket, property, and browser verification results are recorded.
- No existing platform repository is modified. Real integration status is reported precisely; team-service is not considered integrated unless separately exercised.

## Future Final Task: Linux Service Delivery Package (not an M0 blocker)

本任务只在整个 Polyforge 实现收尾时执行，不属于当前 Leader 只读查询/报告 M0，也不反向要求当前创建 Gateway 或任何空服务。

- [ ] 盘点收尾时真实实现、固定版本且可在 Linux 运行的 Polyforge 服务；只有这些服务可以进入交付包。未实现模块、macOS/Windows-only worker 和占位进程不得制作空镜像。
- [ ] 每个入选服务产出固定版本 tag 与可校验 digest 的 Docker 镜像；记录源 commit、镜像 tag、镜像 digest 和构建命令，tag 不得作为 digest 的替代。
- [ ] 提供本地 Compose 或等价最小启动包、只列变量名和安全示例值且不含密钥的 `.env.example`、必要 migration、持久卷与 healthcheck。
- [ ] 提供短的启动、升级、数据库 migration 顺序和回滚说明。回滚不得暗示 forward-only migration 可无损逆转；存在数据兼容边界时必须明确停机/备份/前滚策略。
- [ ] 严格分离 Linux PM/Gateway/Agent 等服务与 macOS/Windows 本机构建、签名、测试 worker。Linux 镜像不得宣称提供 macOS Qt/Electron 构建、Apple 签名/公证或 macOS Electron 测试；容器服务只能通过显式配置连接对应宿主 worker。
- [ ] 没有镜像仓库发布授权时，只做本地镜像构建，或导出带 digest/校验文件、可由接收方导入的镜像包；禁止擅自 push 镜像、上传代码或发布 release。
- [ ] 使用干净配置亲验一次启动、healthcheck、migration/持久卷和当时必要的查询链路；记录命令与结果，不截图、不录屏、不用浏览器取证代替运行检查。
- [ ] 最终清单明确 `included`、`excluded` 与原因，避免把 future candidate 或 fake-only 路径写成已交付服务。
