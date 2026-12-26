# Architecture and UI conventions

[Usage](usage.md) · [Development](development.md) · [Security](security.md) · [Roadmap](roadmap.md)

MediaGrap is a single-process modular monolith: a Go server with an embedded Vue 3 PWA, SQLite (WAL mode), persisted background jobs, and an optional bounded `ffprobe` subprocess. No external queue, broker, or Node runtime is needed in production.

```text
Browser / PWA ── HTTP JSON + SSE ── HTTP handlers ── application services
MCP client    ── scoped Bearer   ── MCP adapter   ── automation / jobs
                                                           │
                                         SQLite repositories + adapters
                                                           │
                                   mounted filesystem / TMDb / Fanart.tv
                                                           │
                               transactional outbox ── Webhook workers
```

## Code layout

| Path | Responsibility |
| --- | --- |
| [cmd/mediagrap](../cmd/mediagrap/), [internal/app](../internal/app/) | Entrypoint, config/flags, DI wiring, lifecycle, healthcheck, logging |
| [internal/httpapi](../internal/httpapi/), [internal/auth](../internal/auth/) | `net/http` routes (`server.go`), session + CSRF, DTOs, embedded UI, `/source` redirect |
| [internal/library](../internal/library/) | Sources, scanner, sidecars, catalog/TV trees, `ffprobe` inspection, confirmed movie version groups, rename plans |
| [internal/metadata](../internal/metadata/) | Movie/TV metadata records, field locks, NFO/artwork plans, persisted TV season jobs |
| [internal/nfo](../internal/nfo/), [internal/files](../internal/files/), [internal/artwork](../internal/artwork/) | Kodi XML, path/conflict validation, permission-preserving atomic writes, safe downloads |
| [internal/providers](../internal/providers/) | TMDb & Fanart.tv adapters behind normalized domain interfaces |
| [internal/jobs](../internal/jobs/) | Persisted job queue, single media worker, progress, cancel/retry, SSE events |
| [internal/platform/database](../internal/platform/database/), [internal/settings](../internal/settings/) | Pure-Go SQLite (`modernc.org/sqlite`), embedded migrations, settings |
| [internal/events](../internal/events/), [internal/webhooks](../internal/webhooks/) | Transactional outbox and leased Webhook delivery workers |
| [internal/backup](../internal/backup/) | Offline config and sidecar archives, restore previews, per-file confirmation and change detection |
| [internal/tokens](../internal/tokens/), [internal/mcp](../internal/mcp/), [internal/automation](../internal/automation/) | Source-scoped API tokens, MCP Streamable HTTP adapter, approved movie file plans |
| [web/src](../web/src/) | Vue 3 Composition API, TypeScript, vue-router, API clients, composables, UI components |

Key boundaries:
- Keep provider payloads inside `internal/providers`; never leak upstream DTOs into domain models.
- Keep SQLite repositories narrow and portable enough for a future PostgreSQL adapter without building a generic ORM.
- Browser mutations require Session + CSRF (except initial setup/login). MCP tokens never authorize browser admin endpoints.

## SQLite and scanning

- SQLite runs in **WAL mode** with foreign keys, a 5-second busy timeout, and a **4-connection** pool. Always close result rows before nested queries or filesystem I/O.
- The scanner uses **1 serialized writer**, **2 ordered preparation readers**, and **200-candidate SQL batches**:
  1. List each directory once, snapshot sidecars, process direct files, and release the listing before descending.
  2. Readers `Lstat` files and parse filename hints into ordered batch slots.
  3. Commit changed media/sidecar/TV rows in a short SQL-only transaction (no filesystem/XML work inside transactions).
  4. Import movie NFOs (capped at 1 MiB) using conditional upserts that never overwrite saved titles/locks.
  5. Reconcile missing files and `last_scan_at` only after a complete, successful traversal.
- Fingerprints hash video and sidecar stat metadata. Managed video/directory renames update `media_items.relative_path` by ID and clear `scan_fingerprint` so the next incremental scan reclassifies cleanly.
- Sources persist an independent recognition type (`mixed`, `movie`, or `tv`) and path/name exclusion rules. TV-only numeric episode names such as `Show/Season 01/01.mkv` first enter `tv_discovery_candidates`; explicit season assignments are stored by media ID and applied on later scans. Mixed sources only use explicit episode tokens, so numeric movie names remain movies. Discovery confirmation updates SQLite only and remains available on read-only mounts.
- Scan jobs report progress by item count, bounded time interval, and phase (indexing, reconciling missing files). Rescans initialize `progress_total` from the indexed non-missing baseline without an extra filesystem walk and fall back to indeterminate (`0`) if discovery exceeds it; first scans stay indeterminate until the final flush (`progress_current = progress_total = count`). Retrying a scan resets its progress total.
<<<<<<< HEAD
- A full scan that completes with zero candidates while the source has historical rows sets `sources.write_blocked`, leaves `missing` and `last_scan_at` unchanged, and fails with `scan_empty_confirmation_required`. The browser can queue a second full scan only after the mount is available and the operator confirms the source was intentionally cleared. Successful non-empty scans, first empty scans, and confirmed empty scans clear the block. Offline roots remain queryable through indexed data and all filesystem write plans check the source block again before applying.
- Catalog reads stay on the index for the current page. Movie path/title search, ordering, filtering, counting and pagination run in SQLite, and indexed `sidecar_assets` are loaded in one batch without enumerating movie directories. TV lists use indexed show IDs, and a selected TV detail is loaded directly by ID.
- A TV detail request owns its directory snapshots. Episode sidecars and show artwork reuse the same snapshot for each directory, so a season directory is enumerated once per request. Filesystem rechecks for selected details and all write plans remain live and continue to run before a write.
- Scan changes are persisted in `scan_work_items` only after a source has completed its first inventory scan. Each row belongs to one scan job and indexed media item, combines reasons (`unmatched`, `nfo_missing`, `nfo_invalid`, `write_needs_review`, or `missing`), records affected files and the next action, and tracks status and attempts. The list API filters by scan, source, change, reason, and status. A later changed file reopens a snoozed or ignored item, while completed items stay out of the actionable default view.
=======
- Scan changes are persisted in `scan_work_items` only after a source has completed its first inventory scan. Each row belongs to one scan job and indexed media item, combines reasons (`unmatched`, `nfo_missing`, `nfo_invalid`, `write_needs_review`, or `missing`), records affected files and the next action, and tracks status and attempts. TV matching considers saved show and episode metadata, and malformed episode NFO is classified as `nfo_invalid`; shared `movie.nfo` paths are included in affected files. The list and summary APIs validate filters and sort values with stable `invalid_scan_work_filter` errors, and list responses expose an ID cursor for paged consumers. `GET /api/v1/scan-work-items/{id}` returns a detail row even when its media item is missing. A later changed file reopens a snoozed or ignored item, while completed items stay out of the actionable default view.
>>>>>>> 54453f4 (fix(scan): close review queue edge cases)

## Mutations, jobs, and consistency

- **Filesystem writes**: Validate root bounds, leaf types, and conflicts, stage in the same directory, preserve existing file mode (or `0644` for new files), `fsync`, atomically publish, and record an audit entry.
- **Post-write index state**: NFO, artwork, and rename publication update the affected `sidecar_assets` or artwork rows immediately. Plans persist `indexState` and `indexError`, so a successful file operation can be reported separately from a pending catalog refresh. The index retry endpoints only rebuild catalog rows and never publish a second file.
- **Offline recovery**: `mediagrap backup` captures a stopped `/config` snapshot, including SQLite WAL/SHM state, without checkpointing or deleting the source files, plus the Webhook master key and build metadata. `restore` previews source/lock/job counts and each file action before explicit apply, persists the exact baseline under the target root for a later CLI invocation, publishes all staged files atomically with rollback on failure, and records the apply outcome in the audit log. `sidecar backup` is separate from config and `sidecar restore` shows a single-NFO diff, preserves the previous file, records the outcome through `--config-dir`, and refuses to overwrite a target or archive changed after preview.
- **First-admin setup**: A fresh config gets a mode `0600` one-time setup credential before HTTP is served. The first successful setup consumes it, so an uninitialized instance cannot be claimed by an arbitrary first visitor on a shared network.
- **Browser vs. automation**: Browser TMDb candidate selection intentionally saves metadata and writes NFO immediately. Manual NFO/artwork/rename flows require preview + confirm. Scoped TV season/episode scrapes update only the targeted season/episode rows rather than rewriting the whole show.
- **Browser rename plans** (`0025_rename_baselines.sql`) use the same longest matching video stem as file audit. The preview records the requested scope, source identity, source file stats, paths and directory contents. A `rename_execute` job rebuilds the plan under the mutation lock. Changed ownership, episode ranges or paths block execution. The worker commits a `needs_review` intent and audit before moving files. Each published move updates the corresponding catalog paths by ID and records an audit entry. A partial move or interrupted publication requires inspection and a new preview. The automation adapter uses file-only plans and its own approval flow.
- **Scoped TV edits** (`0021_tv_edits.sql`) store title and plot on `tv_metadata`, `tv_seasons` or `tv_episode_metadata`. Each save updates one scope. Detail hydration fills missing scopes independently and reports unreadable sidecars in `nfoWarnings`. An episode edit requires a single file for the show's season and starting episode number.
- **TV tracking** (`0026_tv_tracking.sql`) stores provider episode snapshots separately from editable/NFO metadata. An explicit CSRF-protected refresh records the successful provider data time without writing media files. Read-only summaries join remote episodes with indexed multi-episode ranges and `media_items.missing` to classify covered, whole-season missing, aired missing, unaired, insufficient data, offline, special, or unknown coverage.
- **TV target ownership** is resolved across the indexed show before filtering a scrape. The first available episode in each season determines its `season.nfo` directory. Detail responses list seasons sharing a path in `sharedSeasonNumbers`. Their library fields stay independent. Browser scrapes check the requested targets for shared paths, root bounds and leaf conflicts before replacing metadata.
- **Browser NFO plans** (`0022_nfo_baselines.sql`, `0023_nfo_video.sql`, `0024_nfo_source_root.sql`) store the proposed XML, optional original bytes, original source root, indexed video path and stat identity, and a snapshot of the saved metadata for that scope. Manual previews persist the draft with the plan. Direct candidate selections validate all requested files and provider data before committing the selection, plans and preview audits together. The browser sends the displayed NFO count for a show or season. The server checks it before contacting the provider and rechecks the indexed count in the replacement transaction. Provider calls, file inspection and XML rendering run outside the transaction.
- **Publication** rechecks ownership, the video and original bytes under the mutation lock. The server compares the saved snapshot inside a short transaction, saves any pending edit and records the publication intent. The trusted parent directory handle used for the comparison also anchors staging and rename. A known file failure permits retry of that file while the baseline still matches. An unconfirmed publication stays in `needs_review` and cannot be replayed. The automation service retains its own approval and recovery protocol.
- **NFO validity**: A scanned NFO is ready only when bounded XML parses to a supported Kodi root with a non-empty title. Invalid sidecars remain visible with an explicit warning and do not count as ready in catalog indicators.
- **Manual TV plans** resolve the indexed target on the server. Go validates existing XML up to 1 MiB and uses decoder offsets to replace only direct `title` and `plot` text in one matching entry. Ambiguous or structured fields block preview.
- **Persisted TV season jobs** (`metadata.TVJobService`, migration `0020_tv_season_jobs.sql`):
  - Enqueue freezes up to 1,000 indexed episode files + 1 `season.nfo` and verifies `PRAGMA data_version` to catch concurrent commits.
  - Only the season target checks other seasons' current `season.nfo` paths. Shared ownership blocks enqueue. A conflict detected before publication marks that target `failed` with `shared_season_nfo` and leaves independent episode targets eligible to run.
  - Roots are opened through `library.OpenTVJobRoot` (pinned handles anchored to the startup allowlist, rejecting source-ancestor symlinks).
  - `List()` queries summary metadata and grouped status counts via SQL without hydrating full target snapshots.
  - Each target writes intent + scoped episode metadata, stages and publishes atomically, and marks ambiguous post-publication errors as `needs_review`. Failed-only retry requeues only eligible `failed` targets.
- **Jobs, Webhooks, and media refresh**: Terminal job state, SSE event, and the authoritative job outbox event commit together. A `library.summary` projection is added for scans with real changes and for terminal operations that leave scoped `needs_review` results. If that optional projection cannot be built, the terminal job event still commits. Two separate Webhook delivery workers lease from the outbox without blocking the media job worker. The optional Jellyfin adapter runs after a local write or a target explicitly marked as published or publication-uncertain, sends deduplicated affected paths, and treats remote failures as independent warnings without replaying the file handler. Automation movie plans freeze paths/digests and require browser approval before apply. Fresh `GET /api/v1/jobs/events` connections start from the latest persisted event ID unless the client explicitly supplies `Last-Event-ID` or `cursor` (including `cursor=0`); headers and an initial `: connected` comment flush immediately so clients can show live status before new events arrive.

## Frontend state and routing

URLs are authoritative for page, selection, and workshop tab (unsaved drafts are in-memory only):
- `/movies`, `/movies?movie=123&tab=artwork`
- `/shows?show=20`, `/shows?show=20&season=2`, `/shows?show=20&season=2&episode=456&tab=nfo`
- `/jobs`, `/settings`, `/settings?section=renaming`

A scan review selection adds `todo`, `todoScan`, `todoSource`, `todoChange`, and an optional `todoReason` query value. Missing review rows use `work` on the Jobs route for their detail view. Inspector tab changes retain the task values, and the task bar uses them when advancing to the next item so the review filter survives navigation and browser back.

Tabs: `overview` (default, omitted), `artwork`, `cast`, `nfo`, `files`.

- `useLibrary` tracks scans serially (1 active page + 1 recent page + bounded exact lookups) and coalesces catalog/inspector refreshes on terminal transitions. Source discovery resolves independently of job polling, and the library shell distinguishes loading/failed source discovery from confirmed zero sources before showing onboarding. Intentional request aborts are silent; only real job-poll timeouts surface a user-facing status.
- Movies and TV catalogs share an active-job banner that prioritizes running scans over newer queued jobs, shows localized determinate or indeterminate progress with queued counts and a Job Center link, and reflects scan activity on the disabled/spinning refresh button.
- Inspectors preserve dirty drafts during automatic scan refreshes, block writes when targets are missing/uncertain, and use **selection-generation guards** (including in `TVFileAuditTab` and `useTVSeasonJob`) to drop stale async responses.
- A global route guard covers inspector selection changes, mobile back, browser history, and main navigation. It offers **Continue editing**, **Discard**, or **Save to library**. The save choice uses the metadata-only endpoint, so TV drafts remain saveable while their source is offline, while filesystem mutations remain blocked.
- The TV inspector stays mounted when switching shows. A successful save refreshes the workspace catalog even if the selection changed. Only the current selection can accept detail updates or a success message.
- Movie catalogs paginate at 50 rows with virtualized rendering (56px rows); TV keeps a hierarchical tree model.

## UI and design tokens

The maintained UI spec is this section plus [web/src/assets/main.css](../web/src/assets/main.css) and runtime components:

- **Desktop**: 56px fixed icon nav rail + 320px catalog list + flex-1 inspector. Between 761 and 1100px a catalog toggle preserves the list and gives the selected detail the full pane. Movie and TV inspectors share a persistent Hero across all 5 sticky workshop tabs (`Overview`, `Artwork`, `Cast`, `NFO Raw`, `File Audit`) with compact labels on phones. The tab bar contains only workshop navigation. Detail actions live in the Hero, and phone edit actions stay above the bottom navigation. Selected items retain a mobile back button while detail is loading or unavailable.
- **Mobile**: Bottom 4-tab nav (`768px` breakpoint in `AppSidebar`), catalog-to-inspector drill-down (`760px` breakpoint in `LibraryWorkspace`), sticky tabs, and safe-area-aware action bars (`--mobile-nav-height + env(safe-area-inset-bottom)`).
- **Cinematic Hero**: Movie, show, season, and episode overviews share a full-bleed artwork header (`InspectorHero`). Wide panes display landscape backdrop with a floating 2:3 poster and localized sans-serif title text (with ClearLogo managed in the Artwork tab); phones prefer the portrait poster. Missing artwork leaves a compact text header. Changing workshop tabs replaces only the content below the Hero and tab bar.
- **Catalog and tools**: Movies support missing-poster and missing-NFO filters. A confirmed movie provider ID also exposes a read-only version group that keeps each file's source ID/name/root context, path and sidecars independent, reuses the per-file probe cache, reports embedded and valid external track language states, and applies per-user saved track filters. Possible duplicate signatures are reports only. An opened group reloads after a completed scan. Show and season overviews put episodes first, and the season Hero opens the background job controls. Operations has separate job, audit, and system views. Phone settings opens on a category list; mounted sources precede the expandable add form.
- **Catalog and tools**: Movies support missing-poster and missing-NFO filters. Show and season overviews put episodes first, and the season Hero opens the background job controls. Operations has separate job, audit, and system views. Scan result totals open a source- and scan-filtered review list whose actionable count excludes completed, snoozed, and ignored rows. Phone settings opens on a category list; mounted sources precede the expandable add form.
- **Theme & typography**: In-app icon `web/public/assets/logo-icon.png`; neutral dark slate `#0d0f15` base / `#14171f` panels / `#1b1f29` inputs / `#232834` elevated, single cool violet-blue accent `#8b95ff`, flat surfaces with gradients reserved for hero artwork scrims (light/system theme preserved via tokens); `Inter` sans-serif for UI and display titles, `JetBrains Mono` for specs, paths, and XML.
- **Reusable utilities**: `.btn-*`, `.spec-pill`, `.spec-badge`, `.dot-*`, `.card`, `.tab-*`. Active catalog rows use a soft accent fill without a left indicator bar. Key-value metadata uses flat facts rows separated by hairlines rather than individual boxed cards. Always render metadata as plain text (never `v-html`) and maintain English/Chinese locale keys in `useLocale.ts`.
