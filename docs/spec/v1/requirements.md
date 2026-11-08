# Polyforge Status M0 Requirements and Future Gateway Candidate

> 当前规范边界：只有第 0 节“Leader 全局状态”只读报告切片是已裁决的当前实现目标，且本提交仅冻结 Spec。后续原 Gateway v1 内容完整保留为候选设计，不是当前实现计划；没有新的架构放行，不得据此创建 Gateway 服务、Registry、Agent Service、PostgreSQL、鉴权、REST/WebSocket/MCP 聚合层或 UI。

## 0. 当前 M0：Leader 全局状态只读报告切片

### 0.1 目标与系统边界

当前核心是一个由实际 Agent 宿主执行的跨域 `polyforge.status` Skill。它读取各领域既有 MCP 与本机 Git 证据，确定性地组织状态、计数、关联、来源和更新时间，再允许模型只撰写基于该结构化结果的摘要。

- Mako、Codex 或其他宿主负责模型循环、MCP client、只读 Git 命令和最终呈现。本仓不实现 Agent 循环，也不嵌入或重写 mako-core；未来 Mako 宿主只复用 mako-core 正式 ABI。
- Skill 直接调用 `pm.project_list`、`pm.issue_list`、`pm.issue_get`、`build.list`、`publish.list`、`test.list` 和 team-service snapshot；不新增代理或聚合 MCP server。
- Skill 不拥有业务事实，不复制事实源 schema，不存储动态状态，不建立统一数据库，不触发 build/test/publish，不写 PM，不做任务分发。
- 当前 team-service snapshot 在本机不可用。报告必须把团队状态标为 `unknown/unavailable`，仍继续完成其他来源报告，不得用历史印象或 agent 自述补值。
- 本轮只修改本仓现有三份 Spec。业务实现必须等待 polyforge 架构 review 明确放行。

### 0.2 单一 Skill 输入

只定义一个 `polyforge.status` Skill，不按 PM/build/publish/test 或 recent/running/failed 拆成碎 Skill。宿主把用户意图规范化为：

```json
{
  "scope": "portfolio",
  "project_key": null,
  "issue_key": null,
  "job_limit": 20
}
```

- `scope` 必须是 `portfolio` 或 `project`；`project` 必须同时提供 inventory 中存在的 `project_key`。
- `issue_key` 可选；提供时必须属于 `project_key`，并通过 `pm.issue_get` 精确查询。portfolio 首问不自动展开每个工作项的长详情。
- `job_states` 可选，值只允许事实源共同接受的 `running|succeeded|failed|interrupted`，无重复；省略表示各事实源的最近记录，不代表全量历史。
- `job_limit` 默认 20，范围 `1..100`。任何 `has_more=true` 都必须显式报告截断，不能把返回条数称为全量计数。
- 用户继续追问某个项目或 issue 时，仍调用同一 Skill，将 `scope` 收窄，不创建第二个详情 Skill。

### 0.3 最小静态 inventory

inventory 只允许保存连接和定位配置，不保存项目状态、工作项、job、commit、健康结果或上次报告：

- 每个事实源连接：稳定 `source_id`、`kind` 和 MCP/snapshot `endpoint`。
- 每个项目：`project_key`（同时是 PM key）、本机绝对 `repo_path`、稳定 `owner_ref`。
- 密钥、token、账号资料缓存和动态显示名不得进入 inventory；凭据由宿主的安全凭据接口注入。
- `owner_ref` 只是配置引用。PM 返回的 `owner_account_id` 仍是 owner 事实；两者不一致时并列显示并标记冲突，不互相覆盖。
- inventory 中没有的 repo、PM key 或 endpoint 不允许由模型猜测。配置缺失按对应字段 `unknown` 处理；无法确定目标范围时返回 `invalid_input`。

### 0.4 权威来源与证据等级

| 信息 | 权威来源 | 报告等级 |
|---|---|---|
| 项目、owner、工作项、workflow status、更新时间 | `pm.*` 当前响应 | `verified`（平台已记录事实） |
| blocker reason 与 reporter/source/time/session | `pm.*` 当前响应 | `self_report`，不得升级为实证 |
| build/publish/test job 状态、时间、产物摘要、evidence refs | 各自 `*.list` 当前响应 | `verified`（该事实源记录） |
| commit、branch/detached、工作区 dirty | 宿主在 inventory repo 上执行的只读 Git 命令 | `verified`（本机观察） |
| 团队成员/agent 状态 | team-service snapshot 当前响应 | 可用时 `verified`；当前为 `unknown/unavailable` |
| 缓存或事实源明确标记过期的数据 | 原响应及其时间 | `stale` |
| 缺失、超时、截断、歧义、冲突或不可访问 | 无可靠事实 | `unknown` |

`verified` 只表示“已从标明的事实源或本机命令直接观察”，不表示工作质量、业务完成度、Apple 签名、公证或真实外部环境已经验收。`source=human|agent` 只表示实体创建来源。模型不得从 assignee、更新时间、评论、branch 名、日志文本或状态名称推导 blocker、完成度或因果关系。

### 0.5 必要查询与确定性

1. 校验 Skill 输入与 inventory；记录本次 `observed_at`。
2. 调用 `pm.project_list` 并跟随 cursor 到结束；project scope 只选择指定 key。逐项目调用 `pm.issue_list` 到结束；只对用户指定 issue 或列表中明确带 blocker 的工作项调用 `pm.issue_get` 补足详情 provenance。
3. 分别调用 `build.list`、`publish.list`、`test.list`。三者互不阻塞，参数只使用其 owner 已定义的 `states`、`target_id`（仅用户明确提供时）和 `limit`；本仓不提前更改 schema。
4. 对选中项目的 `repo_path` 执行只读 Git 观察，至少取得 HEAD commit、branch/detached、dirty 与命令时间。不得 fetch、checkout、reset、clean、commit 或 push。
5. 尝试读取 team-service snapshot；失败只影响 team 分区。
6. 用精确 key/digest/commit 相等关系做确定性关联和计数，生成结构化报告；最后才允许模型基于结构化字段写摘要。

关联只能采用以下规则：build 的 `resolved_commit` 只有在恰好一个 inventory repo 中能验证为该 commit 时才关联项目；publish 的 source artifact digest 只有与 build artifact digest 精确相等才关联；test 的 artifact digest 只有与 build/publish artifact digest 精确相等才关联。缺字段、多个候选或不相等均为 `unknown/unlinked`，不得按名称、时间接近或模型判断关联。

PM 项目/工作项计数只有在所有分页完成且没有坏页时才是精确值。job list 只有 `has_more=false` 时才能把匹配结果数称为该查询窗口内的完整计数；`has_more=true` 时只报告 `returned_count` 和截断状态。

### 0.6 统一输出与继续追问

结构化输出至少包含：

- `report`: `scope`、`project_key`、`observed_at`、`termination=completed|cancelled`、`overall_status=complete|partial|unavailable`。
- `summary_facts`: 只包含已经确定性计算的 portfolio/project 计数及其 quality；未知值为 `null`，不以 0 代替。
- `projects[]`: PM key/name、inventory owner ref、PM owner ID、按 workflow status 的精确工作项计数或 `unknown`、明确 blocker 及其 `self_report` provenance、Git HEAD/dirty、最新可关联 build/publish/test。
- `sources[]`: `source_id`、`status=available|partial|unavailable`、`observed_at`、`latest_source_updated_at`、`stale`、安全 `error_code`、是否截断。
- `evidence[]`: 稳定 `evidence_id`、source/tool 或 Git command 类别、事实源返回的 evidence ref、实体 key/job ID/commit/digest、`observed_at`、`source_updated_at`、`quality=verified|self_report|stale|unknown`。
- `unknowns[]` 与 `conflicts[]`: 指明缺什么、受影响字段和来源，不给推测值。
- `narrative`: 可由模型生成，但不得出现结构化区没有的计数、状态、关联或结论。

portfolio 报告末尾必须给出“可继续查询具体项目”的提示，并列出本次已确认的 `project_key`。project 报告可继续收窄到 issue，但不得在用户未要求时触发写操作或新的运行。

### 0.7 失败、超时与部分可用

- 输入或 inventory 无法确定查询目标时返回 `invalid_input`/`inventory_invalid`，不发起事实查询。
- 每个远程调用使用宿主可取消的 10 秒 deadline；同一来源分页/详情合计上限 30 秒；整次 Skill 上限 120 秒。超时标记该来源 `partial` 或 `unavailable` 后继续其他来源。
- 单页 schema 不合法、cursor 循环或实体 key 冲突时，将受影响来源标为 `contract_invalid`，丢弃不能信任的计数；不得以空数组伪装成功。
- 来源部分成功时保留已验证实体，但相关总数为 `unknown`，并列出截断位置。旧结果不得跨调用缓存后冒充本次结果。
- 所有事实源不可用时仍返回含 inventory、`sources[]` 与 `unknowns[]` 的 `overall_status=unavailable` 报告，不生成正常态摘要。
- team-service 不可用永远是非阻塞降级；PM、CD、Test 或某个 repo 不可用也只影响其拥有字段。

### 0.8 M0 验收

实现放行后，必须有不调用付费模型的结构化验收：用固定 MCP fake/fixture、临时 Git repo 和不可用 team endpoint 运行 Skill 的确定性阶段，直接比较 JSON。至少覆盖空 portfolio、单项目多状态、显式 blocker、自述不升级、分页、`has_more`、digest/commit 精确关联、歧义不关联、单源超时、坏 schema、team unavailable、dirty repo 和同输入同 fixture 输出一致（允许排除 `observed_at`）。模型摘要测试只能是附加项，不能作为结构化正确性的门禁。

当前 spec-only 验收仅检查三份文档一致性、Markdown 结构与 Git diff；不得把 schema 文件存在、付费模型生成文本或未运行的事实源称为 M0 已实现。

## Future Gateway Candidate Context (not scheduled)

以下保留原始 Gateway v1 构想供未来重新裁决。它描述的 Go/PostgreSQL/React、Registry、Agent Service、鉴权与统一入口均未实现，也不是当前 M0 的依赖或退出条件。

## Glossary

- **Gateway**：本仓库提供的边缘服务，负责鉴权、协议翻译、会话持久化、目录展示和调用编排。
- **Maker JWT**：maker-cloud/user 签发的 EdDSA/Ed25519 JWT。v1 只接受 `iss=maker-cloud/user`，账号 ID 取自 `sub`。
- **Agent Token**：由 Maker JWT 持有人创建、以 `pfg_` 为前缀、可撤销的机器调用凭据。
- **Principal**：框架完成鉴权后的可信身份，含账号、agent ID、会话、scopes 和凭据类型。
- **Skill Registry**：维护服务目录、SkillDescriptor、唯一性和最终授权的内部 gRPC 服务。
- **Agent Service**：运行 mako-core、接受对话提交并产生流式 engine event 的内部 gRPC 服务。
- **Skill Provider**：实现统一 generic `Invoke` gRPC 契约的业务服务。
- **SkillDescriptor**：Skill 的稳定元数据，至少包含 name、description、input schema、idempotent、required scopes。
- **CallerContext**：Gateway 通过受信 gRPC metadata 和请求体传递给下游的调用者上下文。
- **Catalog Snapshot**：某一时刻从 Skill Registry 取得的服务、技能与健康视图。
- **Stale**：数据来自缓存且未能在当前读取周期完成刷新；必须同时给出缓存时间。
- **Hard Failure**：请求不得降级为缓存成功、空回复、伪成功或绕过授权；必须返回稳定错误并停止当前操作。

## Requirements

### Requirement 1: 单一且明确的系统边界

**User Story:** 作为 polyforge 维护者，我想让 Gateway 只承担统一入口职责，以便目录、Agent 和业务能力分别由各自服务演进。

#### Acceptance Criteria

1. THE Gateway SHALL expose REST, WebSocket, and streamable HTTP MCP surfaces while using gRPC for calls to Skill Registry, Agent Service, and Skill Providers.
2. THE Gateway SHALL NOT embed mako-core, call a model provider directly, implement business Skill logic, or mutate provider-owned business data.
3. THE Gateway SHALL own only its authentication projections, conversation/history state, invocation audit metadata, catalog cache, and health snapshots.
4. THE Gateway SHALL keep business facts and Skill authorization in their owning services; a Gateway cache SHALL NOT be an authorization authority.
5. THE Gateway v1 SHALL NOT implement account registration, password login, billing, tenants, approval workflows, a design-system product, or a multi-page administration console.
6. THE Gateway SHALL use a dedicated PostgreSQL database named `polyforge_gateway`; it MAY share a PostgreSQL instance with other services but SHALL NOT share their databases, schemas, migrations, or tables.
7. THE Gateway SHALL consume versioned protobuf contracts for Skill Registry, Agent Service, and generic Skill Provider calls.
8. THE Gateway SHALL fail startup when required configuration, the PostgreSQL schema, a supported Maker JWT public key, or an internal contract version is invalid.

### Requirement 2: Maker JWT Authentication

**User Story:** 作为 polyforge 用户，我想用 maker-cloud 账号进入 Gateway，以便不维护第二套账号或密码。

#### Acceptance Criteria

1. WHEN a browser or client shell calls an authenticated REST or WebSocket endpoint, THE Gateway SHALL accept `Authorization: Bearer <maker_jwt>` unless the endpoint is explicitly reserved for Agent Tokens.
2. THE Gateway SHALL verify Maker JWTs locally using an EdDSA/Ed25519 public key loaded from configuration and SHALL NOT call maker-cloud account APIs to authorize an already-issued JWT.
3. THE Gateway SHALL require a valid Ed25519 signature and SHALL require `alg=EdDSA`, `iss=maker-cloud/user`, a non-empty string `sub`, and valid `iat`, `nbf` when present, and `exp` claims.
4. THE Gateway SHALL reject a Maker JWT that is malformed, expired, not yet valid, has an unsupported algorithm, has the wrong issuer, or fails signature verification.
5. THE Gateway SHALL derive the account ID only from the verified `sub` claim and SHALL ignore account or scope fields supplied by a client in headers, query parameters, or request bodies.
6. THE Gateway SHALL keep Maker JWT private key material out of its configuration and SHALL accept only public keys.
7. THE Gateway SHALL expose the account-visible authentication failure as `authentication_failed` without distinguishing an unknown account from an invalid credential.
8. THE Gateway SHALL require TLS for production REST, WebSocket, and MCP traffic.

### Requirement 3: Revocable Agent Tokens

**User Story:** 作为 platform owner，我想给 Codex、Claude Code 或其他外部 agent 发放可撤销的最小权限凭据，以便它们安全地使用 MCP。

#### Acceptance Criteria

1. A Maker JWT holder SHALL be able to create an Agent Token, list its non-secret metadata, and revoke it through authenticated REST endpoints.
2. WHEN an Agent Token is created, THE Gateway SHALL generate a cryptographically random token beginning with `pfg_`, return the plaintext token exactly once, and never make it retrievable again.
3. THE Gateway SHALL persist only a SHA-256 digest of the full Agent Token, a non-secret display hint, scope metadata, timestamps, and revocation state; it SHALL NOT persist or log the plaintext token.
4. An Agent Token SHALL bind a generated stable `agent_id` to exactly one Maker account, the creator-selected explicit scopes, an expiry, and a revocation state.
5. THE Agent Token creation request SHALL require a non-empty label and a future expiry no later than the configured maximum lifetime.
6. WHERE `scopes` is omitted, THE Gateway SHALL issue only the default read scope `skills.read`.
7. THE Gateway SHALL never infer `skills.write` or any other additional scope from a read scope, UI action, agent name, or past token; write authority SHALL require an explicit scope in the creation request.
8. THE Gateway SHALL reject unknown, malformed, duplicate, or account-disallowed scopes and SHALL leave the token table unchanged on validation failure.
9. WHEN an Agent Token is used, THE Gateway SHALL reject it if the digest is unknown, the token is expired, or the token is revoked.
10. WHEN an Agent Token is revoked, THE Gateway SHALL make subsequent authentication fail immediately and SHALL NOT rely on a cached authorization decision.
11. THE Gateway SHALL update token `last_used_at` at most once per minute per token to avoid turning every MCP call into a write.

### Requirement 4: Scoped MCP Tool Discovery and Invocation

**User Story:** 作为外部 agent，我想只看到我获准使用的 Skills，并通过标准 MCP 调用它们，以便复用 polyforge 的工具链。

#### Acceptance Criteria

1. THE Gateway SHALL serve streamable HTTP MCP at `/mcp` and SHALL require `Authorization: Bearer pfg_...` for MCP requests.
2. THE MCP `initialize`, `tools/list`, and `tools/call` operations SHALL run only after successful Agent Token authentication.
3. WHEN `tools/list` is requested, THE Gateway SHALL return only Skills for which the token holds every required scope.
4. IF catalog data used to answer `tools/list` is stale, THEN the Gateway SHALL include stale status and cache time in non-authoritative MCP metadata and SHALL still perform a fresh registry resolution and authorization before any `tools/call`.
5. WHEN `tools/call` names a Skill, THE Gateway SHALL use the exact Skill name as the MCP tool name and the exact Skill input schema as the MCP input schema.
6. WHEN an MCP `tools/call` is accepted, THE Gateway SHALL validate arguments against the Skill input schema, resolve the Skill through Skill Registry using the current Principal, and invoke only the resolved provider route.
7. IF a Skill is unknown, unauthorized, malformed, unavailable, or fails, THEN the Gateway SHALL return an MCP error result and SHALL NOT return cached success or synthetic content.
8. THE Gateway SHALL serialize a successful provider result as MCP structured content when the descriptor declares an output schema and SHALL include a text JSON fallback for compatibility.
9. THE Gateway SHALL enforce configured limits on MCP request bytes, argument nesting, concurrent calls per token, and call duration.

### Requirement 5: REST and WebSocket Edge Contract

**User Story:** 作为浏览器用户或客户端壳，我想通过稳定的 REST 与 WebSocket 使用 Gateway，以便完成对话、查看服务与调用技能。

#### Acceptance Criteria

1. THE Gateway SHALL expose authenticated REST endpoints for conversations, conversation messages, services, skills, and direct Skill invocation.
2. THE Gateway SHALL expose a WebSocket stream for conversation run events, cancellation, and resumable event replay.
3. THE Gateway SHALL accept only Maker JWTs on conversation and UI-oriented endpoints and SHALL accept only Agent Tokens on `/mcp`; credential types SHALL not be silently interchangeable.
4. WHEN an authenticated REST request is malformed, THE Gateway SHALL return a structured error body containing `code`, `message`, and `request_id`.
5. THE Gateway SHALL return HTTP 200 for a successful read or accepted asynchronous operation, 201 for created resources, 202 where work is explicitly accepted for asynchronous completion, 400 for malformed input, 401 for failed authentication, 403 for authorization denial, 404 for unknown resources, 409 for conflicts, 422 for schema-invalid arguments, 429 for local rate limiting, 500 for a local persistence failure, 502 for a malformed upstream result, 503 for unavailable dependencies, and 504 for dependency timeout.
6. THE Gateway SHALL expose only a minimal health endpoint without authentication and SHALL keep readiness diagnostics free of tokens, account data, SQL, routing addresses, and stack traces.
7. THE Gateway SHALL set explicit request/response size limits and SHALL reject oversized bodies before parsing them into unbounded in-memory structures.

### Requirement 6: Conversation Lifecycle Through Agent Service

**User Story:** 作为用户，我想在 Gateway 内与 mako 对话并看到流式进展，以便在一个入口完成开发任务。

#### Acceptance Criteria

1. WHEN a user creates a conversation, THE Gateway SHALL bind it to the authenticated account and persist a title, timestamps, and status.
2. WHEN a user sends a message, THE Gateway SHALL first persist the user message and run record and only then submit the run to Agent Service with the same conversation and caller context.
3. IF persisting the user message or run record fails, THEN the Gateway SHALL return a hard failure and SHALL NOT call Agent Service.
4. THE Gateway SHALL pass a stable `agent_session_id` derived from the run record and a non-empty `client_request_id` to Agent Service.
5. THE Gateway SHALL stream Agent Service events to the UI in sequence and persist each displayable event before acknowledging or forwarding it as durable history.
6. IF an event cannot be persisted, THE Gateway SHALL stop forwarding durable events, terminate the stream with `conversation_persist_failed`, and mark the run failed without fabricating an assistant response.
7. IF Agent Service authentication, submission, streaming, or terminal result fails, THEN the Gateway SHALL surface a stable hard failure, mark the run failed where persistence remains available, and SHALL NOT fall back to another model, provider, cached answer, or local completion.
8. WHEN a run completes, THE Gateway SHALL persist the terminal status and final assistant content atomically with the terminal event sequence.
9. THE Gateway SHALL allow a run to be cancelled and SHALL propagate cancellation to Agent Service.
10. THE Gateway SHALL prevent an account from reading, appending to, cancelling, or subscribing to another account's conversation.
11. THE Gateway SHALL support conversation history after reconnect and process restart without claiming an interrupted run succeeded.
12. THE Gateway SHALL not expose chain-of-thought, hidden prompts, raw model payloads, tool secrets, or internal routing in conversation history or UI events.

### Requirement 7: Resumable WebSocket Events

**User Story:** 作为用户，我想在网络抖动后继续查看同一次运行，以便不丢失对话进展。

#### Acceptance Criteria

1. The WebSocket stream SHALL authenticate the same Principal as the REST request creating or reading the conversation.
2. Every persisted run event SHALL have a monotonically increasing per-run sequence number and a stable event ID.
3. WHEN a client connects with a known `after_seq`, THE Gateway SHALL replay persisted events with sequence greater than `after_seq` before forwarding live events.
4. THE Gateway SHALL deduplicate live events by run ID and sequence and SHALL preserve Agent Service event ordering.
5. WHEN a client sends an authorized cancel command, THE Gateway SHALL invoke cancellation once per run and SHALL report the resulting run status.
6. IF the WebSocket closes without a terminal run event, THEN the client SHALL be able to reconnect and continue from the last received sequence; the Gateway SHALL NOT silently declare completion.
7. THE WebSocket protocol SHALL bound frame size, idle time, per-connection subscriptions, and replay volume.

### Requirement 8: Skill Catalog Consistency

**User Story:** 作为平台维护者，我想让服务与 Skill 目录保持确定、唯一且可解释，以便不同 provider 的启动顺序不会改变调用结果。

#### Acceptance Criteria

1. THE Gateway SHALL obtain catalog facts and route resolution from Skill Registry rather than from provider self-report in an edge request.
2. A Skill name SHALL have the exact form `<provider>.<verb>`, with exactly one separator dot and both segments non-empty.
3. THE provider segment SHALL match a registered service ID; a Skill referencing an unregistered provider SHALL make the registration invalid.
4. THE Skill name SHALL be globally unique across all registered providers.
5. IF any registration source submits a name already present, THEN Skill Registry SHALL return `skill_name_conflict`, preserve the previous catalog unchanged, and expose no partial registration.
6. WHEN multiple Skills are registered in one batch, THE registration SHALL be atomic and order-independent; any invalid or duplicate entry SHALL leave the entire catalog unchanged.
7. THE SkillDescriptor SHALL require a non-empty description, a valid JSON Schema object for input, an explicit boolean `idempotent` value, and an explicit scope list.
8. THE Gateway SHALL validate Skill Registry responses before caching or displaying them and SHALL reject malformed names, missing providers, duplicate names, invalid schemas, and route/name mismatch with `catalog_contract_invalid`.
9. THE Gateway SHALL NOT assign, rewrite, alias, or case-fold Skill names at the edge.
10. THE Gateway SHALL preserve a stable ordering for catalog responses so repeated reads of an unchanged catalog produce the same order.

### Requirement 9: Discovery Cache and Service Health

**User Story:** 作为用户，我想快速看到服务、Skills 和最近健康状态，同时知道数据是否可能过期。

#### Acceptance Criteria

1. THE Gateway MAY cache service metadata, SkillDescriptor metadata, and recent health snapshots, but SHALL NOT cache authentication decisions, authorization decisions, provider success, or write results.
2. Every cached catalog or health response SHALL carry `stale`, `cached_at`, and `last_refresh_attempt_at`.
3. WHEN a refresh succeeds, THE Gateway SHALL atomically replace the affected snapshot and clear stale status.
4. WHEN a refresh fails but a previous snapshot exists, THE Gateway SHALL serve it only for discovery/display, mark it stale, preserve the previous cache timestamp, and expose a safe dependency error.
5. WHEN no previous snapshot exists and Skill Registry is unavailable, THE Gateway SHALL return `catalog_unavailable` and SHALL NOT derive a catalog from token scopes, provider health, or conversation data.
6. Service health SHALL use only `healthy`, `degraded`, `unavailable`, or `unknown`, together with `last_checked_at` and a safe reason code.
7. A missing or failed health probe SHALL NOT be represented as healthy and SHALL NOT block direct Skill resolution unless the selected invocation protocol requires it.
8. THE Gateway SHALL use bounded, jittered refresh intervals and SHALL prevent concurrent refreshes from overlapping.

### Requirement 10: Generic Provider Invocation

**User Story:** 作为 Skill Provider 开发者，我想实现一个统一调用契约，以便新增 Skill 时不需要在 Gateway 中增加路由分支。

#### Acceptance Criteria

1. THE Gateway SHALL invoke a provider through generic gRPC `Invoke(provider_id, verb, args_json, CallerContext)` and SHALL NOT require provider-specific Gateway code.
2. WHEN Skill Registry resolves a Skill, THE Gateway SHALL require that the returned provider ID and verb join exactly to the requested Skill name.
3. THE Gateway SHALL validate JSON arguments against the descriptor input schema before invoking the provider and SHALL reject invalid arguments before any provider call.
4. THE Gateway SHALL require a successful provider response to contain valid JSON and SHALL validate it against the descriptor output schema when one is declared.
5. THE Gateway SHALL treat a malformed provider response as `provider_result_invalid` and SHALL NOT forward it as success.
6. THE Gateway SHALL map provider transport failures to safe external errors while preserving the original gRPC code in internal telemetry.
7. THE Gateway SHALL resolve provider network endpoints from trusted Gateway configuration and SHALL never accept an endpoint from a caller, Skill argument, or provider response.
8. THE Gateway SHALL use TLS and authenticated service identity for production internal gRPC connections.

### Requirement 11: Trusted Caller Context and PM Compatibility

**User Story:** 作为业务 provider，我想从统一上下文中可靠取得账号、agent、会话、scopes 和请求 ID，以便执行审计、幂等和权限校验。

#### Acceptance Criteria

1. THE Gateway SHALL construct CallerContext after authentication and SHALL overwrite any caller-supplied internal identity metadata.
2. CallerContext SHALL contain trusted `account_id`, `agent_id`, optional `agent_session_id`, `scopes`, `client_request_id`, `request_id`, and caller source.
3. THE Gateway SHALL propagate CallerContext in generic Invoke request fields and trusted gRPC metadata; downstream providers SHALL treat metadata as authoritative and SHALL reject inconsistent payload fields.
4. WHEN a Skill input schema declares `client_request_id`, THE Gateway SHALL take that value from validated arguments, place the same value in metadata, and require exact equality.
5. WHEN `client_request_id` is absent from a mutating Skill whose provider contract requires it, THE Gateway SHALL return `invalid_arguments` and SHALL NOT invoke the provider.
6. WHEN a Skill input schema declares `agent_session_id`, THE Gateway SHALL require the argument value to equal the trusted context value rather than letting it override identity.
7. For direct non-chat invocation, THE Gateway SHALL use an explicitly supplied valid agent session ID or derive a request-scoped session ID; it SHALL reject a conflicting argument.
8. For chat-originated Skill calls, Agent Service SHALL propagate the run's stable agent session identity so repeated writes in one run share idempotency scope.
9. THE Gateway and Agent Service SHALL remain compatible with existing PM write tools that require `agent_session_id` and `client_request_id` arguments while also receiving the same values as trusted metadata.
10. THE Gateway SHALL NOT use `client_request_id` to cache, replay, or synthesize a successful provider result.

### Requirement 12: Authorization

**User Story:** 作为安全负责人，我想确保未获授权的 Skill 绝不执行，且不同入口共享同一授权事实。

#### Acceptance Criteria

1. THE Gateway SHALL match a direct Skill invocation to a current Principal and SHALL require an explicit successful Skill Registry authorization result before calling the provider.
2. A Principal SHALL be authorized only when it holds every scope required by the resolved SkillDescriptor.
3. THE Gateway SHALL NOT infer authorization from prior `tools/list`, cached catalog membership, token creation, account ownership, service health, or a successful invocation.
4. IF authorization is denied, THEN the Gateway SHALL invoke no provider and SHALL return `permission_denied` without disclosing the provider endpoint, method, or hidden Skill metadata.
5. THE Gateway SHALL reject any Registry response that reports success while omitting the descriptor, provider, verb, or required scope decision.
6. THE Gateway SHALL use the same Skill Registry authorization semantics for direct REST/MCP calls and Agent Service-originated Skill calls.
7. THE Gateway SHALL drop or reject unknown scopes from untrusted requests and SHALL store token scopes in canonical sorted unique form.

### Requirement 13: Retry and Idempotency

**User Story:** 作为调用方，我想让幂等读操作从短暂故障中恢复，同时绝不自动重试可能产生重复副作用的操作。

#### Acceptance Criteria

1. THE Gateway SHALL treat a Skill as retryable only when its descriptor explicitly declares `idempotent=true`.
2. A retry SHALL occur only for gRPC `UNAVAILABLE`, `DEADLINE_EXCEEDED`, `RESOURCE_EXHAUSTED`, or a provider-declared retryable status.
3. For an idempotent Skill, THE Gateway SHALL make at most three retries after the initial call, using 100 ms, 250 ms, and 500 ms delays before attempts two through four.
4. THE Gateway SHALL keep the same trusted `client_request_id`, arguments, deadline budget, and CallerContext for every retry.
5. THE Gateway SHALL stop retrying when the overall call deadline expires or the retry budget is exhausted, then return `retry_exhausted` with the last safe reason.
6. THE Gateway SHALL NOT automatically retry a Skill whose `idempotent` flag is false or omitted.
7. THE Gateway SHALL NOT retry authentication failures, authorization failures, schema failures, unknown Skills, invalid provider results, or cancellation.
8. Gateway retry behavior SHALL NOT change provider-owned deduplication semantics or imply that Gateway caches the result.

### Requirement 14: PostgreSQL Persistence and Recovery

**User Story:** 作为维护者，我想让 token、会话和运行状态可靠持久化，以便重启后仍能安全恢复。

#### Acceptance Criteria

1. THE Gateway SHALL use versioned, forward-only migrations for its dedicated PostgreSQL database.
2. THE Gateway SHALL persist Agent Tokens, conversations, conversation messages, runs, run events, and non-secret invocation audit metadata.
3. THE Gateway SHALL scope every conversation, message, run, and event read or write by the authenticated account.
4. THE Gateway SHALL use database constraints or unique indexes to prevent duplicate run event sequences, duplicate Agent Token digests, and cross-conversation run references.
5. THE Gateway SHALL update a user message, run creation, and run link in a transaction or SHALL leave no partially visible accepted run.
6. WHEN the Gateway restarts, it SHALL mark runs that were active without a live stream as `interrupted` unless it can safely reattach to Agent Service with the same run identity.
7. THE Gateway SHALL never convert an interrupted or unknown run state into `completed`.
8. THE Gateway SHALL retain raw secrets, Maker JWTs, Agent Token plaintext, provider credentials, and complete tool arguments/results outside persistent storage.
9. THE Gateway SHALL store only safe display projections of Agent Service events when full engine events contain hidden prompts, tool secrets, or internal payloads.
10. THE Gateway SHALL apply a documented retention policy for conversations, events, and invocation audit records and, when deletion is enabled by configuration, SHALL expose account-scoped conversation deletion.

### Requirement 15: Errors, Limits, and Non-Disclosure

**User Story:** 作为调用方和 SRE，我想得到稳定、可处理又不泄露内部信息的错误，以便定位问题而不扩大攻击面。

#### Acceptance Criteria

1. Every externally visible error SHALL have the canonical text form `<stable_code>: <safe message>`.
2. Stable codes SHALL include at least `authentication_failed`, `permission_denied`, `invalid_request`, `invalid_arguments`, `skill_not_found`, `skill_name_conflict`, `catalog_unavailable`, `catalog_contract_invalid`, `provider_unavailable`, `provider_timeout`, `provider_result_invalid`, `retry_exhausted`, `conversation_persist_failed`, `agent_unavailable`, `agent_run_failed`, and `internal_error`.
3. External errors SHALL NOT contain SQL, stack traces, internal hostnames, provider endpoints, gRPC method names, raw metadata, Maker JWTs, Agent Tokens, request headers, secrets, or another account's identity.
4. WHEN forwarding a provider or Agent Service failure, THE Gateway SHALL use a safe public message and record the internal cause under the same request ID.
5. THE Gateway SHALL assign or validate a request ID for every request and return it in HTTP bodies, MCP error metadata, and WebSocket terminal failure events.
6. THE Gateway SHALL emit structured logs and counters for authentication outcome, registry latency/outcome, provider latency/outcome, retry attempt, conversation persistence outcome, Agent Service latency/outcome, and request duration.
7. THE Gateway SHALL redact authorization headers, token-shaped strings, JWT-shaped strings, cookies, SQL parameters, and configured secret values from logs and traces.
8. THE Gateway SHALL NOT log message bodies, tool arguments, provider results, or raw engine events by default.
9. THE Gateway SHALL rate-limit authentication failures, token creation, direct Skill invocation, and conversation submission with bounded, configurable policies.

### Requirement 16: Web UI

**User Story:** 作为用户，我想在一个安静、可扫描的工作台里聊天并查看服务能力，以便不用在多个系统之间切换。

#### Acceptance Criteria

1. THE Web UI SHALL be a React + TypeScript SPA served by the Gateway and SHALL use the authenticated Gateway REST/WebSocket APIs.
2. The first authenticated screen SHALL be the conversation workspace, with a conversation rail, message timeline, run state, streaming indicators, retry/reconnect affordance, and message composer.
3. The second primary view SHALL be the service and Skill catalog, grouped by service and showing description, health, last check time, idempotency, required scopes, and stale/cached indicators.
4. WHEN catalog data is stale, THE UI SHALL visibly show both stale status and the exact cached timestamp in the user's local timezone.
5. WHEN a stream fails or a run is interrupted, THE UI SHALL expose that state and SHALL NOT show a fabricated assistant completion.
6. WHEN an Agent Token is created through the UI, if implemented, THE UI SHALL display the plaintext token once in a non-persistent reveal surface and SHALL never place it in browser storage, URLs, or logs.
7. THE UI SHALL NOT render raw SQL, stack traces, internal endpoints, JWTs, Agent Tokens, or hidden prompts.
8. THE UI SHALL be responsive on desktop and mobile, keep controls and text inside their containers, and support keyboard-only operation and visible focus.
9. THE UI SHALL use familiar icon controls for actions, accessible labels/tooltips, and a restrained operational-tool visual style rather than a marketing landing page.
10. THE UI SHALL support at least `/` and `/skills` routes or equivalent same-page navigation without a page reload.

### Requirement 17: Configuration and Operability

**User Story:** 作为运维者，我想用明确配置启动 Gateway，并观察到它依赖的服务是否可用。

#### Acceptance Criteria

1. THE Gateway SHALL load configuration from environment variables and SHALL reject unknown security-critical values, missing required values, invalid durations, and malformed provider targets at startup.
2. Required configuration SHALL include PostgreSQL connection settings, Maker JWT public key PEM, expected issuer, MCP and REST listen addresses, Skill Registry target, Agent Service target, and configured Skill Provider endpoints.
3. THE Gateway SHALL provide liveness and readiness endpoints, with readiness reporting PostgreSQL and configuration state separately from optional catalog freshness.
4. THE Gateway SHALL support graceful shutdown that stops accepting new requests, closes WebSocket subscriptions, completes or fails in-flight persistence safely, and releases database resources.
5. THE Gateway SHALL expose Prometheus-compatible metrics and structured JSON logs with request IDs and no secret values.
6. THE Gateway SHALL provide deterministic local development configuration and fake Registry/Agent/Provider servers for tests.
7. THE Gateway SHALL not require a Rust toolchain or load a mako-core cdylib.

### Requirement 18: Cross-Platform Provider Conformance

**User Story:** 作为 platform owner，我想让现有和未来平台按同一 provider 契约接入，而不在本次工作中修改它们。

#### Acceptance Criteria

1. A conforming provider SHALL implement generic `Invoke`, register service and Skill descriptors with Skill Registry, return stable domain errors, and read account/session/scopes from trusted metadata.
2. A conforming provider SHALL validate its input schema even when Gateway already validated it.
3. `pm-platform` SHOULD retain its current `agent_session_id` and `client_request_id` tool arguments for compatibility but SHALL treat Gateway metadata as the trusted source and reject mismatches.
4. `pm-platform`, `cd-platform`, and `test-platform` SHALL NOT require Gateway-specific business code branches.
5. THE v1 Gateway implementation SHALL NOT modify or migrate any existing platform repository.
6. Future providers SHALL add services and Skills through registry descriptors and generic invocation, not by adding Gateway route tables or provider-specific handlers.

### Requirement 19: Verification Baseline

**User Story:** 作为维护者，我想用自动化测试证明鉴权、授权、重试、恢复和协议投影正确，以便在高风险边界上安全演进。

#### Acceptance Criteria

1. THE solution SHALL include unit tests for Maker JWT validation, Agent Token hashing/lifecycle, scope filtering, input validation, error translation, and cache staleness.
2. THE solution SHALL include contract tests with fake Skill Registry, Agent Service, and Skill Provider gRPC servers.
3. THE solution SHALL include PostgreSQL integration tests for tokens, conversations, run events, transactional failure, account isolation, and restart recovery.
4. THE solution SHALL include property tests proving authorization equivalence, catalog order independence, MCP/Skill projection fidelity, and retry safety over non-idempotent Skills.
5. THE solution SHALL include real streamable HTTP MCP integration tests for `initialize`, `tools/list`, successful `tools/call`, unauthorized call, invalid arguments, and error results.
6. THE solution SHALL include WebSocket reconnect/replay tests and a browser end-to-end test for the first-screen chat flow and stale catalog display.
7. THE solution SHALL not claim a provider or Agent Service integration succeeded unless its real contract endpoint was exercised; otherwise the report SHALL identify the dependency as fake-only.
