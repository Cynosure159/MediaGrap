# MediaGrap

[English](README.md) | **简体中文**

MediaGrap 是一款面向 NAS 和家庭服务器的轻量、自托管**电影与电视剧元数据管理工具**。通过桌面浏览器或手机 PWA，你可以扫描本地媒体库、刮削匹配信息、检查音视频与附属文件，并管理 Kodi 兼容的 NFO 与海报图片。

它只负责整理元数据与附属文件，不做播放、下载或转码。

![MediaGrap 中文界面概览](docs/images/overview-zh.png)

## 核心功能

- **电影与剧集目录**：支持电影列表与「剧 → 季 → 集」层级浏览，自动识别已有 NFO 和本地图片。
- **元数据与图片管理**：支持 TMDb 刮削、手动编辑、电影字段锁定、可选 Fanart.tv 图片源，以及带缓存的 `ffprobe` 媒体检测。
- **安全的文件操作**：所有 NFO/图片写入和重命名都支持先预览再执行，提供后台任务队列与审计记录。
- **后台按季刮削写入**：支持在后台批量刮削整季电视剧并写入 NFO，可查看逐集结果、取消任务以及仅重试失败项。
- **自动化与集成**：支持定时扫描、HTTP/SOCKS5 代理、Webhook 通知和按来源授权的 MCP 自动化（涉及电影文件写入需在网页审批）。
- **单容器部署**：单个非 root Docker 容器，内嵌 Go 后端、Vue PWA（中英文、明暗/跟随系统主题）和 SQLite WAL 数据库。

> 项目仍在持续迭代，暂不提供自动备份恢复或跨文件全局回滚。详见[使用指南](docs/usage.md)与[路线图](docs/roadmap.md)。

## Docker 快速体验

> **首次启动提醒：** 新实例第一次打开时，谁先访问谁就能创建管理员账号。请先在受信任的局域网或本机完成初始化，再开放反代访问。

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
| `/config` | SQLite 数据库、设置、登录会话、任务与审计记录（敏感数据，注意备份与权限） |
| `/cache` | 临时缓存文件，可随时清理 |
| `/media` | 挂载的媒体库目录；设置中添加的来源路径必须位于 `MEDIAGRAP_MEDIA_ROOTS` 内 |

在浏览器打开 <http://127.0.0.1:8080> 创建管理员。如使用 HTTPS 反向代理，请开启 `MEDIAGRAP_SECURE_SESSION_COOKIE=true`。详见[部署与排错](docs/deployment.md)。

## 上手流程

1. 进入**设置 → 媒体来源**，添加容器内路径 `/media`（注意不是宿主机路径 `/srv/media`）。
2. 点击**扫描**建立索引。扫描只写数据库，不会改动媒体文件，也不会自动联网刮削。
3. 打开**电影**或**电视剧**，在概览、图片、演职员、NFO 原文和文件审计页查看信息。
   - 选中剧、季或单集，在**概览 → 编辑**中修改标题与简介。选择**仅保存到库**可保留磁盘原文，选择**预览写入**可核对这一份 NFO 后再确认。
4. 需要刮削时，在**设置 → 元数据提供商**填入 TMDb（及可选的 Fanart.tv）API Key。
   - **注意：** 在浏览器中选择 TMDb 匹配候选会立即更新元数据并写入 NFO（不是只读预览），只读评估时请勿点击确认匹配。
5. 手动写入 NFO/图片或批量重命名前先查看预览计划，确认后再执行，执行结果可在**任务**与**审计**中查看。

更多说明：[使用指南](docs/usage.md) · [Webhook 与 MCP](docs/integrations.md)。

## 备份与升级

1. 先停止容器——不要只复制运行中的 `mediagrap.db`，因为新写入的数据可能还在 SQLite WAL 文件里。
2. 备份整个 `runtime/config` 目录（如有 Webhook 主密钥文件一并备份），并单独备份媒体目录旁的 NFO/图片。
3. 拉取固定版本的新镜像后执行 `docker compose up -d`。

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
