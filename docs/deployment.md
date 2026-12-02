# Deployment and operations

[English Quickstart](../README.md#quick-start-docker) · [中文快速部署](../README-zh.md#docker-快速体验) · [Usage](usage.md) · [Distribution](distribution.md)

## Container and permissions

MediaGrap ships as a single non-root `scratch` container (`linux/amd64` and `linux/arm64`) containing the Go server, embedded Vue PWA, CA certificates, and a static `ffprobe` binary. There is no shell, Node runtime, or build toolchain inside the image.

| Container path | Access & purpose |
| --- | --- |
| `/config` | Read/write. Stores SQLite (`mediagrap.db`), settings, sessions, jobs, and audit logs. Keep private and back up. |
| `/cache` | Read/write. Disposable cache and temp files. |
| `/media/...` | Mounted media library. Start read-only; switch to read/write when ready to write NFOs, artwork, or renames. |

The container runs as UID/GID **65532:65532** (no `PUID`/`PGID` entrypoint). Create dedicated host directories before starting:

```sh
sudo install -d -m 0750 -o 65532 -g 65532 runtime/config runtime/cache
```

- Do not run the container as `root`, use `chmod 777`, or recursively `chown` your media library. Use host groups/ACLs so UID 65532 can read/traverse media (and write only where intended).
- Mounting a folder only makes it visible to the container. You still add the container path (e.g. `/media`) in **Settings → Library Sources**. Every source path must stay inside `MEDIAGRAP_MEDIA_ROOTS` (default `/media`).
- Removing a source in Settings deletes only its database index—never your media files.
- The repository's root [compose.yaml](../compose.yaml) is for local source builds (`MEDIAGRAP_BUILD_CONTEXT`). For normal deployments, use the Compose snippet in the README with a pinned version tag or digest.

## First setup and TLS

**Important:** The first person to visit a fresh instance can create the administrator account. Keep a brand-new instance on a private/local network (or SSH tunnel) until setup is finished.

For non-local access, run MediaGrap behind an HTTPS reverse proxy:
- Set `MEDIAGRAP_SECURE_SESSION_COOKIE=true` (or `--secure-session-cookie=true`) when clients reach the proxy over HTTPS. Do **not** enable it for plain HTTP, or browser login won't stick. (`X-Forwarded-Proto` is not auto-trusted.)
- Proxy the origin root, including `/api`, SSE streams (disable proxy buffering), `/mcp` (if used—preserve `Authorization`, `Origin`, and `MCP-Protocol-Version` headers), and `/source`.
- Keep `/source` publicly reachable for distributed/modified deployments; it returns a 307 redirect to the matching GitHub Release source archive.

## Startup configuration

CLI flags override environment variables. Restart the container after changing startup config. (Provider keys and proxy settings saved in the Settings UI override their env fallbacks; see [Usage](usage.md#provider-and-interface-settings).)

| Environment | Flag | Default / meaning |
| --- | --- | --- |
| `MEDIAGRAP_CONFIG_DIR` | `--config-dir` | `/config` |
| `MEDIAGRAP_CACHE_DIR` | `--cache-dir` | `/cache` |
| `MEDIAGRAP_LISTEN` | `--listen` | `:8080` |
| `MEDIAGRAP_LOG_FORMAT` | `--log-format` | `json` (`text` also supported) |
| `MEDIAGRAP_LOG_LEVEL` | `--log-level` | `info` (`debug`, `warn`, `error`) |
| `MEDIAGRAP_SECURE_SESSION_COOKIE` | `--secure-session-cookie` | `false` |
| `MEDIAGRAP_MEDIA_ROOTS` | — | `/media` (comma-separated allowed roots) |
| `MEDIAGRAP_FFPROBE_PATH` | — | `/usr/bin/ffprobe` in Docker, `ffprobe` natively (`off`/`disabled` turns probing off) |

Webhook and MCP env vars are documented in [Integrations](integrations.md#configuration).

## Backup and upgrade

Database migrations run automatically at startup, and there is no built-in backup or downgrade command. Before upgrading:

1. Stop MediaGrap so active jobs and writes finish cleanly.
2. Back up the **entire `/config` directory** (including `mediagrap.db`, `-wal`, and `-shm` files—never copy a live `.db` file alone), plus any separately mounted Webhook master key.
3. Back up media-side NFO/artwork separately if you plan to run bulk writes or renames. (`/cache` does not need backup.)
4. Note your current image digest, pull the new pinned image, and start the container with the same mounts.
5. Verify `/readyz` and confirm your media mounts are present before running a scan (scanning an accidentally empty mountpoint marks indexed items as missing).

To restore: stop the container, replace `/config` (and the Webhook key) from backup, and start the matching previous image.

## Health and troubleshooting

```sh
curl --max-time 3 http://127.0.0.1:8080/healthz
curl --max-time 3 http://127.0.0.1:8080/readyz
docker logs --tail 100 mediagrap
```

- `/healthz`: Lightweight HTTP liveness check (no DB query).
- `/readyz`: Runs `SELECT 1` on the shared 4-connection SQLite pool (2s timeout) and returns `200`/`503` with safe pool counters.
- Container healthcheck runs `/mediagrap healthcheck` (3s local HTTP probe against `/readyz`).

| Symptom | What to check |
| --- | --- |
| Cannot create config/database | `/config` and `/cache` exist and are writable by UID/GID 65532; check host ACLs/SELinux/disk space. |
| Source rejected or empty | Host mount exists, Settings uses the container path inside `MEDIAGRAP_MEDIA_ROOTS`, and UID 65532 has read/traverse access. |
| Login doesn't persist | `MEDIAGRAP_SECURE_SESSION_COOKIE=true` on plain HTTP, or reverse-proxy cookie/origin mismatch. |
| Provider test fails | API key, language, `MEDIAGRAP_OUTBOUND_PROXY`/`NO_PROXY`, and container outbound network. |
| `/source` returns 503 | Development binary without a baked release locator; official Docker builds include it. |
| Liveness OK, readiness fails | SQLite pool saturation (`inUse=4`, growing `waitCount`) or storage I/O stall; inspect logs before restarting. |
