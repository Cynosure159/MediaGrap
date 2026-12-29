# Security

[Deployment Hardening](deployment.md#first-setup-and-tls) · [Integrations](integrations.md) · [Development](development.md)

## Known limitations

- **First-admin setup**: A fresh instance creates a mode `0600` one-time credential under `/config/setup-token` and requires it for the first administrator. Keep the credential and config mount private during setup.
- **Single-admin model**: MediaGrap has one administrator account without multi-user roles or tenant isolation.
- **Sensitive config at rest**: Provider API keys and proxy credentials are stored in SQLite (omitted from API reads and logs, but not encrypted at rest). Keep `/config` private. Webhook signing secrets use a separate master key file, and MCP tokens are stored hashed.

## Deployment checklist

- **Use HTTPS in production**: Put MediaGrap behind a trusted HTTPS reverse proxy, restrict direct backend access, and set `MEDIAGRAP_SECURE_SESSION_COOKIE=true`.
- **Start read-only**: Mount `/media` read-only while evaluating. Run as non-root (`65532:65532`) and grant only the permissions needed.
- **Protect secrets and backups**: Keep `/config`, the one-time setup credential, `.env` files, backup archives, and Webhook key files out of Git, Docker build contexts, logs, and screenshots. Treat archives as sensitive because they contain sessions, provider settings, jobs, and audit history.
- **Keep `/source` accessible**: Official builds expose `/source` (unauthenticated 307 redirect to the exact GitHub Release source archive) to satisfy AGPLv3. `/healthz` and `/readyz` are also unauthenticated for monitoring; restrict probes at your proxy if needed without blocking `/source`.
- **Restrict Webhook & MCP**: Configure explicit Webhook host/CIDR allowlists for private targets. MCP requires source-scoped Bearer tokens, explicit `MEDIAGRAP_MCP_ORIGINS` for browser requests, and browser approval before any movie file write.
- **Check mounts before scanning**: Scanning an accidentally unmounted empty directory marks indexed items as missing. Back up sidecars before writes or upgrades.

## Security-critical boundaries

When changing code, maintain regression tests for:
- Path traversal, symlink/root escapes, and concurrent file writes.
- SSRF, redirect handling, and DNS rebinding (providers and Webhooks).
- Bounded input limits (XML/NFO, image downloads, `ffprobe` output).
- Session/CSRF protection, token revocation/source scoping, and secret redaction in logs.
- Job cancellation, crash recovery, and partial publication states (never blindly replay ambiguous `needs_review` records).

## Reporting a vulnerability

**Do not open a public GitHub issue for security vulnerabilities**, and never post real credentials, cookies, database dumps, or private media paths.

If the hosting repository has GitHub Private Vulnerability Reporting enabled, submit your report there. Otherwise, open a brief non-sensitive note asking the maintainer for a private contact channel before sharing details.

Include the version/commit or image digest, impact summary, deployment assumptions, and a minimal reproduction using synthetic files. For normal non-security bugs, follow [Development](development.md#proposing-a-change).
