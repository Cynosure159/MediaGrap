# Deployment and operations

[English Quickstart](../README.md#quick-start-docker) · [中文快速部署](../README-zh.md#docker-快速体验) · [Usage](usage.md) · [Distribution](distribution.md)

## Container and permissions

MediaGrap ships as a single non-root `scratch` container (`linux/amd64` and `linux/arm64`) containing the Go server, embedded Vue PWA, CA certificates, and a static `ffprobe` binary. There is no shell, Node runtime, or build toolchain inside the image.

| Container path | Access & purpose |
| --- | --- |
| `/config` | Read/write. Stores SQLite (`mediagrap.db`), settings, sessions, jobs, audit logs, and the first-admin `setup-token`. Keep private and back up. |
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

On a fresh instance MediaGrap creates `/config/setup-token` with mode `0600` before serving HTTP. The setup page requires this one-time credential and consumes the file after the first administrator is created. Read it from the host bind mount (for example, `sudo cat runtime/config/setup-token`) on a trusted local connection, then remove any copied value from shell history or notes. Keep the brand-new instance on a private/local network until setup is finished.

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
| `MEDIAGRAP_PUBLIC_URL` | — | Optional public base URL used in library summary links |
| `MEDIAGRAP_JELLYFIN_ENABLED` | — | `false`; enable targeted Jellyfin refresh when set to `true` |
| `MEDIAGRAP_JELLYFIN_URL` | — | Empty; Jellyfin HTTP(S) base URL when the integration is enabled |
| `MEDIAGRAP_JELLYFIN_API_KEY` | — | Empty; Jellyfin API key fallback (prefer the Settings UI for saved configuration) |

Webhook and MCP env vars are documented in [Integrations](integrations.md#configuration).

## Backup and upgrade

Database migrations run automatically at startup. The `backup`, `restore`, and `sidecar` commands below run offline, so stop the application before copying SQLite state. A config archive includes every regular file under `/config`, including a consistent snapshot of `mediagrap.db`, `-wal`, `-shm`, sessions, settings, jobs, audit history, and the image version/commit that created the archive. The source database and its WAL/SHM files remain in place. A separately mounted Webhook key is stored as a distinct archive entry and must be restored to its mounted target. `/cache` is disposable and is not included.

Stop the service and create a config archive with the same pinned image that is running:

```sh
docker compose stop mediagrap
mkdir -p backups
docker run --rm --user 65532:65532 \
  -v "$PWD/runtime/config:/config:ro" \
  -v "$PWD/backups:/backups" \
  -v "$PWD/runtime/webhook.key:/webhook.key:ro" \
  cynosure159/mediagrap:1.3.2 \
  backup --config-dir /config --webhook-key /webhook.key \
  --output /backups/mediagrap-config-1.3.2.tar.gz
```

Keep the media mount separate. This command archives only NFO and artwork sidecars and never includes video files:

```sh
docker run --rm --user 65532:65532 \
  -v /srv/media:/media:ro -v "$PWD/backups:/backups" \
  cynosure159/mediagrap:1.3.2 \
  sidecar backup --media-root /media --output /backups/media-sidecars.tar.gz
```

Before changing a config directory, run a restore preview against a temporary directory. The preview reports the archive source, image metadata, source count, locked-media count, job counts by state, and every file action. It stores the reviewed file snapshots in a mode `0600` plan file under the target directory, so the archive mount can stay read-only. No target is changed during this command:

```sh
mkdir -p /tmp/mediagrap-restore-config
docker run --rm --user 65532:65532 \
  -v /tmp/mediagrap-restore-config:/config \
  -v "$PWD/backups:/backups:ro" \
  -v "$PWD/runtime/webhook.key:/webhook.key" \
  cynosure159/mediagrap:1.3.2 \
  restore --archive /backups/mediagrap-config-1.3.2.tar.gz \
  --config-dir /config --webhook-key /webhook.key
```

After checking that range, apply the same command with the explicit confirmation flag. The command reuses the stored preview plan, preserves replaced files under `.mediagrap-restore-backup-*`, and aborts if a target or archive changed after preview. Running `--apply` without a matching preview requires a new preview:

```sh
docker run --rm --user 65532:65532 \
  -v /tmp/mediagrap-restore-config:/config \
  -v "$PWD/backups:/backups:ro" \
  -v "$PWD/runtime/webhook.key:/webhook.key" \
  cynosure159/mediagrap:1.3.2 \
  restore --archive /backups/mediagrap-config-1.3.2.tar.gz \
  --config-dir /config --webhook-key /webhook.key --apply --confirm
```

For one NFO, preview the textual diff and apply only after inspecting it. `--file` accepts one path relative to the media root. The preview plan is stored under the media root, and a later manual edit causes apply to fail instead of overwriting that edit. Every replaced sidecar is copied to `.mediagrap-sidecar-backup-*` first, one entry at a time. The optional `--config-dir` points to the application database used for the restore audit and defaults to `MEDIAGRAP_CONFIG_DIR`:

```sh
docker run --rm --user 65532:65532 \
  -v /srv/media:/media \
  -v "$PWD/runtime/config:/config" \
  -v "$PWD/backups:/backups:ro" \
  cynosure159/mediagrap:1.3.2 \
  sidecar restore --archive /backups/media-sidecars.tar.gz \
  --media-root /media --config-dir /config --file 'Movies/Example/Example.nfo'

# Re-run the same preview command, then add explicit confirmation:
docker run --rm --user 65532:65532 \
  -v /srv/media:/media \
  -v "$PWD/runtime/config:/config" \
  -v "$PWD/backups:/backups:ro" \
  cynosure159/mediagrap:1.3.2 \
  sidecar restore --archive /backups/media-sidecars.tar.gz \
  --media-root /media --config-dir /config \
  --file 'Movies/Example/Example.nfo' --apply --confirm
```

For an upgrade, record the old image tag or digest, create both archives, pull the new pinned image, and start it with the same mounts. To restore an instance, stop it, run the config preview against a temporary config directory, apply the reviewed archive to the mounted `/config`, restore the Webhook key to its separately mounted path, and start the image version recorded in the manifest. Verify `/readyz`, the source mounts, locked fields, and persisted jobs before scanning. Never scan an accidentally empty mountpoint.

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
