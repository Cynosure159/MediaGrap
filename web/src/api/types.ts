export interface User {
  id: number;
  username: string;
}

export interface Session {
  user: User;
  csrfToken: string;
}

export interface Source {
  id: number;
  name: string;
  rootPath: string;
  sourceType: "mixed" | "movie" | "tv";
  recognitionMode?: "mixed" | "movie" | "tv";
  enabled: boolean;
  itemCount: number;
  writable: boolean;
  permissions?: string;
  recognitionExamples?: RecognitionExample[];
  exclusionRules?: SourceExclusionRule[];
  writeBlocked?: boolean;
  scanMode: "full" | "incremental";
  scheduleEnabled: boolean;
  scheduleIntervalMinutes: number;
  nextScanAt?: string;
  lastScanAt?: string;
}

export interface SourceExclusionRule {
  id?: number;
  matchKind: "path" | "name";
  pattern: string;
}

export interface RecognitionExample {
  path: string;
  resultKey?: string;
  result: string;
  confidence: string;
}

export interface TVDiscoveryCandidate {
  mediaItemId: number;
  sourceId: number;
  relativePath: string;
  titleHint: string;
  showPath: string;
  showTitle: string;
  showYear?: number | null;
  seasonNumber: number;
  episodeStart: number;
  episodeEnd: number;
  state: "pending" | "confirmed" | "revoked" | string;
  ambiguous: boolean;
  writable: boolean;
}

export interface SidecarAsset {
  relativePath: string;
  kind: string;
  valid?: boolean;
}

export interface MediaItem {
  id: number;
  sourceId: number;
  relativePath: string;
  titleHint: string;
  yearHint: number | null;
  year?: number | null;
  title?: string;
  posterUrl?: string;
  localPoster?: boolean;
  fileSize: number;
  modifiedAt: string;
  sidecars: SidecarAsset[];
}

export interface ProbeFormat {
  name: string;
  durationSeconds: number;
  bitRate: number;
}

export interface VideoStream {
  index: number;
  codec: string;
  profile?: string;
  width: number;
  height: number;
  pixelFormat?: string;
  bitDepth?: number;
  hdr?: string;
  language?: string;
}

export interface AudioStream {
  index: number;
  codec: string;
  channels: number;
  channelLayout?: string;
  language?: string;
  title?: string;
}

export interface SubtitleStream {
  index: number;
  codec: string;
  language?: string;
  title?: string;
}

export interface FileAuditEntry {
  relativePath: string;
  kind: string;
  size: number;
  mimeType: string;
  modifiedAt: string;
  permissions: string;
  writable: boolean;
  regular: boolean;
  symlink: boolean;
  valid: boolean;
  warnings: ReadonlyArray<string>;
}

export interface MediaInspection {
  probeStatus: "ready" | "unavailable" | "failed";
  probeError?: string;
  cached: boolean;
  probedAt?: string;
  format: ProbeFormat;
  video: ReadonlyArray<VideoStream>;
  audio: ReadonlyArray<AudioStream>;
  subtitles: ReadonlyArray<SubtitleStream>;
  files: ReadonlyArray<FileAuditEntry>;
  supplementalFiles?: ReadonlyArray<FileAuditEntry>;
  supplementalStatus?:
    | "ready"
    | "not_associated"
    | "missing"
    | "incomplete"
    | "unsupported"
    | "truncated"
    | "unreadable";
  supplementalWarning?: string;
}

export interface MediaVersionTrack {
  source: "embedded" | "external";
  path?: string;
  language: string;
  languageStatus: "known" | "unknown" | "unprobed" | string;
  codec?: string;
  title?: string;
}

export interface MediaVersionTechnical {
  sizeBytes: number;
  resolution: string;
  width: number;
  height: number;
  hdr: string;
  probeStatus: string;
  audioStatus: string;
  subtitleStatus: string;
  audio: MediaVersionTrack[];
  subtitles: MediaVersionTrack[];
}

export interface MediaVersion {
  id: number;
  sourceId: number;
  sourceName: string;
  sourceRootPath: string;
  relativePath: string;
  fileSize: number;
  modifiedAt: string;
  sidecars: SidecarAsset[];
  inspection: MediaInspection;
  technical: MediaVersionTechnical;
  duplicateWith: number[];
}

export interface MediaVersionDuplicateReport {
  mediaItemId: number;
  otherMediaItemId: number;
  reason: string;
}

export interface MediaVersionFilter {
  id: number;
  name: string;
  hasChineseAudio: boolean;
  missingChineseSubtitles: boolean;
}

export interface MediaVersionGroup {
  provider: string;
  providerId: string;
  title: string;
  originalTitle: string;
  year: number | null;
  versions: MediaVersion[];
  matchingVersionIds: number[];
  duplicateReports: MediaVersionDuplicateReport[];
  appliedFilter?: MediaVersionFilter;
}

export interface NamingPreviewItem {
  kind: string;
  currentPath: string;
  plannedPath: string;
  operation: "keep" | "rename" | "conflict";
  conflict: boolean;
}

export interface NamingPreview {
  pattern: string;
  readOnly: true;
  items: ReadonlyArray<NamingPreviewItem>;
  warnings: ReadonlyArray<string>;
}

export interface TVShow {
  addedAt?: string;
  latestAirDate?: string;
  trackingState?: string;
  trackingDataAt?: string;
  id: number;
  sourceId: number;
  relativePath: string;
  titleHint: string;
  title?: string;
  originalTitle?: string;
  providerId?: string;
  tvdbId?: string;
  imdbId?: string;
  year?: number | null;
  yearHint: number | null;
  episodeCount: number;
  seasonCount: number;
  posterUrl?: string;
}

export interface TVEpisode extends MediaItem {
  seasonNumber: number;
  episodeStart: number;
  episodeEnd: number;
}

export type TVSelection =
  | { kind: "show"; showId: number }
  | { kind: "season"; showId: number; seasonNumber: number }
  | {
      kind: "episode";
      showId: number;
      seasonNumber: number;
      episodeId: number;
    };

export interface TVShowDetail {
  show: TVShow;
  episodes: TVEpisode[];
  artwork: TVArtwork[];
  writable: boolean;
  writeBlocked?: boolean;
  metadata: TVMetadata;
  metadataOrigin: "draft" | "nfo" | "empty" | "indexed";
  nfoWarnings?: { kind: TVSelection["kind"]; seasonNumber: number; mediaItemId: number }[] | null;
  sharedSeasonNumbers?: number[];
  tracking?: TVTrackingSummary;
}

export type TVTrackingStatus =
  | "covered"
  | "missing_season"
  | "missing_aired"
  | "unaired"
  | "insufficient_data"
  | "offline"
  | "special"
  | "complete"
  | "unknown";

export interface TVTrackingEpisode {
  seasonNumber: number;
  episodeNumber: number;
  code: string;
  title: string;
  airDate: string;
  status: TVTrackingStatus | string;
  special: boolean;
}

export interface TVTrackingSeason {
  seasonNumber: number;
  status: TVTrackingStatus | string;
  remoteEpisodeCount: number;
  coveredCount: number;
  offlineCount: number;
  episodes: TVTrackingEpisode[];
}

export interface TVTrackingSummary {
  showId: number;
  sourceId: number;
  relativePath: string;
  provider: string;
  providerId: string;
  state: "unknown" | "ready" | "unavailable" | string;
  coverage: "unknown" | "known" | string;
  dataAt?: string;
  error?: string;
  seasons: TVTrackingSeason[];
}

export interface TVArtwork {
  id: string;
  kind: "poster" | "fanart" | "image";
  relativePath: string;
}

export interface TVEditFields {
  title: string;
  overview: string;
}

export type TVEdit = TVSelection & TVEditFields;

export interface TVMetadata {
  showId: number;
  provider: string;
  providerId: string;
  tvdbId?: string;
  imdbId?: string;
  title: string;
  originalTitle: string;
  year: number | null;
  overview: string;
  genres: string[];
  posterUrl: string;
  backdropUrl: string;
  rating: number | null;
  votes: number | null;
  status: string;
  network: string;
  cast: CastMember[];
  seasons?: (TVEditFields & { seasonNumber: number })[];
  episodes: TVEpisodeMetadata[];
  lockedFields?: string[];
  updatedAt?: string;
}


export interface TVCandidateComparison {
  local: TVMetadata;
  lockedFields: string[];
  items: Candidate[];
}

export type TVBatchTargetStatus = "executable" | "conflict" | "pending" | "running" | "succeeded" | "failed" | "needs_review";
export interface TVBatchTarget {
  id: number;
  showId: number;
  mediaItemId?: number;
  targetKind: "nfo" | "artwork";
  assetKind?: string;
  scope: "show" | "season" | "episode";
  seasonNumber?: number;
  episodeNumber?: number;
  targetPath: string;
  sourceUrl?: string;
  status: TVBatchTargetStatus;
  conflictCode?: string;
  errorCode?: string;
  willCreate?: boolean;
  reviewUrl?: string;
  metadataSaved?: boolean;
  nfoWritten?: boolean;
  imageWritten?: boolean;
}
export interface TVBatchPlan {
  id: string;
  state: string;
  sourceId: number;
  createdAt: string;
  expiresAt: string;
  executable: number;
  conflicts: number;
  targets: TVBatchTarget[];
}
export interface TVBatchJobResult {
  job: Job;
  planId: string;
  sourceId: number;
  counts: Record<string, number>;
  needsReview: boolean;
  retryEligible: boolean;
  targets: TVBatchTarget[];
}

export interface TVEpisodeMetadata {
  seasonNumber: number;
  episodeNumber: number;
  title: string;
  overview: string;
  airDate: string;
  runtimeMinutes: number | null;
  stillUrl: string;
}

export interface Job {
  scanAdded?: number;
  scanRestored?: number;
  scanMissing?: number;
  id: number;
  kind?: string;
  sourceId?: number;
  state: "queued" | "running" | "succeeded" | "failed" | "cancelled" | string;
  progressCurrent: number;
  progressTotal?: number;
  message: string;
  errorMessage: string;
  createdAt?: string;
  startedAt?: string;
  completedAt?: string;
  updatedAt?: string;
  retryCount?: number;
  maxRetries?: number;
}

export type ScanWorkStatus = "pending" | "completed" | "snoozed" | "ignored" | "failed" | "needs_review";
export type ScanWorkChangeType = "added" | "restored" | "missing" | "updated";
export type ScanWorkReason = "unmatched" | "nfo_missing" | "nfo_invalid" | "write_needs_review" | "missing";
export interface ScanWorkItem {
  id: number;
  scanId: number;
  sourceId: number;
  mediaItemId?: number;
  showId?: number;
  episodeId?: number;
  seasonNumber?: number;
  changeType: ScanWorkChangeType;
  reasons: ScanWorkReason[];
  affectedFiles: string[];
  nextAction: string;
  status: ScanWorkStatus;
  attempt: number;
  title: string;
  relativePath: string;
  missing: boolean;
  mediaKind?: "movie" | "tv" | "";
  scope?: "movie" | "show" | "episode" | "";
  createdAt: string;
  updatedAt: string;
  completedAt?: string;
}
export interface ScanWorkSummary {
  actionable: number;
  byReason: Record<string, number>;
  byChangeType: Record<string, number>;
}
export interface ScanWorkPage {
  items: ScanWorkItem[];
  total: number;
  nextCursor: number;
  summary: ScanWorkSummary;
}

export type TVJobTargetStatus = "pending" | "running" | "succeeded" | "failed" | "needs_review";
export interface TVJobTarget {
  id: number;
  kind: "season" | "episode";
  mediaItemId: number;
  episodeNumber: number;
  targetPath: string;
  status: TVJobTargetStatus;
  metadataSaved: boolean;
  nfoWritten: boolean;
  errorMessage: string;
}
export interface TVJobSummary {
  job: Job;
  showId: number;
  seasonNumber: number;
  provider: string;
  providerId: string;
  counts: Record<TVJobTargetStatus, number>;
  needsReview: boolean;
  retryEligible: boolean;
}
export interface TVJobResult extends TVJobSummary {
  targets: TVJobTarget[];
}

export interface AuditEntry {
  id: number;
  action: string;
  mediaItemId?: number;
  showId?: number;
  target: string;
  detail: string;
  outcome: "previewed" | "applied" | "recorded" | string;
  backup: string;
  recoverability: "atomic_replace_only" | "not_applicable" | string;
  createdAt: string;
}

export interface OperationsStatus {
  application: {
    name: string;
    version: string;
    commit: string;
    builtAt: string;
  };
  database: {
    ready: boolean;
    latestMigration: string;
    sizeBytes: number;
    walMode: boolean;
    journalMode: string;
  };
  cache: {
    path: string;
    available: boolean;
    writable: boolean;
    usedBytes: number;
  };
  mounts: Array<{
    id: number;
    name: string;
    available: boolean;
    writable: boolean;
    itemCount: number;
    writeBlocked: boolean;
    scanMode: string;
    scheduleEnabled: boolean;
    nextScanAt?: string;
    lastScanAt?: string;
  }>;
  providers: Array<{ id: string; configured: boolean; status: string }>;
  network: { proxyConfigured: boolean; noProxyConfigured: boolean };
  connectionTests: Record<string, ConnectionTest>;
}

export interface ConnectionTest {
  target: "tmdb" | "fanart_tv" | "proxy";
  status: "reachable" | "failed" | "not_configured";
  httpStatus?: number;
  durationMs: number;
  message: string;
  testedAt?: string;
}

export interface Metadata {
  mediaItemId: number;
  provider: string;
  providerId: string;
  title: string;
  originalTitle: string;
  year: number | null;
  overview: string;
  runtimeMinutes: number | null;
  genres: string[];
  posterUrl: string;
  backdropUrl: string;
  rating: number | null;
  votes: number | null;
  contentRating: string;
  directors: string[];
  writers: string[];
  studios: string[];
  cast: CastMember[];
  lockedFields: string[];
  updatedAt?: string;
}

export interface CastMember {
  name: string;
  role: string;
  profileUrl: string;
}

export interface Candidate {
  id: string;
  title: string;
  originalTitle: string;
  year: number | null;
  overview: string;
  posterUrl: string;
}

export interface NfoRaw {
  targetPath: string;
  content: string;
  exists: boolean;
}

export interface NfoResult {
  planId: string;
  targetPath: string;
  seasonNumber?: number;
  state: string;
  nfoWritten: boolean;
  retryable: boolean;
  indexState?: "updated" | "pending" | string;
  indexError?: string;
}

export interface NfoWriteOutcome {
  metadataSaved: boolean;
  nfoWritten: boolean;
  auditFailed?: boolean;
  results?: NfoResult[] | null;
  indexState?: "updated" | "pending" | string;
  indexError?: string;
}

export interface WritePlan {
  tvEdit?: TVEdit;
  id: string;
  mediaItemId: number;
  targetPath: string;
  original: string;
  content: string;
  metadataSaved: boolean;
  nfoWritten: boolean;
  retryable: boolean;
  state: string;
  conflict: boolean;
  willReplace: boolean;
  createdAt?: string;
  indexState?: "updated" | "pending" | string;
  indexError?: string;
}

export interface ArtworkAsset {
  kind:
    | "poster"
    | "fanart"
    | "clearlogo"
    | "clearart"
    | "discart"
    | "banner"
    | "landscape";
  candidateId?: string;
  provider?: string;
  providerAssetId?: string;
  sourceUrl: string;
  previewUrl?: string;
  language?: string;
  likes?: number;
  width?: number;
  height?: number;
  mimeType?: string;
  targetPath: string;
  conflict: boolean;
  willReplace: boolean;
}

export interface ArtworkCandidate {
  id: string;
  mediaItemId: number;
  provider: string;
  providerAssetId: string;
  kind: ArtworkAsset["kind"];
  sourceUrl: string;
  previewUrl: string;
  language: string;
  likes: number;
  width: number;
  height: number;
  mimeType: string;
}

export interface ArtworkPlan {
  id: string;
  mediaItemId: number;
  state: string;
  createdAt: string;
  assets: ArtworkAsset[];
  indexState?: "updated" | "pending" | string;
  indexError?: string;
}

export type TVArtworkKind =
  | "poster"
  | "fanart"
  | "clearlogo"
  | "logo"
  | "clearart"
  | "banner"
  | "landscape"
  | "character"
  | "season_poster"
  | "season_banner"
  | "season_landscape";

export interface TVArtworkCandidate {
  id: string;
  showId: number;
  scope: "show" | "season";
  seasonNumber?: number;
  provider: string;
  providerAssetId: string;
  kind: TVArtworkKind;
  sourceUrl: string;
  previewUrl: string;
  language: string;
  likes: number;
  width: number;
  height: number;
  mimeType: string;
}

export interface TVArtworkAsset extends Omit<ArtworkAsset, "kind"> {
  kind: TVArtworkKind;
  scope: "show" | "season";
  seasonNumber?: number;
}

export interface TVArtworkPlan {
  id: string;
  showId: number;
  state: string;
  createdAt: string;
  assets: TVArtworkAsset[];
  indexState?: "updated" | "pending" | string;
  indexError?: string;
	retryable?: boolean;
}

export interface Settings {
  movieRenamePattern?: string;
  tvRenamePattern?: string;
  tmdbApiKeyConfigured: boolean;
  fanartTvApiKeyConfigured: boolean;
  fanartTvPersonalApiKeyConfigured?: boolean;
  outboundProxyConfigured: boolean;
  tmdbLanguage: string;
  fallbackLanguage: string;
  noProxyConfigured: boolean;
  theme: "dark" | "light" | "system";
  locale: "en" | "zh-CN";
  mediaRoots: string[];
  jellyfinEnabled: boolean;
  jellyfinUrl: string;
  jellyfinApiKeyConfigured: boolean;
}

export interface SettingsUpdate {
  movieRenamePattern?: string;
  tvRenamePattern?: string;
  tmdbApiKey: string;
  clearTmdbApiKey: boolean;
  fanartTvApiKey: string;
  clearFanartTvApiKey: boolean;
  fanartTvPersonalApiKey: string;
  clearFanartTvPersonalApiKey: boolean;
  tmdbLanguage: string;
  fallbackLanguage: string;
  outboundProxy: string;
  clearOutboundProxy: boolean;
  noProxy: string;
  clearNoProxy: boolean;
  theme: "dark" | "light" | "system";
  locale: "en" | "zh-CN";
  jellyfinEnabled?: boolean;
  jellyfinUrl?: string;
  jellyfinApiKey?: string;
  clearJellyfinApiKey?: boolean;
}

export type RenameTarget = { kind: "movie"; mediaItemId: number } | TVSelection;

export interface RenamePlanItem {
  kind: string;
  reason?: string;
  mediaItemId?: number;
  currentPath: string;
  plannedPath: string;
  operation: "keep" | "rename" | "rename_dir" | "move_with_dir" | "conflict";
  conflict: boolean;
  status: string;
}

export interface RenamePlan {
  id: string;
  mediaItemId?: number;
  tvShowId?: number;
  seasonNumber?: number;
  episodeId?: number;
  pattern: string;
  state: "previewed" | "applied" | "conflicted" | "needs_review" | "partial" | "failed" | "cancelled";
  items: ReadonlyArray<RenamePlanItem>;
  warnings: ReadonlyArray<string>;
  hasConflicts: boolean;
  createdAt: string;
  appliedAt?: string;
  indexState?: "updated" | "pending" | string;
  indexError?: string;
}
