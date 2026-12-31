# Usage and settings

[Deployment](deployment.md) · [中文入口](../README-zh.md#上手流程) · [Webhooks & MCP](integrations.md)

MediaGrap manages movie/TV metadata, NFOs, artwork, and file renames. English and Chinese UI labels map to the exact same behavior.

## Administrator account

The first account created during setup is the administrator. To change its sign-in password, open **Settings → Administrator Account**, enter the current password and a new password of 12–256 characters, then confirm the change. The current browser session remains active and other sessions for the account are revoked. The change requires the normal browser session and CSRF token.

## Sources and scanning

Add mounted container paths in **Settings → Library Sources** (paths must stay inside `MEDIAGRAP_MEDIA_ROOTS`, default `/media`). Removing a source deletes only its database records—never files on disk.

- **Read-only by default**: Scanning only reads media/NFO/artwork to update SQLite. It never modifies files or calls external scrapers.
- **Source recognition**: Give each mount a custom name and choose `Mixed`, `Movies`, or `TV shows` independently. The settings card displays the container path, directory permissions, and representative recognition examples. A TV source treats `Show/Season 01/01.mkv` as a review candidate. Confirming a season records the show assignment in SQLite, and later rescans keep the candidate's media ID. Reassigning or revoking a season is also persisted. Mixed sources require an episode token such as `S01E01`, so a numeric movie name is not forced into the TV catalog.
- **Source exclusions**: Add path or name rules such as `extras/**` or `Samples` to a source. Excluded directories and files stay out of future scans without changing mounted media. A directory containing episode files for more than one inferred show is marked ambiguous for explicit review.
- **Read-only review**: A read-only mount still supports scans, candidate review, season confirmation, reassignment, and revocation. File-writing actions remain gated by the source's writable state.
- **Supported videos**: `mkv`, `mp4`, `m4v`, `avi`, `mov`, `webm` (symlinks are skipped).
- **TV detection**: Recognizes standard patterns (`Show.S02E03.mkv`, `Show - 1x02 - Pilot.mp4`, `Show.S01E01E02.mkv`), `Show/Season 01/`, Season 0, and nested `Show/Specials/` (including optional season subfolders). Episode filename tokens remain authoritative; a source-relative top-level `Specials/` keeps its own identity. Records previously indexed as a separate `Show/Specials` show are repaired automatically on startup or the next scan (incremental or full) without rewriting files; saved parent metadata wins and saved episode metadata is carried over, while legacy show metadata is retained. The catalog and single-file NFO editor use the first recognized episode of a multi-episode video. File audit shows the range and counts the video once.
- **Samples & extras**: Files ending in `-sample`/`.sample`/`_sample` (or named `sample`) and direct `Extra`/`Extras` folders under a main video are skipped during indexing. For movies that are the sole main video in their folder, **File Audit** displays a read-only view of nearby sample/extra videos (never included in rename or NFO plans).
- **Scan modes & schedules**:
  - **Incremental**: Walks the folder tree and skips unchanged files using stat-based video/sidecar fingerprints.
  - **Full**: Revalidates all files regardless of fingerprint (still respects saved metadata).
  - **Scheduled scans**: Configurable per source from **15 minutes to 7 days**.
  - **Missing-file reconciliation**: Unseen files are marked missing **only after a complete, successful scan**. If a full scan finds zero files in a source with history, MediaGrap pauses reconciliation, keeps the old catalog visible, and pauses writes for that source. Check the mount and choose **Rescan after mounting** when the files return, or choose **Confirm source is intentionally empty** to mark the old files missing. Failed or cancelled scans never mark files missing.

When a source is offline or awaiting empty-source confirmation, its indexed records remain browseable and all NFO, artwork, and rename writes are disabled. A new empty source can complete its first scan without confirmation.

### Scan results and review queue

After a rescan, the Jobs page links added, restored, and newly missing totals to durable review items. Each item keeps its source, media kind and scope, indexed path, affected files, reasons, and next action. Missing rows remain in Jobs even when the catalog media record was deleted, and deleted TV episode rows retain their episode scope and season number.

### Moving a source to a new mount

In **Settings → Library Sources**, expand **Missing files and source relocation**:
1. Enter the new container path and click **Preview relocation** to check how many indexed videos exist at the same relative path under the new root.
2. Click **Confirm path and scan** to switch the source root and run a full scan. Media IDs, saved metadata, and schedules are preserved; no files are moved on disk.
3. Use **View missing files** to inspect missing paths (100 per page).

### Scan results and review queue

After a rescan, the Jobs page makes the **Added**, **Restored**, and **Newly missing** totals links. Open one to see the durable review items for that scan and source. The list keeps one row per indexed media item, combines its current issues, shows the affected video and sidecars, and gives the next action. Filters for source, scan change, and reason include unmatched metadata, missing local NFO, invalid NFO, writes needing review, and missing files.

Selecting a row opens the matching movie, show, season, or episode in the appropriate workshop tab. Missing rows stay in the Jobs page and show their indexed path, media scope, affected files, and verification action without opening an unavailable catalog detail. The task bar keeps the scan and reason filter in the URL, so browser back returns to the same result list. **Handled · Next item**, **Snooze**, and **Ignore** update the durable item and move through the remaining actionable rows, including rows beyond the first page. Failed and needs-review rows stay visible for another attempt. Completed rows are excluded from the default view and reappear when a later scan changes the file.

The first completed scan of a source establishes its inventory and only reports the aggregate counts. Later changes create review items. Scans remain read-only, and resolving a missing-file item never writes to an unavailable path.

## Catalog and existing metadata

- **Saved metadata wins**: Once a movie or show has saved metadata in SQLite, local NFO edits won't overwrite it during scans. Unsaved items can import existing same-basename `.nfo` (or `movie.nfo` / `tvshow.nfo`). Malformed/unreadable NFOs show an `invalid_nfo` warning and are never silently overwritten.
- **Local artwork**: JPEG, PNG, and WebP sidecars are discovered automatically (`poster`/`folder`/`cover`, `fanart`/`backdrop`/`landscape`, plus same-basename files).
- **Browsing**: Movie catalogs load 50 items per page with virtualized scrolling, server-side search/filter (`all`, `unscraped`, `4k`, `1080p`), and sorting (title, year, size, date added). Movie rows display their relative directory, or the filename for a movie at the source root. Show catalogs display and sort by the saved year, falling back to the folder year hint, and also support sorting by latest episode air date. Within an indexed season, a read-only indicator lists episodes with a saved air date through today and no corresponding local file. Multi-episode files cover their full episode range.

When a movie has a confirmed provider work ID, its **Compare versions** panel groups every indexed movie file with that ID. Each version remains independent and shows its source ID, source name and root context, path, attached files, size, resolution, HDR, probe state, embedded and external audio, and subtitles. This keeps identical relative paths from different sources distinct. Unconfirmed movies do not combine with other files. Missing language tags remain `unknown`, and unavailable inspection remains `unprobed`; these states are not treated as confirmed Chinese tracks. Use the quick filters for **Chinese audio** or **Missing Chinese subtitles**, or save a named combination for the current user. Possible duplicates are reported for review using matching technical details, and no file or library record is deleted by comparison. An opened panel reloads its version details after a completed scan.

Right-click a movie or show to open an inspector tab, copy the relative path, or scrape metadata. **Auto-scrape and replace** immediately applies a unique matching title when the available year information is compatible. Ambiguous results open the candidate picker. Opening a manual match or preview cancels a pending automatic search. Applying a match saves metadata and writes NFO files. If a scan changes the number of files in a show or season, review the new count before choosing again.

### TV episode tracking

The show **Overview** includes a read-only episode coverage summary. It keeps the last successful provider data time and the original show-relative path so the report can be traced back to the indexed show. A show with no successful provider data is shown as **Coverage unknown**.

Use **Refresh tracking** only when you explicitly want a new provider lookup. The action requires the normal browser session and CSRF token, updates SQLite tracking data, and never writes NFOs or media files. The refresh is available for a saved TMDb match and does not replace an edited NFO or start a scrape job.

The summary applies episode air dates and the full range in multi-episode files. It distinguishes **whole season missing**, **aired episode missing**, **unaired**, **insufficient data**, **local file offline**, **special**, and **covered**. Season 0 is always reported as special. Indexed files marked missing are retained in the report as offline, while a season with no indexed file coverage is reported as whole-season missing only when provider data confirms an aired episode. Future air dates are informational and never produce a missing reminder.

The read-only report is available at `GET /api/v1/tv/shows/{id}/tracking`; the explicit update is `POST /api/v1/tv/shows/{id}/tracking/refresh` with browser session + CSRF. A failed provider request leaves the last successful snapshot intact and exposes the provider error for review.

Right-click a movie, show, or episode and confirm **Remove from library** to delete its database record. Removing a show also removes its indexed episodes. Removing its final episode removes the show. Media files and sidecars stay on disk, so a later scan can index them again.

## Inspect, match, and write

Select any movie or show/season/episode to open the 5 workshop tabs: **Overview**, **Artwork**, **Cast**, **NFO Raw**, and **File Audit**.

- **Important — Candidate selection writes NFO immediately**: Searching TMDb is read-only, but **selecting a match candidate** saves the metadata and immediately writes the Kodi NFO file(s) after path/conflict validation. Back up sidecars before matching on a writable mount.
- **Safe file writes**: NFO writes validate path boundaries and conflicts, stage to a temporary file in the same directory, preserve existing file permissions (or use `0644` for new files so Kodi/Jellyfin can read them), and atomically replace the target.
- **Recovery is explicit**: Metadata saves and file writes are separate steps. If a file write fails after saving metadata, the UI reports it clearly and keeps your saved metadata. Offline archives are reviewed and applied with the `mediagrap` commands documented in [Deployment](deployment.md#backup-and-upgrade), not as an automatic global rollback.

### Compare and confirm an NFO

1. Open **NFO Raw** to see the file path and the XML on disk. A movie uses its own same-basename NFO first, then an existing `movie.nfo`. A new file uses the video basename. Separate films that would write the same file into different folders or give each one a distinct basename and matching NFO.
2. Edit the metadata and choose **Preview write**. Compare **On disk**, **Proposed**, and **Changes**. **Cancel** keeps the current draft. A preview records a plan and an audit entry without changing saved metadata or the sidecar.
3. Choose **Save and write NFO**. If the video, file, destination or saved data changed after preview, reopen the preview and check the latest values. Plans created before video checks were introduced require a new preview.
4. Check the library, file, and catalog-index results. Expand **File results** to see each source-relative path and its status. A successful operation reports **Saved to library**, **NFO written**, and **Catalog index updated** independently. If a file is written but the index is pending, choose **Retry index only**. That action rebuilds the local catalog row without writing the file again. Unfinished writes stay visible while you switch items in the library. **Retry file only** uses the saved plan for that file and leaves successfully written siblings alone. If the outcome is uncertain, inspect the sidecar and audit log before creating a new plan. A retry never repeats a provider match.

The same status split applies to artwork downloads and confirmed renames. A pending index refresh can be retried from the plan after the image or renamed file is already on disk. A malformed or title-less NFO remains visible as an invalid local source and does not count as ready in the catalog.

The browser reads movie XML with `GET /api/v1/media/{id}/nfo` and sends the movie draft to `POST /api/v1/media/{id}/write-plans`. It confirms a plan with `POST /api/v1/write-plans/{planId}/apply`. Show and season requests include `expectedNfoCount`. If the count changes, the server returns `409 nfo_scope_changed` before saving. The result separates `metadataSaved` from `nfoWritten`. Success responses list the files in `results`. On partial failure, inspect `write.results` and retry only entries marked `retryable` using their own `planId`.

### Offline recovery before a batch overwrite

`mediagrap backup` must run with the service stopped. It archives a consistent snapshot of the complete `/config` directory, including SQLite `-wal` and `-shm` files, without deleting or checkpointing the source files, and records the image version, commit, and build time. Pass `--webhook-key` for a separately mounted Webhook master key. Use `mediagrap sidecar backup --media-root /media` for NFO and artwork only. A sidecar archive never includes videos or SQLite state.

`mediagrap restore` and `sidecar restore` show a preview by default. Config previews include the archive source, restored image metadata, source count, locked-media count, jobs by state, and each file action. Sidecar previews can select one NFO with `--file` and print a current-versus-backup diff. Apply only the exact reviewed range with `--apply --confirm`. The preview baseline is persisted with mode `0600` under the target root, so a separate apply command can verify the same archive, paths, bytes, and permissions. Existing files are copied into `.mediagrap-restore-backup-*` or `.mediagrap-sidecar-backup-*` before replacement. If a file changes after preview, apply stops with a changed-target error and leaves that file untouched. Sidecar restores use `--config-dir` (defaulting to `MEDIAGRAP_CONFIG_DIR`) to record success or failure in the application audit log.

### Edit one show, season, or episode

Select the exact row in the TV tree, then open **Overview → Edit**. Enter a title and an optional plot. Clearing the plot clears it for this row. Changing the show title leaves season and episode titles alone.

- **Save to library only** updates SQLite and works on a read-only media mount. Reload the selection to see the saved values. Media files and sidecars stay untouched.
- **Leaving a draft** from a movie or TV inspector opens a three-choice prompt. Choose **Continue editing**, **Discard**, or **Save to library**. The prompt also applies to mobile back, browser history, item changes, and main navigation. Automatic scan refresh keeps the draft and selection guards drop stale asynchronous responses.
- **Preview write** shows the selected scope, one destination and the proposed XML. Closing the preview leaves the library and media unchanged and keeps the draft. **Save and write NFO** saves that scope and writes the reviewed content. If writing fails after the save, check the file before trying again.
- The targets are `tvshow.nfo`, `season.nfo`, or the episode video's same-basename `.nfo`. Manual edits to an existing NFO preserve the other XML, including IDs, credits and additional `episodedetails` entries. A multi-episode file edits the first indexed episode number. A new or empty NFO uses the Kodi writer.
- Check the affected sidecar if the inspector reports an unreadable or mismatched NFO. Other scopes remain available. Resolve duplicate files with the same show, season and starting episode number before editing either version.
- When two seasons share a folder, an existing `season.nfo` supplies details only for the season it names. Use **Save to library only** for each season. To write both season files, place each season in its own folder and rescan. Show and episode edits with distinct targets remain available.

The browser sends a session and `X-CSRF-Token` with each POST. Both `/api/v1/tv/shows/{id}/metadata` (library only) and `/api/v1/tv/shows/{id}/nfo-plans` (preview) take `title`, `overview` and a scope. Use `kind: "show"` for a series, `kind: "season"` with `seasonNumber` for a season, or `kind: "episode"` with `seasonNumber` and `episodeId` for an episode. Season zero is valid. `episodeId` is the indexed media ID from the show detail. To confirm, POST to `/api/v1/write-plans/{planId}/apply` with the ID from the preview's single `items` entry.

### Movie field locks

In a movie's **Overview → Edit**, toggle lock icons on title, original title, year, plot, genres, directors, writers, or studios, then choose **Preview write** and confirm with **Save and write NFO**.
- Locked fields remain editable manually, but are protected from being overwritten when you pick a new TMDb match.
- Candidate selection honors **saved** locks only (unsaved toggles are ignored until saved).
- TV field locks use the same saved-lock rule. Locked TV fields remain protected during provider replacement, scoped synchronization, direct candidate writes, and background jobs. Manual edits keep a locked value until it is unlocked explicitly.

#### API contract

Movie metadata responses include `lockedFields` (always an array). On `POST /api/v1/media/{id}/metadata`:
- Pass an explicit array to replace locks (`[]` unlocks everything).
- Omit `lockedFields` or pass `null` to keep existing locks.
- Supported field names: `title`, `originalTitle`, `year`, `overview`, `runtimeMinutes`, `genres`, `posterUrl`, `backdropUrl`, `rating`, `votes`, `contentRating`, `directors`, `writers`, `studios`, `cast`. Unknown names return HTTP 400.

### Scoped TV scraping & background season jobs

If multiple seasons share a `season.nfo` target, selecting a show candidate, scraping an affected season or queueing its background write returns a conflict before replacing metadata. You can still scrape a season with its own folder. If a scan reveals a shared path after a job was queued, the season target fails with `shared_season_nfo` and the file stays untouched. Independent episode targets keep their own results.

Once a TV show is matched to TMDb:
- **Synchronous season/episode scrape**: Updates only the selected season or episode in SQLite (preserving other seasons/episodes) and writes its NFOs.
- **Background season scrape & write**: Select a season to run a persisted background job for up to **1,000 local episode files + 1 `season.nfo`**:
  - Tracks per-target status (`pending`, `running`, `succeeded`, `failed`, `needs_review`) and separates `metadataSaved` from `nfoWritten`.
  - Supports cooperative cancellation (completed writes stay) and **failed-only retry** (up to 2 retries; never replays succeeded, pending, `needs_review`, or `target_changed` targets). A `target_changed` conflict remains failed and requires a new preview.
  - `needs_review` means a file write may have occurred without final confirmation—check the file and Audit log before retrying.

#### Persisted TV season scrape-and-write API

| Endpoint | Behavior |
| --- | --- |
| `POST /api/v1/tv/shows/{id}/seasons/{season}/scrape-jobs` | Body `{"operation":"scrape_and_write_nfo"}` → `202`, queues a season job |
| `GET /api/v1/tv/shows/{id}/seasons/{season}/scrape-jobs` | Returns newest 20 job summaries for that season |
| `GET /api/v1/tv/scrape-jobs/{jobId}` | Returns full job details and per-target results |
| `POST /api/v1/tv/scrape-jobs/{jobId}/retry-failed` | `202`, requeues only eligible `failed` targets |

### TV candidate comparison and missing-only batch fill

`GET /api/v1/tv/shows/{id}/candidate-comparison` is a read-only comparison of the saved local TV record, its `lockedFields`, and provider search results. It does not change metadata or files. Selecting a candidate from the normal picker keeps the existing immediate metadata replacement and NFO write behavior.

`POST /api/v1/tv/shows/{id}/metadata` saves the edited TV fields and explicit `lockedFields` to the local database. Provider replacement and season synchronization honor those locks.

Batch fill uses a separate preview and persisted job flow:

| Endpoint | Behavior |
| --- | --- |
| `POST /api/v1/tv/batch-plans` | Preview `{ "targets": [{"showId": 1, "scope": "show|season|episode", "seasonNumber": 1, "episodeId": 2, "nfo": true, "artworkKinds": ["poster", "fanart"]}] }`; returns relative target paths, executable targets, and conflicts. |
| `GET /api/v1/tv/batch-plans/{planId}` | Reloads the persisted preview and current per-target decisions. |
| `POST /api/v1/tv/batch-plans/{planId}/enqueue` | Confirms selected `targetIds` and queues only those executable missing targets. Omitted target IDs remain out of the job. |
| `GET /api/v1/tv/batch-jobs/{jobId}` | Returns counts and each target status. |
| `POST /api/v1/tv/batch-jobs/{jobId}/retry-failed` | Requeues only safely failed targets. Successful and `needs_review` targets are never replayed. |
| `GET /api/v1/tv/batch-jobs/{jobId}/targets/{targetId}/review` | Returns the persisted target result for manual inspection. |

The first batch fills only missing regular NFO and show poster/fanart files. Existing regular files are omitted from the executable range. Season and episode NFO targets also freeze their saved metadata baseline. If that metadata or the target path changes before publication, the target fails with `target_changed` and requires a new preview. Symlinks, non-regular targets, read-only directories, unmatched shows, and unavailable artwork are shown as conflicts or failures. Cancellation keeps completed writes. A publication or result error whose filesystem effect cannot be classified becomes `needs_review` and exposes a review link. A restart marks in-flight targets `needs_review`; completed targets remain succeeded.

Cancellation uses `POST /api/v1/jobs/{id}/cancel`. Browser session + CSRF are required for all POST calls.

## Artwork

- **Movies**: `poster`, `fanart`, `clearlogo`, `clearart`, `discart`, `banner`, `landscape` (TMDb + optional Fanart.tv via TMDb ID).
- **TV**: Show-level and seasonal (`seasonNN-poster`, `seasonNN-banner`, `seasonNN-landscape`) via TheTVDB ID, plus episode stills.
- **Safe downloads**: Refreshing candidates preselects only missing local artwork types (and clears stale cache if a rematch returns no images). Downloading runs as a persisted `artwork_download` job with HTTPS host checks, JPEG/PNG magic-byte validation, a **25 MiB** size limit, and atomic writes.

## File audit and rename

- **Inspection**: Shows real `Lstat` size/mtime/mode, XML/MIME checks, and optional `ffprobe` stream details (30s timeout, 8 MiB output cap, cached by file size + mtime).
- **Rename templates**: 1–1024 UTF-8 bytes using `${token}` expressions. A filename alone keeps the current directory. Paths with `/` start at the source root. Missing values fail unless wrapped in an optional expression `${prefix,token,suffix}` (renders `prefix + value + suffix` when present, or nothing when empty). Examples: `${ (,year,)}`, `${ [,resolution,]}`, `${ - ,audioCodec,}`.

| Type | Supported tokens |
| --- | --- |
| Movie | `${title}`, `${originalTitle}`, `${year}`, `${resolution}`, `${videoCodec}`, `${audioCodec}` |
| TV | `${showTitle}`, `${originalTitle}`, `${seasonNumber}`, `${seasonNumberPad}`, `${episodeNumber}`, `${episodeNumberPad}`, `${episodeTitle}`, `${year}`, `${resolution}`, `${videoCodec}`, `${audioCodec}` |

### Preview and confirm a rename

1. Open **File audit** on a movie, show, season or episode. Set the template and choose **Preview rename**. For example, `New.S${seasonNumberPad}E${episodeNumberPad}` renames `Old.S01E01E02.mkv` to `New.S01E01E02.mkv` in place. Its `.nfo`, `.zh-Hans.srt` and `.ass` files keep their full suffixes.
2. Read the current and proposed paths. **WITH FOLDER** marks files carried along by a directory rename, including other movies and shared images. A move that would take samples, extras or episodes outside the selected TV scope is blocked. Resolve occupied paths, ambiguous ownership and any change to season or episode numbers before previewing again.
3. Choose **Confirm rename and move**. The background job checks the preview against the current files and creates any required destination directories. Changing the template or selecting another title requires a new preview.
4. Check the result for each path. If the confirmation response is lost, choose **Refresh** to read the existing plan. Refreshing never resubmits the move. A job cancelled before it starts shows skipped files and requires a new preview. If a move stops partway through, inspect both directories and the audit log before making a fresh preview. Completed moves stay in place. The Jobs page does not replay a rename.

A source whose writes are paused after an offline, incomplete or unexpectedly empty scan remains previewable. The plan shows **Writes are paused until the source is checked** and cannot be executed. Rescan the source successfully, or confirm an intentionally emptied source, before previewing the rename again.

Default templates are saved in **Settings → Rename Patterns** (`/settings?section=renaming`). The live sample calls `POST /api/v1/settings/rename-preview` with the session CSRF token, template, media kind, and sample values. The server returns a rendered folder and filename stem or a template error. The form adds the example video extension.

## Jobs and drafts

- Jobs persist in SQLite (`queued`, `running`, `succeeded`, `failed`, `cancelled`, `interrupted`) and stream live updates over SSE. On restart, abandoned running jobs are marked `interrupted` rather than silently resumed.
- Background scan refreshes never wipe unsaved edits or remount open inspectors. Missing or unreachable targets keep your draft visible while disabling new writes until availability is rechecked.
- Scan review items are persisted with the scan job, source, affected files, reason list, next action, status, and attempt count. Retrying a scan replaces only its staged review rows, and a changed file reopens a snoozed or ignored row as pending.

## Provider and interface settings

Settings saved in the UI override environment fallbacks; clearing a saved field disables it. Secrets are write-only via the API and redacted from logs.

### Jellyfin refresh

The **Settings → Integrations & API** page has an optional Jellyfin section. Enter the Jellyfin HTTP(S) URL and API key, then enable **Targeted media refresh**. After a successful local NFO, artwork, rename, TV season, or approved automation write, or a target explicitly recorded as published, publication-uncertain (including `result_commit_failed`), or `unresolved_intent`, MediaGrap sends only the affected indexed file paths or show directory to Jellyfin's `Library/Media/Updated` endpoint. Pending intents, pre-publication failures, and `interrupted_intent` do not trigger a refresh. A disabled or unconfigured integration makes no request. Refresh retries are bounded and never repeat the local file operation when the remote request fails.

| Environment fallback | Default / purpose |
| --- | --- |
| `MEDIAGRAP_TMDB_API_KEY` | TMDb v3 API key |
| `MEDIAGRAP_FANARTTV_API_KEY` | Optional Fanart.tv project key |
| `MEDIAGRAP_FANARTTV_PERSONAL_API_KEY` | Optional Fanart.tv personal client key |
| `MEDIAGRAP_TMDB_LANGUAGE` | `en-US` (metadata & artwork language) |
| `MEDIAGRAP_FALLBACK_LANGUAGE` | `en-US` (fallback title/overview language) |
| `MEDIAGRAP_OUTBOUND_PROXY` | Shared HTTP/HTTPS/`socks5`/`socks5h` proxy for providers & artwork |
| `MEDIAGRAP_NO_PROXY` | Comma-separated bypass hosts/domains/IPs (falls back to `NO_PROXY`) |
| `MEDIAGRAP_PUBLIC_URL` | Optional base URL used for absolute library summary links |
| `MEDIAGRAP_JELLYFIN_ENABLED` | `false`; enable targeted Jellyfin refresh at startup |
| `MEDIAGRAP_JELLYFIN_URL` | Empty; Jellyfin HTTP(S) base URL fallback |
| `MEDIAGRAP_JELLYFIN_API_KEY` | Empty; Jellyfin API key fallback |
| `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, `NO_PROXY` | Standard proxy fallbacks when no MediaGrap proxy is set |

UI language (`en`/`zh`) and theme (`dark`/`light`/`system`) are saved per user independently of TMDb metadata language.
