# Roadmap

[Usage](usage.md) · [Architecture](architecture.md) · [Distribution](distribution.md#release-acceptance)

Product priorities: **Data safety → Low resource use → Smooth desktop & mobile UX → Extensibility & observability → Feature breadth**.

## Shipped today

- Movie and `Show → Season → Episode` library scanning (incremental & full) with local NFO/artwork discovery.
- TMDb matching, manual editing, persisted movie field locks, Fanart.tv artwork, and cached `ffprobe` inspection.
- Show, season and episode title and plot edits with library-only saves and single-file NFO preview and confirmation. Existing Kodi entries retain unrelated XML.
- Movie and TV NFO comparisons, stale preview detection and individual file retries after a library save.
- Previewable artwork writes and movie/TV rename templates with optional affixes. Rename previews show subtitle suffixes, multi-episode ranges and files carried by folder moves. Background jobs report per-path results.
- Background TV season scrape-and-write jobs with per-target status, cancellation, and failed-only retry.
- Read-only TV candidate comparison, persisted TV field locks, and missing-only batch NFO/artwork fill with preview conflicts, selected enqueue, cancellation, failed-only retry, and review links.
- Persisted job queue with SSE updates, scheduled scans, outbound proxies, Webhooks, and source-scoped MCP automation with browser approval for movie file plans.
- Offline config backups and restore previews include SQLite WAL state, the separately mounted Webhook key, source/lock/job verification, and the recorded image build. Sidecar archives keep NFO/artwork separate and require an inspected, explicit per-file restore confirmation.
- Fresh instances require a mode `0600` one-time setup credential before the first administrator can be created.
- Library summary Webhook events with deep links for changed scans, aired missing episodes, and scoped review results. Optional Jellyfin integration performs bounded, targeted refreshes after successful local writes or recorded partial publications and can be disabled from Settings.
- Scan result review queue with clickable added/restored/missing totals, durable per-item reasons and statuses, source/change filters, and next-item navigation.
- Bilingual UI (English/Chinese), dark/light/system themes, responsive PWA, non-root single Docker image, and AGPL-3.0-only source delivery.

## Highest priority

- **Broader filesystem recovery**: Validate failure/recovery behavior on real NAS mounts (NFS/SMB) and narrow the gap between browser file moves and the automation engine's hash-verified recovery.
- **Security & release hygiene**: Set up a dedicated private vulnerability reporting channel and formalize supported-release policies.

## Next workflow improvements

- **TV missing-episode tracking**: Compare local files against matched provider episode lists (handling specials and multi-episode files cleanly).
- **Broader TV editing**: Field-by-field metadata diff/merge and controlled raw NFO XML editing with validation.
- **Artwork & cast ergonomics**: Safe local artwork upload/crop, richer cast editing/ordering, and bounded local portrait downloads.
- **Batch ergonomics**: Extend missing-only batch targets beyond TV show NFO/poster/fanart without weakening preview, conflict, or permission checks.

## Operations & integrations

- **Real NAS benchmarking**: Measure large-library scan latency, lock waits, and memory usage on real NFS/SMB mounts while keeping bounded I/O.
- **Library insights & sync**: Duplicate reports, richer metadata/artwork filters, CSV export, and explicit Kodi JSON-RPC sync.
- **MCP enhancements**: Evaluate OAuth discovery, additional read tools/resources, or stdio transport based on real client demand (keeping manual approval for unattended file writes).

## Later (demand-driven)

- Additional official metadata providers, multi-user roles, PostgreSQL storage adapter, and concert/music sidecar support.
- Out of scope: media playback, transcoding, downloading, and arbitrary in-process plugins.
