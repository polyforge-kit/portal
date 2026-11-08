# Polyforge Status M0 Requirements and Future Gateway Candidate

> 当前规范边界：只有第 0 节“Leader 全局状态”轻量只读 Gateway 切片是已裁决的当前实现目标，且本提交仅冻结 Spec。后续原完整 Gateway v1 内容保留为候选设计；没有新的架构放行，不得实施当前 M0 或未来候选。

## 0. 当前 M0：轻量只读 Gateway + Web + 薄 Skill

### 0.1 目标与系统边界

当前核心是一个本仓实现的轻量只读 Gateway：它通过静态 inventory 直接读取各领域实际 MCP 与配置仓库的本机 Git 证据，使用一个确定性 overview use case 同时服务 MCP、REST 和原生 Web。跨域 Skill 降为薄入口，只调用 Gateway 的 `polyforge.status` 并组织 Leader 问法、报告和继续追问。

- 服务使用 Go 1.27.3；业务、HTTP 与 Web 使用标准库，MCP server/client 统一固定 `github.com/modelcontextprotocol/go-sdk v1.8.0`。默认仅监听 `127.0.0.1:8930`；配置必须仍是 IP loopback。M0 无鉴权，因此拒绝 wildcard、LAN 或公网监听。
- M0 不使用 PostgreSQL、Registry、Agent Service、模型调用或 mako-core，不存动态事实、不做后台轮询、不触发 build/test/publish、不写 PM、不分发任务。
- Gateway 直接消费 `pm.project_list`、`pm.issue_list`、`pm.issue_get`、`build.list`、`publish.list`、`test.list` 与 team-service snapshot；字段仍归各事实源，本仓只做受控读取、投影、计数、关联和部分可用。
- Git 只读采集配置仓库的 HEAD、branch/detached、dirty、最近 commit 时间/主题与观察时间；不得 fetch、checkout、reset、clean、commit 或 push。
- team-service 是 agent/阻塞自述的唯一来源，实际 MCP URL 是 `http://127.0.0.1:8900`，tool 为 `snapshot`、输入 `{}`。当前本机不可连接；Gateway 仍查询其他来源，但团队/agent/blocker 分区为 `unknown/unavailable`，整体只能是 `partial`，不得用 PM 或聊天记忆补值。
- 本轮只修改现有三份 Spec。Gateway/Web/Skill 代码必须等待 polyforge 架构 review 明确放行。

### 0.2 对外接口与单一 schema

Gateway 只暴露同一个 overview use case 的三种只读投影：

- streamable HTTP MCP：`POST /mcp`，只注册 `polyforge.status`。
- REST：`GET /api/v1/overview` 与 `GET /api/v1/projects/{project_id}`。
- Web：`GET /` 及 Go embed 的原生 HTML/CSS/JS 静态资源；页面只调用同源 REST。

MCP tool 输入只有可选 `project_id`，不为来源或状态拆 tool：

```json
{
  "project_id": "optional-inventory-id"
}
```

- 省略或 `null` 表示 portfolio；非空值必须精确匹配 inventory `project_id`，否则返回 `project_not_found`。
- REST overview 等价于省略 `project_id`；project REST 路径等价于提供对应值。三种入口必须返回同一 `polyforge.overview.v1` 结构，不各写业务逻辑。
- Gateway 对每个 job list 固定请求最近 20 条且不传 `states`；`has_more=true` 必须显示截断，不能称为全量历史计数。
- `polyforge.status` 为 read-only、idempotent、non-destructive；成功同时返回 `structuredContent` 与 JSON 文本兼容内容。

### 0.3 最小静态 inventory

inventory 是严格 JSON，使用标准库 decoder `DisallowUnknownFields`，只允许保存连接和定位配置，不保存项目状态、工作项、job、commit、健康结果或上次报告：

- 每个事实源对象只有稳定 `source_id` 与 MCP `endpoint`；必须恰好配置 `pm|build|publish|test|team` 各一次。
- 每个项目对象只有唯一且 URL-safe 的 `project_id`、`pm_project_key`、本机绝对 `repo_path`、稳定 `owner_ref`。
- 密钥、token、账号资料缓存和动态显示名不得进入 inventory。当前 PM loopback MCP 无 auth，M0 不定义任何事实源凭据注入。
- `owner_ref` 只是配置引用。PM 返回的 `owner_account_id` 仍是 owner 事实；两者不一致时并列显示并标记冲突，不互相覆盖。
- inventory 中没有的 repo、PM key 或 endpoint 不允许猜测。缺少必需 source/project 字段、重复 ID、非绝对 repo path、含凭据 URL、未知字段或非 loopback listen address 都使 Gateway 启动失败；只有运行时事实响应缺字段才按对应动态字段 `unknown`。

### 0.4 现状矩阵

| 组件 | 当前事实 | M0 声明规则 |
|---|---|---|
| PM | 仓内基线只有 schema/migration；独立 owner 正在实现 3 个只读 tool | 未看到实际 pm server/MCP 装配并真实调用前，不得称为 running |
| build-service | 当前 3 个 tool 代码已实现；`build.list` 正在实现 | 默认地址不等于在线；以本次 `tools/list`/调用为准 |
| publish-service | 当前 3 个 tool 代码已实现；`publish.list` 正在实现 | 同上 |
| test-platform | 当前 3 个 tool 代码已实现；`test.list` 正在实现 | 同上 |
| team-service | MCP URL `http://127.0.0.1:8900`，tool `snapshot({})` 已有，但当前不可用 | agent/blocker 为 `unknown/unavailable`，其他查询继续，整体 `partial` |
| Gateway | 当前只有本 Spec，没有 Go server、MCP、REST 或 Web 入口 | M0 待架构放行后实现 |

所有地址都只是配置或默认值，不是服务在线证据。仓内当前也没有 `SKILL.md` 或真实管理网页入口，不能以 Spec 或未来目录声明已交付。

### 0.5 权威来源与证据等级

| 信息 | 权威来源 | 报告等级 |
|---|---|---|
| 项目、owner、工作项、workflow status、assignee、更新时间 | `pm.*` 当前响应 | `verified`（平台已记录事实） |
| agent 最新动态、待转发、唤醒中、未读待裁决/阻塞自述 | team-service `snapshot({})` 当前响应 | `self_report`，不得升级为实证 |
| build/publish/test job 状态、时间、产物摘要、evidence refs | 各自 `*.list` 当前响应 | `verified`（该事实源记录） |
| HEAD、branch/detached、dirty、最近 commit | Gateway 在 inventory repo 上执行的参数化只读 Git 命令 | `verified`（本机观察） |
| team/agent/blocker 不可取得 | team-service unavailable/partial | `unknown` |
| 缓存或事实源明确标记过期的数据 | 原响应及其时间 | `stale` |
| 缺失、超时、截断、歧义、冲突或不可访问 | 无可靠事实 | `unknown` |

`verified` 只表示“已从标明的事实源或本机命令直接观察”，不表示工作质量、业务完成度、Apple 签名、公证或真实外部环境已经验收。`source=human|agent` 只表示实体创建来源。模型不得从 assignee、更新时间、评论、branch 名、日志文本或状态名称推导 blocker、完成度或因果关系。

### 0.6 必要查询与确定性

1. Handler 校验可选 `project_id`，调用同一 overview use case，并记录 `observed_at`；HTTP/MCP 层不得做计数或关联。
2. `pm.project_list` 一次请求链最多 10 页；每个项目的 `pm.issue_list` 请求链各最多 10 页；每页请求 owner 允许的最大 `limit=100`。到 10 页、cursor 重复、超时或来源 budget 用尽即停止，将 PM 标为 `truncated/partial`、相关总数置为 `unknown`。`pm.issue_get` 只在项目钻取需要 list 未提供的任务详情时按 key 调用，绝不读取或推导 agent/blocker。
3. 分别调用 `build.list`、`publish.list`、`test.list`，固定 `limit=20`、省略 filters。三者互不阻塞；本仓不提前更改 owner schema。
4. 对选中项目的 `repo_path` 执行参数化只读 Git 观察，取得 HEAD、branch/detached、dirty、最近 commit hash/time/subject 与命令时间。
5. 调用 team-service `snapshot`，输入严格为空对象 `{}`；从当前快照投影 agent 最新动态、待转发/唤醒状态和未读待裁决/阻塞自述。失败时 agents/blockers 为 unknown，且整体为 partial。
6. 用精确 key/digest/commit 相等关系做确定性关联和计数，生成结构化报告；最后才允许模型基于结构化字段写摘要。

关联只能采用以下规则：build 的 `resolved_commit` 只有在恰好一个 inventory repo 中能验证为该 commit 时才关联项目；publish 的 source artifact digest 只有与 build artifact digest 精确相等才关联；test 的 artifact digest 只有与 build/publish artifact digest 精确相等才关联。缺字段、多个候选或不相等均为 `unknown/unlinked`，不得按名称、时间接近或模型判断关联。

PM 项目/工作项计数只有在 10 页上限内自然到达 `next_cursor=null` 且没有坏页时才是精确值。job list 只有 `has_more=false` 时才能把匹配结果数称为该查询窗口内的完整计数；`has_more=true` 时只报告 `returned_count` 和截断状态。

### 0.7 `polyforge.overview.v1` 输出与继续追问

结构化输出至少包含：

- `schema_version`: 固定 `polyforge.overview.v1`。
- `report`: `scope=portfolio|project`、可空 `project_id`、`observed_at`、`termination=completed|cancelled`、`overall_status=complete|partial|unavailable`。
- `summary_facts`: 只包含已经确定性计算的 portfolio/project 计数及其 quality；未知值为 `null`，不以 0 代替。
- `projects[]`: `project_id`、PM key/name、inventory owner ref、PM owner ID、任务总数及按 workflow status 计数、PM assignee、最新可关联 build/publish/test、Git、项目 `updated_at`。
- `team`: 只来自 `snapshot({})` 的 agent 最新动态、待转发/唤醒状态，以及显式 `问题|待裁决` 自述；`agents`/`blockers` 均带 `quality=self_report`。team 不提供稳定 project identity，本轮不得把消息猜测关联到某个项目。
- `sources[]`: `source_id`、`status=available|partial|unavailable`、`observed_at`、`latest_source_updated_at`、`stale`、安全 `error_code`、是否截断。
- `evidence[]`: 稳定 `evidence_id`、source/tool 或 Git command 类别、事实源返回的 evidence ref、实体 key/job ID/commit/digest、`observed_at`、`source_updated_at`、`quality=verified|self_report|stale|unknown`。
- `unknowns[]` 与 `conflicts[]`: 指明缺什么、受影响字段和来源，不给推测值。
- Gateway 不返回 `narrative`。薄 Skill 可另行生成中文摘要，但不得出现结构化区没有的计数、状态、关联或结论。

portfolio 返回所有已配置 `project_id`；project drill-down 只返回一个项目。薄 Skill 必须提示可按 `project_id` 继续追问，不得复制动态事实、直接绕过 Gateway 查询来源或触发写操作。

### 0.8 失败、超时与部分可用

- 无效 path/tool input 返回 `invalid_request`；未知 `project_id` 返回 `project_not_found`；无效 inventory 使进程启动失败。
- 每个远程调用使用可取消的 10 秒 deadline；同一来源分页/详情合计上限 30 秒；整个 overview 请求上限 120 秒。超时标记该来源 `partial` 或 `unavailable` 后继续其他来源。
- 单页 schema 不合法、cursor 循环或实体 key 冲突时，将受影响来源标为 `contract_invalid`，丢弃不能信任的计数；不得以空数组伪装成功。
- 来源部分成功时保留已验证实体，但相关总数为 `unknown`，并列出截断位置。旧结果不得跨调用缓存后冒充本次结果。
- 所有事实源不可用时仍返回含 inventory、`sources[]` 与 `unknowns[]` 的 `overall_status=unavailable` 报告，不生成正常态摘要。
- 任一配置来源（含 team 与 Git repo）出现 `unavailable|partial|truncated` 或明确 stale，查询继续但 `overall_status=partial`；只有所有配置来源都完整才是 `complete`。没有任何动态事实时为 `unavailable`。

### 0.9 Web 要求

- 当前 Web 位于本仓未来新增的 `web/`，使用 `go:embed` 的原生 HTML/CSS/JS 单页；M0 不引入 React、Vite、Tailwind、Radix、npm 或 node_modules。
- 页面显示项目、owner、任务计数/状态、agent/assignee、blocker 自述、build/publish/test、Git、source health、updated/observed time 与 evidence ref，并支持按项目钻取和返回 portfolio。
- `unknown`、`unavailable`、`stale`、`self_report` 与 truncated 必须文字可见；不得展示完成百分比、综合健康分或假成功。
- UI 不保存事实，刷新即重新调用 REST。未来完整 React 工作台只有在需要认证、会话/聊天、复杂交互或公共部署时才重新裁决。

### 0.10 M0 验收

实现放行后，必须有不调用付费模型的结构化验收：固定 MCP fake/fixture、临时 Git repo 和不可用 team endpoint 直接测试 overview use case，并用官方 Go SDK MCP client 与 `httptest` 验证 MCP/REST 是同一输出。至少覆盖空 portfolio、单项目多状态、team blocker 自述不升级、PM 10 页上限/cursor 重复、`has_more`、digest/commit 精确关联、多 repo 命中歧义、单源超时、坏 schema、team unavailable、dirty repo 和确定性。

Web 只做 HTML/JS 静态与 API 契约检查；不截图、录屏、浏览器取证。视觉最终由用户验收。薄 Skill 验收只证明它调用实际 `polyforge.status`、保留结构化事实并支持 project 追问；模型摘要不是门禁。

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
