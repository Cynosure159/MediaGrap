# MediaGrap

[English](README.md) | **简体中文**

MediaGrap 是一款面向 NAS 和家庭服务器的轻量、自托管**电影与电视剧元数据管理工具**。通过桌面浏览器或手机 PWA，你可以扫描本地媒体库、刮削匹配信息、检查音视频与附属文件，并管理 Kodi 兼容的 NFO 与海报图片。

它只负责整理元数据与附属文件，不做播放、下载或转码。

![MediaGrap 中文界面概览](docs/images/overview-zh.png)

## 核心功能

- **电影与剧集目录**：支持电影列表与「剧 → 季 → 集」层级浏览，自动识别已有 NFO 和本地图片。
- **元数据与图片管理**：支持 TMDb 刮削、手动编辑、电影字段锁定、可选 Fanart.tv 图片源，以及带缓存的 `ffprobe` 媒体检测。
- **电影版本比较**：按已确认的作品 ID 比较同片文件，分别保留路径、附属文件、技术信息、音轨和字幕，并保存家庭筛选。疑似重复只报告，不删除文件。
- **安全的文件操作**：手动写入 NFO、图片和重命名前可预览变更。刮削匹配前会显示立即写入的范围。
- **后台按季刮削写入**：支持在后台批量刮削整季电视剧并写入 NFO，可查看逐集结果、取消任务以及仅重试失败项。
- **自动化与集成**：支持定时扫描、HTTP/SOCKS5 代理、Webhook 通知和按来源授权的 MCP 自动化（涉及电影文件写入需在网页审批）。
- **批量写入前的恢复能力**：停服备份完整配置和独立媒体 sidecar，恢复预演核对来源/锁/任务，单个 NFO 展示差异并要求显式确认，预览后人工修改不会被覆盖。
- **单容器部署**：单个非 root Docker 容器，内嵌 Go 后端、Vue PWA（中英文、明暗/跟随系统主题）和 SQLite WAL 数据库。

> MediaGrap 的恢复操作均需明确预演和确认，不会静默覆盖预览后修改的 sidecar，也不会回滚无关文件。详见[使用指南](docs/usage.md)与[路线图](docs/roadmap.md)。

## Docker 快速体验

> **首次启动提醒：** 新实例会在 `/config/setup-token` 生成一次性初始化凭据。请从私有宿主机挂载目录读取并完成初始化，再开放反代访问。

### 1. 创建状态目录

容器默认以非 root 用户 **65532:65532** 运行，先准备专属的配置和缓存目录：

```sh
sudo install -d -m 0750 -o 65532 -g 65532 runtime/config runtime/cache
```

### 2. 使用 Docker Compose 启动

保存为 `compose.yaml`（默认以**只读**方式挂载 `/media`，方便安全体验）：

```yaml
services:
  mediagrap:
    image: cynosure159/mediagrap:latest
    container_name: mediagrap
    restart: unless-stopped
    ports:
      - "127.0.0.1:8080:8080"
    environment:
      MEDIAGRAP_CONFIG_DIR: /config
      MEDIAGRAP_CACHE_DIR: /cache
      MEDIAGRAP_MEDIA_ROOTS: /media
    volumes:
      - type: bind
        source: ./runtime/config
        target: /config
      - type: bind
        source: ./runtime/cache
        target: /cache
      - type: bind
        source: ${MEDIAGRAP_MEDIA_PATH:?请将 MEDIAGRAP_MEDIA_PATH 设为宿主机上已存在的媒体目录}
        target: /media
        read_only: true
        bind:
          create_host_path: false
    security_opt:
      - no-new-privileges:true
```

启动容器：

```sh
export MEDIAGRAP_MEDIA_PATH=/srv/media
docker compose up -d
```

生产环境建议固定具体版本标签（如 `cynosure159/mediagrap:1.0.0`）或镜像摘要。确认需要写入 NFO/图片或重命名时，先备份已有附属文件，将 `read_only: true` 改为 `read_only: false`，再执行 `docker compose up -d` 即可。

| 容器路径 | 用途 |
| --- | --- |
| `/config` | SQLite 数据库、设置、登录会话、任务、审计记录和一次性初始化凭据（敏感数据，注意备份与权限） |
| `/cache` | 临时缓存文件，可随时清理 |
| `/media` | 挂载的媒体库目录；设置中添加的来源路径必须位于 `MEDIAGRAP_MEDIA_ROOTS` 内 |

在浏览器打开 <http://127.0.0.1:8080>，填入 `runtime/config/setup-token` 中的一次性凭据并创建管理员。如使用 HTTPS 反向代理，请开启 `MEDIAGRAP_SECURE_SESSION_COOKIE=true`。详见[部署与排错](docs/deployment.md)。

初始化后可在**设置 → 管理员账户**修改登录密码。修改时需要输入当前密码，其他已登录会话会被撤销。

## 上手流程

1. 进入**设置 → 媒体来源**，添加容器内路径 `/media`（注意不是宿主机路径 `/srv/media`）。为来源设置自定义名称，并独立选择「混合」「电影」或「剧集」识别偏好。剧集来源会把 `Season 01/01.mkv` 作为候选交给你确认，混合来源不会把数字片名强制识别为剧集。
2. 点击**扫描**建立索引。扫描只写数据库，不会改动媒体文件，也不会自动联网刮削。
3. 打开**电影**或**电视剧**，在概览、图片、演职员、NFO 原文和文件审计页查看信息。
   - 电影和剧集都可在**预览写入**中对照磁盘原文、拟写内容和差异。取消会保留草稿。结果会分开显示库已保存、文件已写和目录索引状态。库已保存但文件写入失败时，可对失败文件选择**仅重试写入**；文件已写但索引待更新时，可选择**仅重试索引**。
   - 选中剧、季或单集，在**概览 → 编辑**中修改标题与简介。选择**仅保存到库**可保留磁盘原文，选择**预览写入**可核对这一份 NFO 后再确认。
4. 需要刮削时，在**设置 → 元数据提供商**填入 TMDb（及可选的 Fanart.tv）API Key。
   - **注意：** 选择 TMDb 候选或使用**自动刮削并覆盖**命中唯一匹配时，校验通过后会立即保存到库并写入所示范围的 NFO。请先备份附属文件。
5. 手动写入 NFO/图片或批量重命名前先查看预览计划，确认后再执行，执行结果可在**任务**与**审计**中查看。

更多说明：[使用指南](docs/usage.md) · [Webhook 与 MCP](docs/integrations.md)。

## 备份与升级

1. 先停止容器——不要只复制运行中的 `mediagrap.db`，因为新写入的数据可能还在 SQLite WAL 文件里。
2. 使用 `mediagrap backup` 备份整个 `/config` 和另挂的 Webhook 主密钥，使用 `mediagrap sidecar backup` 单独备份媒体旁的 NFO/图片。两个归档都会记录对应镜像构建版本。
3. 先用 `mediagrap restore`（不带 `--apply`）在临时目录预演，核对来源、锁、任务和逐项范围。检查单个 NFO 的差异后，仅在同一预演范围使用 `--apply --confirm`。预演后的人工作动会使恢复失败，不会被覆盖。
4. 拉取固定版本的新镜像后执行 `docker compose up -d`。

完整步骤见[备份与升级](docs/deployment.md#backup-and-upgrade)。

## 本地开发

需要 Go 1.26+、Node 24.15+、npm 11+ 和 Make：

```sh
npm --prefix web ci
go mod download
MEDIAGRAP_LISTEN=127.0.0.1:8080 npm run dev
```

相关文档：[开发指南](docs/development.md) · [架构与 UI 规范](docs/architecture.md) · [安全说明](docs/security.md)。

## 许可证与对应源码

本项目采用 [AGPL-3.0-only](LICENSE) 许可证，第三方组件保留各自开源协议（见[法律声明](docs/legal/README.md)）。

正式发行镜像内置了 `/source` 路由和页面中的**下载源码**入口，直接指向 [GitHub Releases](https://github.com/Cynosure159/MediaGrap/releases) 上对应版本和架构的完整源码包。构建与发版流程见[源码与发行说明](docs/distribution.md)。
