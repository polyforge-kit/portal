# Polyforge Status M0 Design and Future Gateway Candidate

> 规范优先级：第 0 节是当前 M0 轻量 Gateway 权威设计；原第 1-15 节完整保留为未来完整 Gateway 候选，不得在本轮实施。两者冲突时以第 0 节和 `requirements.md` 第 0 节为准。

## 0. 当前 M0 设计：轻量只读 Gateway

### 0.1 架构与 owner 边界

```mermaid
flowchart LR
    W[Native Web] -->|REST| GW[Loopback Gateway]
    A[Agent / thin Skill] -->|polyforge.status MCP| GW
    GW --> O[deterministic overview use case]
    O --> PM[pm.* MCP]
    O --> B[build.list MCP]
    O --> P[publish.list MCP]
    O --> T[test.list MCP]
    O --> TS[team snapshot MCP core]
    O --> G[local read-only Git]
```

Gateway 是一个进程、一个装配点和一个内存内 overview use case。Go 1.27.3 业务、HTTP 与 Web 使用标准库 `net/http`、`encoding/json`、`embed`、`os/exec`；MCP server/client 唯一非标准库依赖固定为 `github.com/modelcontextprotocol/go-sdk v1.8.0`。服务默认监听 `127.0.0.1:8930`，不引入数据库、外部 Web 框架、前端工具链或模型 SDK。MCP、REST 和 Web handler 都是薄壳，不能各自实现计数或关联。

| 契约 | Owner | 本仓只做什么 |
|---|---|---|
| `pm.project_list` / `pm.issue_list` / `pm.issue_get` 字段、分页、错误 | pm-platform | 按原样消费并标注来源 |
| `build.list` / `publish.list` 字段、排序、evidence refs | cd-platform | 按原样消费并用精确 commit/digest 关联 |
| `test.list` 字段、报告摘要、evidence refs | test-platform | 按原样消费并用精确 digest 关联 |
| `snapshot({})` agent/blocker 自述与在线语义 | team-service | 核心来源；一律 self_report，不可用为 unknown/overall partial |
| HEAD/branch/dirty/最近 commit | Gateway Git adapter | 参数化只读观察，不把日志文本当业务状态 |
| 查询顺序、质量标签、跨域关联、overview schema、MCP/REST/Web | gateway/integration 本仓 | 一个确定性 use case |
| Leader 问法、调用与继续追问 | 本仓薄 Skill | 只调用 Gateway，不保存或重算动态事实 |

首条链路所需的若干事实源 tool 仍处在各 owner 的实现过程中。Gateway 每次请求按实际 MCP `tools/list`/调用结果判断可用性；文档与默认地址不等于 runtime 已上线。本仓不能为等待中的 tool 建兼容假实现，也不能提前冻结 owner 尚未放行的额外字段。

### 0.2 进程、目录与 inventory

架构放行后的最小目录按领域边界组织，不提前创建未来完整 Gateway 目录：

```text
gateway/
  cmd/polyforge-gateway/       # 唯一装配点
  internal/inventory/          # 静态连接/项目定位配置
  internal/source/             # 官方 Go SDK streamable HTTP MCP clients
  internal/gitevidence/        # 参数化只读 git
  internal/overview/           # 唯一计数、关联和 report use case
  internal/httpapi/            # REST、SDK MCP handler 与 embed 静态壳
  web/                         # index.html, app.js, styles.css
  skills/polyforge-status/     # 固定薄 Skill 入口
```

当前仓只有 `docs/spec/v1`，没有上述实现目录、`SKILL.md` 或真实管理网页入口。M0-K 的 Skill 固定入口为 `skills/polyforge-status/SKILL.md`。

inventory 是严格 JSON：

```json
{
  "sources": [
    {"source_id": "pm", "endpoint": "<required-owner-provided-loopback-url>"},
    {"source_id": "build", "endpoint": "http://127.0.0.1:8910/mcp"},
    {"source_id": "publish", "endpoint": "http://127.0.0.1:8911/mcp"},
    {"source_id": "test", "endpoint": "http://127.0.0.1:8920/mcp"},
    {"source_id": "team", "endpoint": "http://127.0.0.1:8900"}
  ],
  "projects": [
    {
      "project_id": "example",
      "pm_project_key": "EXAMPLE",
      "repo_path": "/absolute/path/to/repository",
      "owner_ref": "maker-user-id-or-team-reference"
    }
  ]
}
```

示例只说明 shape，不是在线声明；PM endpoint 没有本仓默认值，启动前必须替换占位符。标准库 JSON decoder 必须调用 `DisallowUnknownFields`，顶层只接受 `sources/projects`，source 对象只接受 `source_id/endpoint`，project 对象只接受 `project_id/pm_project_key/repo_path/owner_ref`。sources 必须恰好包含 `pm|build|publish|test|team` 各一次。`project_id` 使用 `^[a-z0-9][a-z0-9-]{0,62}$`；source/project ID 唯一；endpoint 只允许无 userinfo/fragment 的 `http`/`https` URL；当前 PM loopback 无 auth，不接受 credential 字段。`repo_path` 必须绝对并在启动时验证为 Git worktree。Git 使用 `exec.CommandContext("git", "-C", repoPath, ...)` 等参数化调用，绝不经 shell 拼接 inventory 文本。

### 0.3 MCP、REST 与执行状态机

HTTP surface：

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/healthz` | 仅进程存活；不把事实源可用性混入 liveness |
| `GET` | `/api/v1/overview` | portfolio overview |
| `GET` | `/api/v1/projects/{project_id}` | 单项目 drill-down |
| `POST` | `/mcp` | stateless streamable HTTP MCP |
| `GET` | `/` 与静态路径 | embed 原生单页 |

Gateway 不手写 JSON-RPC、protocol negotiation、session 或 streamable HTTP transport。server 使用 `github.com/modelcontextprotocol/go-sdk v1.8.0` 的 stateless streamable HTTP handler；所有 PM/CD/Test/team 出站连接使用同版本官方 SDK client。SDK 负责 `initialize`、notification、`ping`、`tools/list`、`tools/call` 与 transport 细节。Gateway `tools/list` 恰好返回 `polyforge.status`，input schema 固定为：

```json
{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "project_id": {
      "type": ["string", "null"],
      "pattern": "^[a-z0-9][a-z0-9-]{0,62}$"
    }
  }
}
```

handler 采用 stateless 模式，不保存 MCP session 或跨请求事实。固定 SDK 负责协议协商；Gateway 只实现 tool 注册、输入校验、overview 调用和结果/安全错误投影。

REST/MCP 都设置 `Cache-Control: no-store`。M0 Web 同源访问，不启用 CORS。server 启动时解析 listen address 并要求 IP `IsLoopback()`；不能用反向代理配置把无鉴权 M0 暴露到非本机网络。

```text
validate_project_id
  -> discover_source_capabilities
  -> enumerate_pm_scope
  -> read_pm_issues_and_selected_details
  -> read_build_publish_test_lists
  -> observe_configured_git_repositories
  -> read_team_snapshot
  -> normalize_and_link_deterministically
  -> emit_polyforge_overview_v1
```

阶段规则：

1. REST/MCP handler 只把 optional `project_id` 传给 overview；`discover_source_capabilities` 确认本次连接是否具有所需 tool，不把 tool 缺失升级为全局失败。
2. `pm.project_list` 一次请求链最多 10 页；每个项目的 `pm.issue_list` 请求链各最多 10 页；每页都传 owner 最大 `limit=100`，保持 owner cursor 顺序并检测重复。只有在各自上限内自然到达 `next_cursor=null` 才能给对应精确 count；页数上限、cursor 重复、30 秒来源 budget 或请求超时都会把 PM 标记 `truncated/partial`，相关 count 为 unknown。`pm.issue_get` 只在 project drill-down 需要 list 未提供的任务详情时调用；PM 不提供 agent/blocker 字段。
3. build/publish/test 分别以 `limit=20`、无 states/target filter 调用。它们可并发，但结果在进入投影前按 owner 的稳定顺序复核；任一来源失败不取消另外两个。
4. Git 对每个选中 repo 执行等价于 `git rev-parse HEAD`、`git symbolic-ref --short -q HEAD`、`git status --porcelain=v1`、`git log -1 --format=%H%x00%cI%x00%s` 的只读观察。commit 关联验证使用等价于 `git cat-file -e <hash>^{commit}` 的参数化调用。任何失败只使该 repo Git 分区 unknown。
5. 连接 team-service 的实际 URL `http://127.0.0.1:8900`，调用 `snapshot` 且输入 `{}`。只从该快照投影 agent 最新动态、待转发/唤醒状态和未读待裁决/阻塞自述，quality 固定 `self_report`。当前预期连接失败；记录安全错误码和本次观察时间，agents/blockers 为 unknown，整体为 partial。
6. overview 只接收结构化结果，不解析人类日志生成状态。计数、排序、最新项选择、link 和 quality 均由确定性规则完成，然后由 REST/MCP 原样投影。

超时默认值是单次远程调用 10 秒、同来源 30 秒、整个 overview 120 秒。HTTP client 使用总超时、响应 body 上限和 context cancellation；必须在 `sources[]` 记录 timeout，不能静默返回空值。客户端取消时停止新查询；已有证据时返回 `overall_status=partial`、`termination=cancelled`，尚无证据时返回 `cancelled` 错误。

### 0.4 规范化与关联

内部规范化 envelope 不替代 owner DTO；它只包裹原实体引用：

```json
{
  "source_id": "build",
  "entity_kind": "job",
  "entity_id": "job-...",
  "observed_at": "2026-11-08T12:00:00Z",
  "source_updated_at": "2026-11-08T11:59:00Z",
  "quality": "verified",
  "payload_ref": "in-memory current call result"
}
```

- `payload_ref` 只表示本次调用内的对象关系，不持久化原响应。
- 时间保持事实源的 RFC3339 值；无 source time 时为 `null`，只保留 `observed_at`，不能用观察时间补造更新时间。
- 最新项按 owner 已返回的确定性顺序选择；本仓不重新定义 job 生命周期。
- build -> project：`resolved_commit` 必须格式合法，并在恰好一个配置 repo 中验证为 commit。零个匹配为 unlinked，多个 repo 命中为 ambiguous；不增加 repo identity 字段，`project_id` 仍是 inventory 稳定身份。
- publish -> build：source artifact SHA-256 与某个 build artifact SHA-256 完全相等。多个相等候选时保留 digest 证据但 project link 为 ambiguous。
- test -> build/publish：test artifact SHA-256 与 build 或 publish artifact SHA-256 完全相等。若两条链指向不同项目则记录 conflict，不任选其一。
- evidence ref 是“事实源声称并返回的本地引用”；除非宿主实际检查对应文件，否则不能再声称文件内容/哈希已验证。Git 观察与 MCP 记录是不同 evidence，不互相替代。

### 0.5 `polyforge.overview.v1` 报告契约

```json
{
  "schema_version": "polyforge.overview.v1",
  "report": {
    "scope": "portfolio",
    "project_id": null,
    "observed_at": "2026-11-08T12:00:00Z",
    "termination": "completed",
    "overall_status": "partial"
  },
  "summary_facts": {
    "project_count": 1,
    "project_count_quality": "verified"
  },
  "projects": [],
  "team": {
    "agents": {"items": [], "quality": "unknown", "reason": "team_unavailable"},
    "blockers": {"items": [], "quality": "unknown", "reason": "team_unavailable"}
  },
  "sources": [],
  "evidence": [],
  "unknowns": [],
  "conflicts": [],
  "follow_up": {
    "supported": true,
    "project_ids": ["example"]
  }
}
```

每个 `projects[]` 的最小结构固定为：

```json
{
  "project_id": "example",
  "identity": {
    "pm_project_key": "EXAMPLE",
    "name": "Example",
    "quality": "verified"
  },
  "owner": {
    "inventory_ref": "owner-ref",
    "account_id": "maker-user-id",
    "quality": "verified"
  },
  "work": {
    "total": {"value": 3, "quality": "verified"},
    "by_status": {"todo": 1, "in_progress": 1, "review": 0, "done": 1},
    "items": [
      {
        "key": "EXAMPLE-1",
        "type": "task",
        "title": "Task title",
        "status": "in_progress",
        "assignee_account_id": "maker-user-id",
        "updated_at": "2026-11-08T11:00:00Z",
        "quality": "verified"
      }
    ]
  },
  "assignees": [
    {"account_id": "maker-user-id", "assigned_issue_count": 1, "quality": "verified"}
  ],
  "delivery": {
    "build": {"items": [], "returned_count": 0, "has_more": false},
    "publish": {"items": [], "returned_count": 0, "has_more": false},
    "test": {"items": [], "returned_count": 0, "has_more": false}
  },
  "git": {
    "head": "40-hex-commit",
    "branch": "main",
    "detached": false,
    "dirty": false,
    "recent_commit": {
      "hash": "40-hex-commit",
      "committed_at": "2026-11-08T10:00:00Z",
      "subject": "commit subject"
    },
    "observed_at": "2026-11-08T12:00:00Z",
    "quality": "verified"
  },
  "updated_at": "2026-11-08T11:00:00Z",
  "evidence_ids": ["pm:project:EXAMPLE", "git:example:HEAD"]
}
```

Owner DTO 允许新增字段时 Gateway 可以透传到 evidence，但 `polyforge.overview.v1` 上述字段不得改名。nullable owner 字段必须显式为 `null`。`delivery.*.items` 保留 owner status projection，并额外携带 `project_link=linked|unlinked|ambiguous` 与相关 evidence IDs；不复制或重命名 owner state/stage 枚举。

字段约束：

- `overall_status=complete` 仅当本次范围内所有配置来源（PM、build、publish、test、team 与相关 Git repo）均得到可信完整、未截断响应。任一来源 unavailable/partial/truncated 都使整体为 `partial`；只要仍有动态事实就保留部分结果。没有任何动态事实时才是 `unavailable`。
- `projects[]` 以 `project_id` 升序，工作项状态计数键使用 PM owner 的原枚举；未知计数用 `{ "value": null, "quality": "unknown", "reason": "..." }`，不用 0。每项包含 `identity`、`owner`、`work`、PM `assignees`、`delivery`、`git`、`updated_at` 和 evidence IDs。
- `team.agents` 与 `team.blockers` 只来自 `snapshot({})`。agent item 保留 agent ID、最新消息时间/类型、待转发与唤醒中等 snapshot 字段；blocker 只收录 snapshot 中显式 `type=问题|待裁决` 的未处理自述，保留 channel/from/time/body 引用。两者 quality 固定 `self_report`；team 不可用时两个分区都是 `{items:[], quality:"unknown", reason:"team_unavailable"}`。
- team snapshot 没有 Gateway `project_id`，本轮不按 channel、agent 名或文本把 agent/blocker 猜测关联到项目。模型摘要必须使用“agent 自述/报告阻塞”，不能写成“已证实被阻塞”。
- `sources[]` 每次至少列 inventory 中本次范围涉及的所有来源；`status`、`observed_at`、`latest_source_updated_at`、`stale`、`truncated`、`error_code` 不得省略。具体实体时间保留在 evidence 的 `source_updated_at`。
- stale 只在事实源明确标记 stale，或响应来自该事实源声明的缓存且带缓存时间时成立；此时 source status 为 partial，整体也为 partial。单纯更新时间久远只展示年龄，不擅自判 stale。
- Gateway 不产生 narrative。薄 Skill 可在结构化结果之外生成中文摘要，但不得修改、缓存或补造 overview 字段；无模型时 JSON 与 Web 仍是完整产物。

### 0.6 原生 Web

`web/index.html` 提供语义化页面骨架，`web/app.js` 只负责 fetch、项目选择与无损渲染，`web/styles.css` 定义清晰的 operational layout。Go 用 `//go:embed` 编译这三个文件，不生成构建产物，也没有 package manager。

portfolio 首屏包含 source health、team agent/blocker 自述分区、项目表/列表和观察时间；选择项目后调用 project REST，展示 owner、任务状态计数、PM assignee、最新 build/publish/test、Git HEAD/branch/dirty/最近 commit、source updated/observed time 与 evidence refs。team 分区保持全局且不伪造项目关联。unknown/unavailable/stale/self_report/truncated 使用文字标签和说明，不只靠颜色。页面不展示百分比、评分、趋势推断或“全部正常”等综合结论。

页面首次加载、手动刷新和项目切换才发请求；没有定时轮询、本地缓存或浏览器存储。API 失败保留明确错误和重试按钮，不用旧数据伪装当前成功。未来 React 工作台的翻盘条件是认证、对话/会话、复杂写交互或公共部署至少一项进入已裁决范围。

### 0.7 安全错误与重试

稳定整次错误仅有 `invalid_request`、`project_not_found`、`cancelled`、`internal_projection_error`；`inventory_invalid` 是启动错误。远端 `authentication_failed`、`permission_denied`、`tool_unavailable`、`timeout`、`contract_invalid`、`source_unavailable` 记录在对应 source，不伪装为整次正常，也不泄漏 token、URL userinfo、完整 headers、stack 或 inventory 外路径。

M0 只对 discovery/只读连接建立阶段允许至多一次短重试；分页 `tools/call` 不自动重试，避免在不清楚 owner transport 语义时产生重复/乱序页面。用户或 Web 可重新请求 overview。Gateway 不跨请求缓存动态结果，因此不存在把旧成功投影成本次成功的路径。

### 0.8 无模型验收设计

放行后的实现必须把“source adapters -> normalized observations -> deterministic overview”与 MCP/REST/Web 薄壳分开。验收入口直接向 overview 注入 fixture：

| Fixture | 必须断言 |
|---|---|
| empty | project count 0，非 404，team unknown |
| full | PM 精确计数，commit/digest 唯一关联，source/update/evidence 完整 |
| self-report | team agent/blocker 永远是 self_report，PM 不产生 blocker |
| partial | 单源 timeout 不遮蔽其他来源，总数 unknown 而非 0 |
| truncated | `has_more=true` 只给 returned_count，不声称历史全量 |
| corrupt | contract_invalid，不用空列表替代坏响应 |
| ambiguous | 多 repo commit 或多 digest 候选不建立 project link |
| git-dirty | 临时 repo 的 HEAD/branch/dirty 为本次 verified 观察 |
| deterministic | 除时间字段外，重复运行字节级等价 |

测试不得请求任何模型。另用 `github.com/modelcontextprotocol/go-sdk v1.8.0` client 验证 `initialize`、`tools/list`、portfolio/project `tools/call` 和 partial error projection；用 `httptest` 验证两个 REST 与 MCP structured content 深度相等；用临时 Git repo 验证 HEAD/branch/dirty/最近 commit。Web 只校验 embed 文件、同源 API 路径和必要 DOM 文本，不截图、录屏或浏览器取证，视觉由用户验收。

M0-K 必须按当前环境 `skill-creator` 指令创建 `skills/polyforge-status/SKILL.md`，保持入口简短且自包含，不创建无实际用途的占位资源，并运行该 Skill 提供的 validator。薄 Skill 只验收：调用实际 Gateway `polyforge.status`、传递 optional `project_id`、保持结构化事实、生成中文 Leader 口径并提示继续追问；不得存动态事实。

## Future Gateway Candidate (not scheduled)

以下第 1-15 节是既有大而全 Gateway 构想的保留文本。只有出现独立统一入口、跨宿主鉴权/会话持久化和 UI 的真实需求，并由用户与 polyforge 架构重新裁决后，才可把其中选定部分移回当前计划。

## 1. Overview

Gateway 是 polyforge-kit 的统一边缘层和工作台。它不重写业务能力，只把三种入口收敛到同一身份、同一 Skill 目录和同一调用规则：

- 浏览器与客户端壳使用 REST 和 WebSocket。
- 外部 agent 使用 streamable HTTP MCP，固定路径 `/mcp`。
- Gateway 与内部服务之间只使用 gRPC。

核心数据流：

```mermaid
graph LR
    Browser[Browser / Client Shell] -->|Maker JWT + REST/WS| GW[Gateway]
    Agent[Codex / Claude Code / mako] -->|pfg token + MCP| GW
    GW -->|gRPC| REG[Skill Registry]
    GW -->|gRPC| AS[Agent Service]
    GW -->|gRPC| PM[Skill Provider]
    GW -->|SQL| PG[(polyforge_gateway)]
```

对话的唯一执行者是 Agent Service。Gateway 只提交对话、持久化事件并转发流；它没有本地模型、缓存答案或降级回复。直接 Skill 调用的唯一路由来源是 Skill Registry；Gateway 没有按 provider 编写的路由分支。

### 1.1 Fixed Decisions

| Topic | v1 decision |
|---|---|
| Backend | Go 1.27.3 |
| Database | PostgreSQL, dedicated database `polyforge_gateway` |
| Frontend | React 19 + TypeScript + Vite + Tailwind CSS + Radix primitives |
| Host/Agent identity | Maker JWT for REST/WS; revocable `pfg_` Agent Token for MCP |
| JWT | EdDSA/Ed25519, `iss=maker-cloud/user`, account from `sub`, local verification |
| MCP | Streamable HTTP at `/mcp` |
| Direct provider call | generic unary gRPC `Invoke(provider_id, verb, args_json, CallerContext)` |
| Registry authority | unique `provider.verb` names, current authorization on every call |
| Cache | discovery metadata and recent health only; always expose stale/cache timestamps |
| Retry | idempotent Skills only; up to three retries at 100/250/500 ms |
| UI | chat first; services/skills second |

### 1.2 Explicit Non-Goals

- No account registration, password login, billing, tenants, approval workflow, or role administration.
- No Skill Provider implementation and no changes to `pm-platform`, `cd-platform`, or `test-platform`.
- No model call, prompt storage, mako-core FFI loading, or business-data ownership in Gateway.
- No gateway-side Skill route table, authorization cache, write-result cache, or replay of successful writes.
- No multi-region deployment, distributed WebSocket fan-out, workflow engine, or general-purpose API gateway.

## 2. Process and Package Structure

```text
gateway/
  cmd/gateway/                 # only assembly point
  internal/
    auth/                      # Maker JWT and Agent Token authentication
    catalog/                   # Registry client, validation, cache, health probing
    conversations/             # conversation/run use cases
    invocation/                # schema validation, auth gate, provider call, retry
    realtime/                  # run event persistence and WebSocket hub
    httpapi/                   # REST/WS shells
    mcpfacade/                 # streamable HTTP MCP shell
    agentclient/               # Agent Service gRPC adapter
    registryclient/            # Skill Registry gRPC adapter
    providerclient/            # generic provider gRPC adapter
    store/postgres/            # repositories and transactions
    config/
    observability/
  contracts/
    proto/
    openapi.yaml
  migrations/
  web/                         # source; build output embedded with go:embed
  test/
    fakes/                     # fake Registry/Agent/Provider servers
    e2e/
```

Dependency rules:

- `httpapi` and `mcpfacade` only authenticate, decode, validate wire shape, call use cases, and translate errors.
- `conversations` and `invocation` do not import Go HTTP or MCP SDK types.
- Postgres repositories do not call gRPC peers.
- `catalog` never supplies an authorization result to `invocation`; the latter calls Registry `ResolveSkill` on every invocation.
- Provider endpoints are configuration, not business routing; provider-specific Go code is forbidden.

## 3. Internal Contracts

### 3.1 Registry Consumer Contract

Gateway consumes the following registry surface. Registry implementation is outside this repo.

```protobuf
syntax = "proto3";
package polyforge.registry.v1;

service SkillRegistry {
  rpc GetCatalog(GetCatalogRequest) returns (CatalogSnapshot);
  rpc ResolveSkill(ResolveSkillRequest) returns (ResolveSkillResponse);
}

message Principal {
  string account_id = 1;
  string agent_id = 2;
  repeated string scopes = 3;
}

message ServiceDescriptor {
  string provider_id = 1;
  string display_name = 2;
  string description = 3;
}

message SkillDescriptor {
  string name = 1;                  // exactly "<provider>.<verb>"
  string description = 2;
  bytes input_schema_json = 3;      // JSON Schema object
  bytes output_schema_json = 4;     // optional JSON Schema object
  bool idempotent = 5;
  repeated string required_scopes = 6;
}

message GetCatalogRequest {
  Principal caller = 1;
}

message CatalogSnapshot {
  string revision = 1;
  repeated ServiceDescriptor services = 2;
  repeated SkillDescriptor skills = 3;
}

message ResolveSkillRequest {
  string skill_name = 1;
  Principal caller = 2;
  string request_id = 3;
}

message ResolveSkillResponse {
  SkillDescriptor descriptor = 1;
  string provider_id = 2;
  string verb = 3;
  bool authorized = 4;
  string deny_code = 5;
}
```

Contract rules:

- `provider_id` and `verb`, joined by one dot, must equal `descriptor.name`.
- Registry, not Gateway, enforces global uniqueness and atomic batch registration.
- Any duplicate name from any registration source is `skill_name_conflict`.
- A batch is all-or-nothing and order-independent.
- `ResolveSkill` returns the descriptor used for argument validation and a current authorization decision.
- The Gateway rejects blank, duplicate, malformed, or inconsistent registry data as `catalog_contract_invalid`.

### 3.2 Agent Service Consumer Contract

Gateway uses the architecture-level Agent Service shape and adds trusted session metadata.

```protobuf
syntax = "proto3";
package polyforge.agent.v1;

service AgentService {
  rpc Submit(SubmitRequest) returns (SubmitResponse);
  rpc PollEvents(PollEventsRequest) returns (stream EventEnvelope);
  rpc Cancel(CancelRequest) returns (CancelResponse);
}

message CallerContext {
  string account_id = 1;
  string agent_id = 2;
  string agent_session_id = 3;
  repeated string scopes = 4;
  string client_request_id = 5;
  string request_id = 6;
}

message SubmitRequest {
  string task_id = 1;               // gateway conversation id
  string goal = 2;                  // latest user message
  CallerContext caller = 3;
}

message SubmitResponse {
  string run_id = 1;
}

message PollEventsRequest {
  string run_id = 1;
  uint64 after_seq = 2;
  CallerContext caller = 3;
}

message EventEnvelope {
  string run_id = 1;
  uint64 seq = 2;
  oneof event {
    TextEvent text = 3;
    ActionRequestEvent action_request = 4;
    NeedConfirmEvent need_confirm = 5;
    ActionResultEvent action_result = 6;
    DoneEvent done = 7;
    ErrorEvent error = 8;
  }
}

message TextEvent { string text = 1; }
message ActionRequestEvent { string call_id = 1; string tool = 2; bytes args_json = 3; }
message NeedConfirmEvent { string call_id = 1; string tool = 2; bytes args_json = 3; }
message ActionResultEvent { string call_id = 1; string summary = 2; bool is_error = 3; }
message DoneEvent { string answer = 1; uint32 turns = 2; }
message ErrorEvent { string code = 1; string safe_message = 2; }

message CancelRequest { string run_id = 1; CallerContext caller = 2; }
message CancelResponse { bool accepted = 1; string state = 2; }
```

`agent_session_id` for one Gateway run is immutable. Agent Service invokes Skills through the same Registry and generic provider contracts as direct Gateway calls. It never returns provider failure as a successful Done event.

### 3.3 Generic Skill Provider Contract

Every provider exposes the same gRPC service:

```protobuf
syntax = "proto3";
package polyforge.provider.v1;

service SkillProvider {
  rpc Invoke(InvokeRequest) returns (InvokeResponse);
  rpc Health(HealthRequest) returns (HealthResponse);
}

enum CallerSource {
  CALLER_SOURCE_UNSPECIFIED = 0;
  CALLER_SOURCE_MAKER_USER = 1;
  CALLER_SOURCE_EXTERNAL_AGENT = 2;
  CALLER_SOURCE_AGENT_SERVICE = 3;
}

message CallerContext {
  string account_id = 1;
  string agent_id = 2;
  string agent_session_id = 3;
  repeated string scopes = 4;
  string client_request_id = 5;
  string request_id = 6;
  CallerSource source = 7;
}

message InvokeRequest {
  string provider_id = 1;
  string verb = 2;
  bytes args_json = 3;
  CallerContext caller = 4;
}

message InvokeResponse {
  bytes result_json = 1;
  string provider_request_id = 2;
}

message HealthRequest {
  string provider_id = 1;
}

message HealthResponse {
  string provider_id = 1;
  string state = 2;                 // healthy | degraded | unavailable
  string reason_code = 3;
}
```

Gateway sets trusted gRPC metadata and request fields:

| Metadata | Source |
|---|---|
| `x-polyforge-request-id` | Gateway-generated or validated inbound request ID |
| `x-polyforge-account-id` | verified Maker JWT `sub` or Agent Token owner |
| `x-polyforge-agent-id` | verified Agent Token `agent_id`, `mako`, or service identity |
| `x-polyforge-agent-session-id` | Gateway run session or direct-call session |
| `x-polyforge-scopes` | canonical comma-separated scope list |
| `x-polyforge-client-request-id` | validated argument or explicit client request ID |

Downstream providers treat metadata as authoritative. The duplicated `CallerContext` exists for typed use cases and observability; mismatch is a protocol error. PM compatibility works by keeping `agent_session_id` and `client_request_id` in tool arguments while requiring those values to equal trusted metadata.

## 4. Authentication and Authorization

### 4.1 Maker JWT

```text
Authorization: Bearer <maker_jwt>
```

Validation order:

1. Strict bearer parsing; reject multiple credentials.
2. Decode only the public JWT header/payload without trusting fields.
3. Require `alg=EdDSA`; reject `none`, symmetric algorithms, and algorithm confusion.
4. Verify Ed25519 signature with the configured PEM public key.
5. Require exact issuer `maker-cloud/user`.
6. Require string `sub`; validate `exp`, `iat`, and optional `nbf`.
7. Apply a small configured clock skew.
8. Build a Maker Principal with account ID `sub`.

v1 Maker Principal scopes are `skills.read` and `skills.write`; these are account-level policy values, not JWT claims. No account service callback occurs. The UI is responsible for obtaining the token from the existing maker account flow; Gateway does not own login.

### 4.2 Agent Token

Token shape:

```text
pfg_<32 random bytes encoded as unpadded base64url>
```

Only `SHA-256(full_token)` is stored. Authentication:

1. Require exact prefix `pfg_`.
2. Length-check before hashing.
3. Hash the full token and look up the digest.
4. Require `expires_at > now` and `revoked_at IS NULL`.
5. Build an External Agent Principal with account ID, generated agent ID, scopes, token ID, and `source=external_agent`.

Token management:

```http
POST /api/v1/agent-tokens
Authorization: Bearer <maker_jwt>
Content-Type: application/json

{
  "label": "local-codex",
  "scopes": ["skills.read"],
  "expires_in_seconds": 2592000
}
```

Response:

```json
{
  "id": "uuid",
  "agent_id": "agent_uuid",
  "label": "local-codex",
  "token": "pfg_once_only_value",
  "token_hint": "…AbC1",
  "scopes": ["skills.read"],
  "expires_at": "2026-12-02T00:00:00Z",
  "created_at": "2026-11-02T00:00:00Z"
}
```

`GET /api/v1/agent-tokens` never returns `token`. `POST /api/v1/agent-tokens/{id}/revoke` is idempotent: already revoked remains revoked and no other token is affected.

Scope policy:

- Scope syntax is `^[a-z][a-z0-9.-]{0,63}$`.
- `skills.read` is the default Agent Token scope.
- Read-only Skills require `skills.read`.
- Registry/provider conformance requires every mutating Skill to declare `skills.write` plus any provider-specific scope.
- Side-effect class is not inferred from `idempotent`; Gateway enforces the descriptor's required-scope set and does not guess whether an ambiguous Skill is mutating.
- `skills.write` and all provider-specific scopes must be requested explicitly.
- Maker JWT principals hold account-level read/write authority in v1; Agent Tokens may be narrower.
- The v1 allowed Agent Token scope set comes from `POLYFORGE_ALLOWED_AGENT_SCOPES`, defaulting to `skills.read,skills.write`. Provider-specific scopes become requestable only when the operator adds them to this set; token creation does not infer allowed scopes from catalog membership or past tokens.

### 4.3 Authorization Invariant

```text
provider_call(request) occurs
  => Registry.ResolveSkill(request.skill, current_principal).authorized
  => requiredScopes(skill) ⊆ principal.scopes
```

`tools/list`, a cached catalog, account ownership, and prior calls never satisfy this invariant.

## 5. Catalog, Cache, and Health

### 5.1 Validation

The catalog module validates every `CatalogSnapshot` before exposing it:

- provider IDs and verbs use the registry contract format;
- exactly one dot joins name;
- provider ID is in `services`;
- Skill names are unique;
- descriptor schemas parse as JSON objects;
- required scopes are non-empty and canonical;
- service list and Skill list have deterministic order.

Any violation returns `catalog_contract_invalid` and leaves the previous cache unchanged.

### 5.2 Cache

```go
type SnapshotMeta struct {
    Revision             string
    Stale                bool
    CachedAt             time.Time
    LastRefreshAttemptAt time.Time
    LastErrorCode        string
}

type CatalogSnapshot struct {
    Services []Service
    Skills   []Skill
    Meta     SnapshotMeta
}
```

Defaults:

- catalog refresh TTL: 30 seconds;
- maximum stale display age: 5 minutes;
- refresh timeout: 3 seconds;
- background refresh jitter: ±20%;
- health interval: 30 seconds;
- health timeout: 2 seconds.

Refresh behavior:

- Single-flight prevents overlapping refreshes.
- A successful refresh atomically swaps the complete snapshot.
- A failed refresh keeps the old snapshot, marks it stale, updates `LastRefreshAttemptAt`, and preserves `CachedAt`.
- Once the previous snapshot is older than the maximum stale display age, discovery returns `catalog_unavailable`; the expired snapshot is retained only for diagnostics and is never used for authorization or invocation.
- Gateway never serves stale data as authorization.
- No snapshot plus registry failure returns `catalog_unavailable`.

`tools/list` may use the cached snapshot for discovery but includes `_meta.polyforge.catalog = {stale, cached_at, last_refresh_attempt_at}`. Each `tools/call` calls `ResolveSkill` again.

### 5.3 Health

Gateway probes each configured provider with bounded-concurrency gRPC `Health`. It stores only the latest result and timestamp. Provider health does not decide authorization. A missing endpoint or failed probe produces `unavailable`; a provider with a recent successful probe and a non-fatal reason is `degraded`; no probe is `unknown`.

`/readyz` reports:

- PostgreSQL and configuration as required dependencies;
- Registry and Agent Service as critical dependencies with recent status;
- provider health as informational unless a future endpoint explicitly requires it.

## 6. REST and WebSocket API

### 6.1 REST

| Method | Path | Auth | Purpose |
|---|---|---|---|
| `GET` | `/healthz` | none | process liveness |
| `GET` | `/readyz` | none | dependency/config readiness, no secrets |
| `POST` | `/api/v1/agent-tokens` | Maker JWT | create token, plaintext returned once |
| `GET` | `/api/v1/agent-tokens` | Maker JWT | list own token metadata |
| `POST` | `/api/v1/agent-tokens/{id}/revoke` | Maker JWT | revoke own token |
| `GET` | `/api/v1/conversations` | Maker JWT | list own conversations |
| `POST` | `/api/v1/conversations` | Maker JWT | create conversation |
| `GET` | `/api/v1/conversations/{id}` | Maker JWT | conversation and messages |
| `DELETE` | `/api/v1/conversations/{id}` | Maker JWT | delete own conversation when deletion is enabled |
| `POST` | `/api/v1/conversations/{id}/messages` | Maker JWT | persist message, submit run |
| `POST` | `/api/v1/runs/{id}/cancel` | Maker JWT | cancel own run |
| `GET` | `/api/v1/services` | Maker JWT | services and health |
| `GET` | `/api/v1/skills` | Maker JWT | Skill catalog |
| `GET` | `/api/v1/skills/{skill_name}` | Maker JWT | descriptor and schema |
| `POST` | `/api/v1/skills/{skill_name}/invoke` | Maker JWT | direct generic invocation |

Direct invocation request:

```json
{
  "arguments": {
    "limit": 50
  },
  "client_request_id": "optional-explicit-id",
  "agent_session_id": "optional-explicit-session"
}
```

`client_request_id` and `agent_session_id` inside `arguments` are compared to the trusted envelope values. The Gateway does not cache the result.

Trusted-context precedence for direct invocation:

- If the envelope supplies `client_request_id`, it is the trusted value.
- If the envelope omits it and the validated arguments contain `client_request_id`, the argument value becomes trusted only after schema validation and equality checks.
- If neither supplies a required `client_request_id`, the call fails before provider invocation.
- If the envelope supplies `agent_session_id`, it is the trusted value and a conflicting argument is rejected.
- If the envelope omits `agent_session_id` and the validated arguments contain it, Gateway adopts that explicit argument as the trusted session value.
- If neither supplies `agent_session_id`, Gateway creates a request-scoped session ID.
- A successful call never makes either identifier reusable as a cached result.

### 6.2 WebSocket

```text
GET /api/v1/runs/{run_id}/events?after_seq=42
```

Authentication:

- native clients send `Authorization: Bearer <maker_jwt>` during the upgrade;
- browsers send subprotocols `polyforge.v1, bearer.<base64url-no-padding-maker-jwt>`;
- the server selects only `polyforge.v1` and never echoes the token subprotocol;
- origins are checked against an allowlist.

Server frames:

```json
{"type":"event","event_id":"uuid","seq":43,"event":{"type":"assistant.delta","text":"..."}}
{"type":"terminal","run_id":"uuid","status":"completed","seq":99}
{"type":"error","code":"conversation_persist_failed","message":"...","request_id":"..."}
```

Client frames:

```json
{"type":"cancel"}
{"type":"ping"}
```

Replay queries persisted events after `after_seq` in sequence order. Live events are not sent until replay finishes. A slow client is disconnected rather than growing an unbounded queue.

## 7. MCP Projection

MCP uses the official Go SDK streamable HTTP handler at `/mcp`.

Skill to tool:

```json
{
  "name": "pm.project_list",
  "description": "List projects",
  "inputSchema": {"type":"object"},
  "annotations": {
    "idempotentHint": true
  },
  "_meta": {
    "polyforge": {
      "provider_id": "pm",
      "required_scopes": ["skills.read"],
      "catalog_stale": false,
      "cached_at": "2026-11-02T00:00:00Z",
      "last_refresh_attempt_at": "2026-11-02T00:00:00Z"
    }
  }
}
```

`readOnlyHint` is omitted because the v1 descriptor has no trustworthy side-effect flag; Gateway must not infer it from `idempotent` or required scopes.

`tools/call` pipeline:

1. Authenticate `pfg_` token.
2. Validate MCP session and request shape.
3. Call Registry `ResolveSkill` with current Principal.
4. Reject unknown, malformed, or unauthorized routes.
5. Validate arguments against `input_schema_json`, including bounded JSON nesting.
6. Build trusted CallerContext and metadata.
7. Call provider `Invoke` with retry policy when idempotent.
8. Validate result JSON and optional output schema.
9. Return `structuredContent` plus text JSON, or an MCP `isError` result with `_meta.polyforge.request_id`.

No provider endpoint, gRPC method, stack trace, or hidden schema appears in MCP output.

## 8. Direct Invocation Flow

```mermaid
sequenceDiagram
    participant C as Caller
    participant G as Gateway
    participant R as Skill Registry
    participant P as Skill Provider

    C->>G: REST or MCP skill + arguments
    G->>R: ResolveSkill(name, current principal)
    R-->>G: descriptor + provider/verb + authorized
    G->>G: validate schema and trusted context
    G->>P: Invoke(provider, verb, args_json, caller)
    alt retryable and idempotent
        P-->>G: retryable gRPC status
        G->>P: retry with same request id and backoff
    end
    P-->>G: result_json or domain error
    G->>G: validate result
    G-->>C: typed success or safe error
```

Retry policy:

```text
max_retries = 3
delays      = [100ms, 250ms, 500ms]
retryable   = UNAVAILABLE | DEADLINE_EXCEEDED | RESOURCE_EXHAUSTED | provider-declared retryable
condition   = descriptor.idempotent == true
```

The retry loop receives one overall context deadline. An exhausted context stops further attempts. Cancellation and all non-retryable statuses stop immediately.

## 9. Conversation Flow

```mermaid
sequenceDiagram
    participant U as User/UI
    participant G as Gateway
    participant DB as PostgreSQL
    participant A as Agent Service

    U->>G: POST conversation message
    G->>DB: insert user message + run(status=submitting)
    alt persistence failed
        G-->>U: conversation_persist_failed
    else persisted
        G->>A: Submit(conversation_id, goal, caller)
        alt unavailable or rejected
            G->>DB: mark run failed
            G-->>U: agent_unavailable / agent_run_failed
        else accepted
            A-->>G: agent run_id
            G->>DB: update run(running, agent_run_id)
            G->>A: PollEvents
            loop each Agent event
                G->>DB: insert safe event + update state atomically
                G-->>U: persist-before-forward event
            end
        end
    end
```

Key rules:

- The user message is durable before Agent Service is called.
- If any durable event write fails, Gateway stops forwarding, sends a terminal error, marks the run failed if possible, and does not continue as if the run were healthy.
- A malformed, duplicate-conflicting, or out-of-order Agent event hard-fails the run.
- The UI never receives a fabricated assistant answer.
- `agent_session_id` is the Gateway run ID, stable across every Skill call in that run.
- `client_request_id` is generated by Agent Service or the caller and preserved through tool metadata.
- The actual Agent run ID is stored after `Submit`; if that database update fails, the request is a hard failure and the local run is marked for reconciliation.

Event projections are allowlisted:

| Agent event | Persisted display event |
|---|---|
| Text | `assistant.delta` text |
| NeedConfirm | `run.needs_confirmation` with call ID and tool name |
| ActionRequest | `tool.started` with tool name; no raw arguments |
| ActionResult | `tool.finished` with truncated safe summary and error flag |
| Done | `run.completed` with final answer |
| Error | `run.failed` with stable safe code/message |

Raw prompts, hidden reasoning, complete tool arguments/results, model payloads, and credentials are never persisted by Gateway.

## 10. PostgreSQL Design

Database name: `polyforge_gateway`.

```sql
CREATE TABLE agent_tokens (
    id              uuid PRIMARY KEY,
    account_id      text NOT NULL,
    agent_id        text NOT NULL UNIQUE,
    label           varchar(120) NOT NULL,
    token_sha256    bytea NOT NULL UNIQUE,
    token_hint      varchar(16) NOT NULL,
    scopes          text[] NOT NULL,
    created_at      timestamptz NOT NULL,
    expires_at      timestamptz NOT NULL,
    revoked_at      timestamptz,
    last_used_at    timestamptz,
    CONSTRAINT agent_tokens_hash_len CHECK (octet_length(token_sha256) = 32),
    CONSTRAINT agent_tokens_expiry CHECK (expires_at > created_at),
    CONSTRAINT agent_tokens_scope_count CHECK (cardinality(scopes) BETWEEN 1 AND 32),
    CONSTRAINT agent_tokens_revoked_order CHECK (revoked_at IS NULL OR revoked_at >= created_at)
);
CREATE INDEX agent_tokens_account_idx ON agent_tokens (account_id, created_at DESC);

CREATE TABLE conversations (
    id              uuid PRIMARY KEY,
    account_id      text NOT NULL,
    title           varchar(200) NOT NULL,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    archived_at     timestamptz
);
CREATE INDEX conversations_account_idx
    ON conversations (account_id, updated_at DESC, id);

CREATE TABLE runs (
    id                uuid PRIMARY KEY,
    conversation_id   uuid NOT NULL REFERENCES conversations(id),
    account_id        text NOT NULL,
    client_request_id text NOT NULL,
    agent_session_id  text NOT NULL,
    agent_run_id      text UNIQUE,
    status            text NOT NULL,
    last_event_seq    bigint NOT NULL DEFAULT 0,
    error_code        text,
    created_at        timestamptz NOT NULL,
    started_at        timestamptz,
    finished_at       timestamptz,
    CONSTRAINT runs_status_valid CHECK (
        status IN ('submitting', 'running', 'completed', 'failed', 'cancelled', 'interrupted')
    )
);
CREATE INDEX runs_conversation_idx ON runs (conversation_id, created_at DESC);
CREATE INDEX runs_active_idx ON runs (status, created_at)
    WHERE status IN ('submitting', 'running');

CREATE TABLE conversation_messages (
    id              uuid PRIMARY KEY,
    conversation_id uuid NOT NULL REFERENCES conversations(id),
    run_id          uuid REFERENCES runs(id),
    account_id      text NOT NULL,
    role            text NOT NULL,
    content         text NOT NULL,
    created_at      timestamptz NOT NULL,
    CONSTRAINT messages_role_valid CHECK (role IN ('user', 'assistant', 'system'))
);
CREATE INDEX messages_conversation_idx
    ON conversation_messages (conversation_id, created_at, id);

CREATE TABLE run_events (
    run_id          uuid NOT NULL REFERENCES runs(id),
    seq             bigint NOT NULL,
    event_id        uuid NOT NULL UNIQUE,
    type            text NOT NULL,
    payload         jsonb NOT NULL,
    created_at      timestamptz NOT NULL,
    PRIMARY KEY (run_id, seq),
    CONSTRAINT run_events_seq_positive CHECK (seq > 0)
);

CREATE TABLE invocation_audit (
    id              uuid PRIMARY KEY,
    account_id      text NOT NULL,
    agent_id        text NOT NULL,
    agent_token_id  uuid REFERENCES agent_tokens(id),
    skill_name      text NOT NULL,
    request_id      text NOT NULL,
    client_request_id text,
    outcome         text NOT NULL,
    grpc_code       text,
    attempts        integer NOT NULL,
    duration_ms     bigint NOT NULL,
    created_at      timestamptz NOT NULL,
    CONSTRAINT invocation_audit_attempts CHECK (attempts BETWEEN 1 AND 4)
);
CREATE INDEX invocation_audit_account_time_idx
    ON invocation_audit (account_id, created_at DESC);
```

Notes:

- IDs are generated by Go so transaction boundaries are explicit and testable.
- Scope arrays are canonicalized before persistence; application validation rejects duplicates.
- No raw token, JWT, tool arguments, or provider result is stored.
- Run/event updates use serializable or row-locking transactions where sequence assignment can race.
- Queries always include account predicates, even when IDs are globally unique.
- Migrations run at startup only in local/dev mode or through an explicit migrate command in production.

## 11. Error Model

Canonical public error:

```json
{
  "error": {
    "code": "permission_denied",
    "message": "permission_denied: caller lacks the required scope",
    "request_id": "req_..."
  }
}
```

MCP errors use the same `code: message` as the first text content, `isError=true`, and `_meta.polyforge.request_id`. Error text never includes provider endpoints, gRPC method names, SQL, raw metadata, or internal identity.

| Condition | HTTP | MCP behavior | Stable code |
|---|---:|---|---|
| malformed wire request | 400 | `isError` | `invalid_request` |
| JWT/token invalid/expired/revoked | 401 | `isError` | `authentication_failed` |
| missing scope | 403 | `isError` | `permission_denied` |
| unknown resource | 404 | `isError` | resource-specific |
| arguments fail schema | 422 | `isError` | `invalid_arguments` |
| Registry unavailable | 503 | `isError` | `catalog_unavailable` |
| provider has no endpoint/connection | 503 | `isError` | `provider_unavailable` |
| provider deadline exceeded | 504 | `isError` | `provider_timeout` |
| provider returns malformed JSON | 502 | `isError` | `provider_result_invalid` |
| retry budget exhausted | 503 | `isError` | `retry_exhausted` |
| conversation persistence failed | 500 | n/a | `conversation_persist_failed` |
| Agent Service unavailable | 503 | n/a | `agent_unavailable` |
| Agent run failed/interrupted | 409 | n/a | `agent_run_failed` |

Internal gRPC status is retained in logs/metrics only. Unknown provider messages are replaced by fixed safe messages.

## 12. UI Design

### 12.1 Information Architecture

```text
App shell
  Chat (/)
    conversation rail
    message timeline
    run status / tool activity
    composer
  Skills (/skills)
    catalog summary
    service groups
    skill detail inspector
    stale/cache and health status
```

No marketing hero, decorative dashboard, or nested card layout. This is a repeated-use operational surface: restrained colors, compact typography, clear active navigation, and stable dimensions for toolbars, counters, status chips, and the message composer.

### 12.2 Chat

- First authenticated view.
- Conversation rail supports create, search, and recent ordering.
- Timeline shows user messages, assistant text, tool start/finish summaries, failure/interruption state, and reconnect affordance.
- Streaming text does not shift controls or cause the composer to jump.
- Missing timestamps, stale data, or failed persistence are shown explicitly.
- A failed run shows its stable error code and request ID; it never becomes a blank successful answer.
- Mobile moves the conversation rail into a drawer while keeping the composer and latest message visible.

### 12.3 Skills

- Group by service/provider; show provider ID, display name, health, last check time.
- List Skill name, description, idempotency, required scopes, and authorization state.
- Detail inspector renders input/output schema in a readable, scrollable form.
- Stale catalog shows a persistent badge with `cached_at` in local timezone.
- No invoke UI is required for v1; the page is discovery and diagnosis.

### 12.4 Authentication Handoff

The host/client shell supplies the Maker JWT to the SPA at bootstrap. The SPA keeps it in memory and optional `sessionStorage`, never in URLs or local long-term storage. If no valid JWT is present, a compact session gate allows the host integration to hand off credentials; this is not a registration or password-login page.

Agent Tokens are never persisted by the browser; a one-time reveal modal, if implemented, clears state on close.

## 13. Configuration and Operations

Representative environment configuration:

```text
POLYFORGE_ENV=production
POLYFORGE_HTTP_ADDR=:8443
POLYFORGE_DATABASE_URL=postgres://...
POLYFORGE_MAKER_JWT_PUBLIC_KEY_PEM=-----BEGIN PUBLIC KEY-----...
POLYFORGE_MAKER_JWT_ISSUER=maker-cloud/user
POLYFORGE_REGISTRY_TARGET=dns:///registry:50051
POLYFORGE_AGENT_SERVICE_TARGET=dns:///agent-service:50051
POLYFORGE_PROVIDER_TARGETS=pm=dns:///pm-service:50051,cd=dns:///cd-service:50051
POLYFORGE_CATALOG_TTL=30s
POLYFORGE_CATALOG_STALE_MAX=5m
POLYFORGE_SKILL_TIMEOUT=60s
POLYFORGE_AGENT_SUBMIT_TIMEOUT=10s
POLYFORGE_ALLOWED_AGENT_SCOPES=skills.read,skills.write
POLYFORGE_MAX_MESSAGE_BYTES=1048576
POLYFORGE_WS_ORIGINS=https://polyforge.example.com
```

Production requirements:

- TLS terminates at Gateway or a trusted same-host proxy.
- Internal gRPC uses TLS and authenticated service identity.
- Public metrics bind only to an internal address.
- `Authorization`, cookies, payloads, SQL values, and secret-shaped strings are redacted.
- Graceful shutdown cancels accepts, closes streams, drains bounded work, and releases the pool.
- Startup schema validation compares embedded migration metadata with the database.

## 14. Verification Strategy

Unit tests:

- JWT algorithm/issuer/claims/signature matrix;
- Agent Token generation, one-time reveal, digest-only storage, expiry, revocation, and last-used throttling;
- scope canonicalization and Registry visibility;
- catalog validation/cache transitions;
- input/output JSON Schema validation;
- retry matrices for every gRPC status and idempotency value;
- account-isolated repositories and event sequence conflicts.

Contract tests:

- fake Registry happy path and malformed snapshots;
- fake Agent Service event stream and hard failures;
- fake generic provider for success, domain status, timeout, retry, and malformed JSON;
- streamable HTTP MCP with official or conformance client.

Integration tests:

- PostgreSQL transactions, restart recovery, and active run interruption;
- WebSocket replay, duplicate suppression, cancellation, and auth failure;
- direct REST/MCP calls resolving to the same provider input.

Browser tests:

- authenticated first screen is chat;
- send message, stream assistant events, fail provider, reconnect with `after_seq`;
- Skills view shows health and stale/cache timestamp;
- mobile layout keeps composer and message controls visible and non-overlapping.

Property targets:

- no plaintext Agent Token persists;
- authorization is exactly required scopes subset;
- stale catalog never authorizes a call;
- MCP name/schema equality;
- retries occur only for idempotent Skills;
- event replay has no loss or duplicate after `after_seq`;
- catalog registration remains unique and order-independent in the Registry contract.

## 15. Delivery Boundaries

The Gateway can be developed and verified against fakes while Registry, Agent Service, and providers are unavailable. A real integration claim requires running the actual contracts. If a dependency remains unavailable, the implementation report must say “fake-only” for that path and must not claim team-service, provider, or Agent Service success.
