# MediaGrap

**English** | [简体中文](README-zh.md)

MediaGrap is a lightweight, self-hosted **movie and TV metadata manager** for NAS devices and home servers. Scan your mounted library, match metadata, inspect media files, and manage Kodi-compatible NFO files and artwork from a desktop browser or mobile PWA.

It manages metadata and sidecar files only—it is not a media player, downloader, or transcoder.

![MediaGrap English interface overview](docs/images/overview-en.png)

## Key features

- **Movie & TV catalogs**: Browse movies and `Show → Season → Episode` trees, with automatic discovery of existing NFO files and local artwork.
- **Metadata & artwork**: TMDb matching, manual editing, persisted movie field locks, optional Fanart.tv artwork, and cached `ffprobe` media inspection.
- **Movie versions**: Compare confirmed same-work movie files with independent paths, sidecars, technical details, tracks, and saved family filters. Possible duplicates are reported without deleting files.
- **Safe file operations**: Previewable NFO/artwork write plans, movie/TV rename templates with dry-run previews, persisted jobs, and an audit log.
- **Background TV season scraping**: Scrape and write a full season's NFOs in the background with per-target status, cancellation, and failed-only retry.
- **Automation & integrations**: Scheduled scans, outbound HTTP/SOCKS5 proxy, Webhooks, and source-scoped MCP automation (movie file writes require browser approval).
- **Recovery before batch writes**: Offline config and sidecar backups, restore previews with source/lock/job checks, single-NFO diffs, and explicit change-safe confirmation.
- **Single-container deployment**: One non-root Docker container with a Go server, embedded Vue PWA (English/Chinese, dark/light/system themes), and SQLite WAL.

> MediaGrap keeps recovery explicit. It does not silently roll back unrelated files or replace a sidecar changed after a restore preview. See [Usage](docs/usage.md) and the [Roadmap](docs/roadmap.md).

## Quick start (Docker)

> **First-run note:** A fresh instance creates a one-time credential at `/config/setup-token`; read it from the private host bind mount and finish setup before exposing the app behind a reverse proxy.

### 1. Create state directories

The container runs as non-root UID/GID **65532:65532**. Create dedicated directories for config and cache:

```sh
sudo install -d -m 0750 -o 65532 -g 65532 runtime/config runtime/cache
```

### 2. Start with Docker Compose

Save as `compose.yaml` (starts with `/media` **read-only** so you can explore safely):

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
        source: ${MEDIAGRAP_MEDIA_PATH:?Set MEDIAGRAP_MEDIA_PATH to your host media directory}
        target: /media
        read_only: true
        bind:
          create_host_path: false
    security_opt:
      - no-new-privileges:true
```

Start the container:

```sh
export MEDIAGRAP_MEDIA_PATH=/srv/media
docker compose up -d
```

For production, pin a specific version tag (e.g. `cynosure159/mediagrap:1.0.0`) or image digest. When you are ready to write NFO/artwork or rename files, back up your sidecars, change `read_only: true` to `read_only: false`, and run `docker compose up -d`.

| Container path | Purpose |
| --- | --- |
| `/config` | SQLite database, settings, sessions, jobs, audit history, and the one-time setup credential (keep private & back up) |
| `/cache` | Disposable cache and temporary files |
| `/media` | Mounted media library; source paths added in Settings must stay inside `MEDIAGRAP_MEDIA_ROOTS` |

Open <http://127.0.0.1:8080>, enter the one-time credential from `runtime/config/setup-token`, and create your admin account. If you deploy behind an HTTPS reverse proxy, set `MEDIAGRAP_SECURE_SESSION_COOKIE=true`. See [Deployment & Troubleshooting](docs/deployment.md).

After setup, change the administrator password from **Settings → Administrator Account**. The current password is required, and changing it revokes other active sessions.

## First library workflow

1. Go to **Settings → Library Sources** and add the container path `/media` (not the host path `/srv/media`). Set a custom source name and choose `Mixed`, `Movies`, or `TV shows`. TV sources surface numeric `Season 01/01.mkv` files for explicit season confirmation. Mixed sources keep numeric movie names out of TV classification.
2. Click **Scan** to index your library. Scans only update the database—they never modify files or call external scrapers.
3. Browse **Movies** or **TV shows** to inspect Overview, Artwork, Cast, NFO Raw, and File Audit.
   - For a movie or TV edit, open **Preview write** to compare **On disk**, **Proposed**, and **Changes**. Cancel keeps your draft. Results separate the library save, file write, and catalog-index refresh. If the library save succeeds and a file fails, use **Retry file only** on that file; if the file is already written and only indexing is pending, use **Retry index only**.
   - For a TV show, season or episode, use **Overview → Edit** to change its title and plot. Choose **Save to library only** or **Preview write** to review one NFO before confirming.
4. Add your TMDb (and optional Fanart.tv) API key in **Settings → Metadata Providers** when ready to scrape.
   - **Heads up:** Selecting a TMDb candidate or using **Auto-scrape and replace** with a unique match immediately saves the metadata and writes the indicated NFO files after validation. Back up sidecars first.
5. For manual NFO/artwork writes and file renames, review the preview plan before confirming, and check **Jobs** / **Audit** afterward.

More details: [Usage Guide](docs/usage.md) · [Webhooks & MCP](docs/integrations.md).

## Backup and upgrade

1. Stop the container first—never copy a live `mediagrap.db` alone, because recent writes may still be in SQLite WAL files.
2. Run `mediagrap backup` for the entire `/config` tree and the separately mounted Webhook key. Run `mediagrap sidecar backup` for media NFO/artwork. Both archives record the image build.
3. Run `mediagrap restore` without `--apply` against a temporary directory and review source, lock, job, and per-file results. Apply only with `--apply --confirm`; sidecar restores show a single-NFO diff and refuse later edits.
4. Pull the new pinned image and run `docker compose up -d`.

Full steps: [Backup and Upgrade](docs/deployment.md#backup-and-upgrade).

## Development

Requires Go 1.26+, Node 24.15+, npm 11+, and Make:

```sh
npm --prefix web ci
go mod download
MEDIAGRAP_LISTEN=127.0.0.1:8080 npm run dev
```

Guides: [Development](docs/development.md) · [Architecture & UI](docs/architecture.md) · [Security](docs/security.md).

## License and source

Licensed under [AGPL-3.0-only](LICENSE). Third-party components keep their own licenses ([notices](docs/legal/README.md)).

Official builds link `/source` and the in-app **Download source** link directly to the matching version/architecture source archive on [GitHub Releases](https://github.com/Cynosure159/MediaGrap/releases). See [Distribution & Releases](docs/distribution.md) for build and release instructions.
