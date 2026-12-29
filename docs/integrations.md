# Webhooks 与 MCP 集成说明

[部署指南](deployment.md) · [使用指南](usage.md) · [安全说明](security.md)

Webhook 与 MCP 共用单进程 Go 服务与 SQLite 数据库。Webhook 使用独立的持久投递队列（2 个并发投递 Worker），不会阻塞媒体扫描或刮削任务。

## Configuration

### MCP

MCP 入口为 `/mcp`，无有效 Token 时拒绝访问。在**设置 → 外部集成**创建 API Token，并按需指定允许访问的媒体来源、权限与有效期。Token 明文只展示一次，丢失后请新建并撤销旧 Token。

### Webhook 主密钥

Webhook 的签名 Secret 加密存储，需要提供一个 32 字节（64 位十六进制）的主密钥文件，权限为 `0600`：

```sh
umask 077
openssl rand -hex 32 > webhook.key
sudo chown 65532:65532 webhook.key
```

将该文件只读挂载进容器（例如 `/config/webhook.key`），并设置 `MEDIAGRAP_WEBHOOK_KEY_FILE=/config/webhook.key`。停服后使用 `mediagrap backup --webhook-key /config/webhook.key` 会把它作为独立 archive entry 与完整 `/config` 一起保存，恢复时在 `restore` 预演和应用命令中再次指定目标路径。**备份时务必同时保存数据库与该密钥文件**；丢失主密钥后无法解密已有 Webhook 的签名 Secret。未配置主密钥时仅禁用 Webhook 投递，不影响其他功能。

### 环境变量

| 环境变量 | 默认值 / 说明 |
| --- | --- |
| `MEDIAGRAP_WEBHOOK_KEY_FILE` | 未设置；未配置时不启动 Webhook 投递 |
| `MEDIAGRAP_WEBHOOK_PAUSED` | `false`；设为 `true` 暂停投递并保留队列（重启生效） |
| `MEDIAGRAP_WEBHOOK_ALLOW_HTTP` | `false`；设为 `true` 才允许白名单中的明文 HTTP 目标 |
| `MEDIAGRAP_WEBHOOK_ALLOWED_TARGETS` | 空；逗号分隔的精确 `host:port`（如 `nas.example:8081`） |
| `MEDIAGRAP_WEBHOOK_ALLOWED_CIDRS` | 空；允许的私网 CIDR（需与目标白名单同时匹配） |
| `MEDIAGRAP_PUBLIC_URL` | 空；用于将 `library.summary` 事件中的 `/jobs`、媒体详情和缺失剧集链接转换为绝对 URL |
| `MEDIAGRAP_JELLYFIN_ENABLED` | `false`；启动时启用 Jellyfin 定向刷新 |
| `MEDIAGRAP_JELLYFIN_URL` | 空；Jellyfin HTTP(S) 地址。也可在设置页保存 |
| `MEDIAGRAP_JELLYFIN_API_KEY` | 空；Jellyfin API Key。也可在设置页保存 |
| `MEDIAGRAP_MCP_ORIGINS` | 空；带 `Origin` 头时默认拒绝，填逗号分隔的受信 Origin |
| `MEDIAGRAP_INTEGRATION_BACKLOG_LIMIT` | `100000`（最小 100）；待分发/待投递积压达上限时拒绝新任务 |

公网 HTTPS 目标默认允许；私网目标必须同时配置 `ALLOWED_TARGETS` 与 `ALLOWED_CIDRS`。Loopback、link-local 与云元数据地址始终禁止。Webhook 不走 Provider 代理、不跟随重定向，且在发送前重解析并校验 DNS。

## Webhook

设置页支持新增/编辑/暂停/删除 Webhook、触发测试、轮换 Secret、查看最近 100 条投递记录及手动重试失败项。

- **已支持事件**：
  - `job.succeeded`、`job.failed`：后台任务成功或最终失败。
  - `write_plan.applied`、`artwork_plan.applied`、`rename_plan.applied`：自动化文件计划全部成功应用（`partial` / `needs_review` 不会触发，需在表单显式勾选）。
  - `webhook.test`：管理员手动触发的测试事件。
- **签名验证**：
  ```text
  HMAC-SHA256(secret UTF-8 字节, timestamp + "." + raw_body)
  X-MediaGrap-Signature: sha256=<十六进制签名>
  ```
  请求头包含 `X-MediaGrap-Event`、`X-MediaGrap-Event-ID`、`X-MediaGrap-Delivery-ID`、`X-MediaGrap-Timestamp`、`X-MediaGrap-Key-ID`。接收端应校验时间窗口、使用常量时间比对，并用 `event ID` 做幂等去重。
- **重试与保留**：首次发送 + 最多 5 次退避重试（网络错误 / 408 / 429 / 5xx）；支持 `Retry-After`（最长 24 小时）。成功/取消记录保留 7 天，失败（dead）记录保留 30 天。

## Jellyfin 定向刷新

在**设置 → 外部集成**填写 Jellyfin 地址和 API Key，并显式启用开关。配置保存后，NFO、电影或剧集图片、重命名、整季写入以及已批准的自动化写入，在本地文件操作成功或已明确记录发布后向 `/Library/Media/Updated` 发送受影响的媒体文件或剧集目录。尚未发布的意图、发布前失败和 `interrupted_intent` 不会触发刷新；已记录为已发布、发布结果不确定（包括 `result_commit_failed`）或 `unresolved_intent` 的目标会触发刷新，便于远端重新索引可能已经写入的文件。一次请求会合并重复路径，网络错误、408、429 和 5xx 最多重试 3 次。

刷新失败只记录为集成告警，不会重放、撤销或覆盖已经成功的本地文件写入。MediaGrap 不通过 Jellyfin 浏览片库或播放，家庭成员继续使用已有的 Jellyfin 客户端。

## MCP 客户端

使用 Streamable HTTP 传输（协议版本 `2025-11-25`），连接配置如下：

```text
URL: https://你的服务地址/mcp
Authorization: Bearer <API Token>
```

- 限流：每 Token 每分钟 60 次请求，全局并发 4；请求上限 64 KiB，响应上限 256 KiB，超时 10 秒。
- 列表接口支持 `afterId` / `nextAfterId` 分页（默认 25，最大 100）；调用审计保留 7 天。
- 每个 Token 同时最多允许 1 个排队或运行中的自动化任务；`idempotencyKey`（8–128 字符）保证重复调用幂等。

### 工具与权限

| 工具 | 所需权限 | 说明 |
| --- | --- | --- |
| `list_media`、`get_media` | `media:read` | 查询授权来源内的媒体记录 |
| `list_jobs`、`get_job`、`get_job_result` | `jobs:read` | 查询任务状态及当前 Token 创建的任务结果 |
| `list_artwork_candidates` | `metadata:read` | 读取已缓存的电影图片候选（最多 100 条） |
| `scan_source` | `jobs:write` | 触发增量扫描（仅更新索引） |
| `search_media_candidates`、`scrape_media_candidates` | `jobs:write metadata:write` | 搜索电影匹配候选并写入任务结果（不自动应用） |
| `scrape_artwork_candidates`、`scrape_tv_artwork_candidates` | `jobs:write metadata:write` | 刷新电影或 TV 图片候选 |
| `scrape_tv_season`、`scrape_tv_episode` | `jobs:write metadata:write` | 更新已匹配 TV 剧集数据库元数据（不写 NFO） |
| `cancel_job`、`retry_job` | `jobs:write` | 取消或重试当前 Token 创建的非文件任务 |
| `preview_write_plan`、`preview_artwork_plan`、`preview_rename_plan`、`get_plan` | `plans:preview media:read` | 生成/查看电影文件变更计划 |
| `apply_write_plan`、`apply_artwork_plan`、`apply_rename_plan` | `plans:apply` | 执行已通过网页审批的电影文件计划 |

## File plans and approval

自动化文件写入目前仅开放**电影**（单次计划最多 100 项操作、序列化上限 96 KiB）：

1. **预览（preview）**：MCP 客户端生成计划，返回 `planId`、`version: 1`、`digest`、相对路径变更明细及审批链接 `/settings?approval=...`。预览不会改动磁盘文件。
2. **人工审批**：管理员在**设置 → 文件审批**核对操作内容后点击批准。审批绑定 Token、摘要与管理员，审批有效 5 分钟，计划有效 24 小时。
3. **执行（apply）**：客户端携 `planId`、`version`、`digest`、`idempotencyKey` 调用 apply，原子消费审批并入队执行。
4. **安全与恢复**：执行前复核根目录边界、元数据摘要、文件指纹和冲突；通过 `os.Root` 限制目录并拒绝符号链接；同设备使用不覆盖的 link/unlink，跨设备先复制并校验哈希后再删源文件。异常中断后启动时核对已发布状态，无法确认的标记为 `needs_review` 供人工核对，不会盲目重放。
