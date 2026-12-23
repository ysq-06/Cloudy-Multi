/**
 * Cloudy Multi Plugin SDK Type Definitions (API v1.3, host v1.20.0; backward-compatible with v1.0 / v1.1 / v1.2)
 *
 * Plugins run inside an isolated goja JavaScript sandbox and communicate
 * exclusively through the global `cloudy` object and exported lifecycle hooks.
 */

export type Permission =
  | 'network:http'
  | 'source:register'
  | 'storage:local'
  | 'secrets:local'
  | 'events:subscribe'
  | 'player:read'
  | 'player:control'
  | 'library:read'
  | 'library:write'
  | 'ui:notify'
  | 'ui:navigate'
  | 'ui:commands'
  | 'catalog:read'
  | 'settings:read'
  | 'lyrics:register'
  | 'importer:register'
  | 'auth:register'
  | 'ui:backdrop'
  | 'fs:media.read';

export type ErrorCode =
  | 'RATE_LIMITED'
  | 'AUTH_REQUIRED'
  | 'COPYRIGHT_RESTRICTED'
  | 'GEO_BLOCKED'
  | 'NOT_FOUND'
  | 'UPSTREAM_ERROR'
  | 'INVALID_ARGUMENT'
  | 'NOT_SUPPORTED'
  | 'ABORTED';

export interface PluginErrorShape {
  code: ErrorCode;
  message: string;
  retryAfterMs?: number;
}

export type QualityTier = 'standard' | 'high' | 'lossless' | 'hires';

export type SearchKind = 'song' | 'album' | 'artist' | 'playlist';

export interface Disposable {
  dispose(): void;
}

export interface PluginContext {
  readonly pluginId: string;
  readonly version: string;
  readonly subscriptions: {
    push(...disposables: Disposable[]): void;
  };
}

export interface ConfigOption {
  value: string;
  label: string;
}

export interface ConfigField {
  key: string;
  type: 'boolean' | 'string' | 'number' | 'select' | 'secret' | 'action' | 'file';
  label: string;
  description?: string;
  placeholder?: string;
  button?: string;
  accept?: string[];
  default?: unknown;
  options?: ConfigOption[];
}

export interface AbortSignal {
  readonly aborted: boolean;
  readonly reason?: unknown;
  addEventListener(type: 'abort', listener: (ev?: unknown) => void): void;
  removeEventListener(type: 'abort', listener: (ev?: unknown) => void): void;
}

export declare class AbortController {
  readonly signal: AbortSignal;
  abort(reason?: unknown): void;
}

export interface HttpRequestOptions {
  url: string;
  method?: 'GET' | 'POST' | 'HEAD' | 'PUT' | 'DELETE';
  query?: Record<string, string>;
  headers?: Record<string, string>;
  body?: string;
  timeoutMs?: number;
  followRedirects?: boolean;
  responseType?: 'text' | 'base64';
  signal?: AbortSignal;
}

export interface HttpResponse {
  status: number;
  headers: Record<string, string>;
  rawHeaders?: Record<string, string[]>;
  cookies?: string[];
  body: string;
  url: string;
}

export interface SourceDescriptor {
  id: string;
  name: string;
  label?: string;
  detail?: string;
  qualities?: QualityTier[];
  capabilities?: string[];
}

export interface TrackItem {
  id: string;
  name: string;
  artists: string[];
  album?: string;
  durationMs?: number;
  cover?: string;
  extra?: Record<string, string>;
}

export interface SearchPageResult {
  items: TrackItem[];
  total?: number;
  hasMore?: boolean;
}

export interface StreamRequestTrack extends TrackItem {
  source: string;
}

export interface StreamResult {
  url: string;
  format?: string;
  quality?: QualityTier;
  bitrate?: number;
  size?: number;
  expiresAt?: number;
  isPreview?: boolean;
  headers?: Record<string, string>;
}

export interface LyricWordItem {
  atMs: number;
  durationMs?: number;
  text: string;
}

export interface LyricLineItem {
  atMs: number;
  text: string;
  trans?: string;
  roma?: string;
  words?: LyricWordItem[];
}

export interface LyricResult {
  lrc?: string;
  trans?: string;
  krc?: string;
  lines?: LyricLineItem[];
}

export interface PlaylistItem {
  id: string;
  name: string;
  cover?: string;
  count?: number;
  owner?: string;
}

export interface TrackPageResult {
  items: TrackItem[];
  total?: number;
}

export interface CommentItem {
  id: string;
  user?: string;
  avatar?: string;
  content: string;
  time?: number;
  likedCount?: number;
}

export interface CommentPageResult {
  items: CommentItem[];
  total?: number;
}

export interface MusicSourceAdapter {
  search(
    query: string,
    kind: SearchKind,
    limit: number,
    offset?: number
  ): Promise<TrackItem[] | SearchPageResult> | TrackItem[] | SearchPageResult;
  getStream(track: StreamRequestTrack, quality: QualityTier): Promise<StreamResult> | StreamResult;
  getLyrics?(track: StreamRequestTrack): Promise<LyricResult | null> | LyricResult | null;
  getUserPlaylists?(): Promise<PlaylistItem[]> | PlaylistItem[];
  getPlaylistTracks?(playlist: PlaylistItem): Promise<TrackItem[]> | TrackItem[];
  getCharts?(): Promise<PlaylistItem[]> | PlaylistItem[];
  getDailySongs?(): Promise<TrackItem[] | TrackPageResult> | TrackItem[] | TrackPageResult;
  getArtistSongs?(
    artistId: string,
    limit: number,
    offset: number
  ): Promise<TrackItem[] | TrackPageResult> | TrackItem[] | TrackPageResult;
  getAlbumTracks?(albumId: string): Promise<TrackItem[] | TrackPageResult> | TrackItem[] | TrackPageResult;
  getComments?(
    track: StreamRequestTrack,
    offset: number,
    limit: number
  ): Promise<CommentItem[] | CommentPageResult> | CommentItem[] | CommentPageResult;
}

export interface LyricDescriptor {
  id: string;
  name?: string;
}

export interface LyricLookupSong {
  id: number;
  qqMid?: string;
  name: string;
  artists: string[];
  durationMs: number;
}

export interface LyricProviderAdapter {
  getLyrics(song: LyricLookupSong): Promise<LyricResult | null> | LyricResult | null;
}

export interface ImporterDescriptor {
  id: string;
  name: string;
  patterns?: string[];
}

export interface ImportedPlaylistResult {
  matched: boolean;
  source?: string;
  sourceLabel?: string;
  playlistId?: string;
  name?: string;
  cover?: string;
  tracks: TrackItem[];
}

export interface URLImporterAdapter {
  canHandle?(rawInput: string): Promise<boolean> | boolean;
  resolve(rawInput: string): Promise<ImportedPlaylistResult | null> | ImportedPlaylistResult | null;
}

export interface AuthStatusResult {
  loggedIn: boolean;
  accountName?: string;
  avatarUrl?: string;
  supportsCookie?: boolean;
  supportsQr?: boolean;
  error?: string;
}

export interface QRSessionResult {
  url: string;
  ticket: string;
  pollIntervalMs?: number;
}

export interface QRPollResult {
  done: boolean;
  status?: 'waiting' | 'scanned' | 'confirmed' | 'expired';
  accountName?: string;
  avatarUrl?: string;
  message?: string;
}

export interface AuthAdapter {
  getStatus(): Promise<AuthStatusResult> | AuthStatusResult;
  setCookie?(rawCookie: string): Promise<void> | void;
  startQrLogin?(): Promise<QRSessionResult> | QRSessionResult;
  pollQrLogin?(ticket: string): Promise<QRPollResult> | QRPollResult;
  logout?(): Promise<void> | void;
}

export interface PlayerSnapshot {
  trackId: number;
  title: string;
  artist: string;
  album: string;
  source: string;
  durationMs: number;
  positionMs: number;
  playing: boolean;
  loading: boolean;
  paused: boolean;
}

export type HostID = number | string;

export interface HostTrack {
  id: number;
  /** Exact decimal string representation of `id` (safe for 64-bit synthetic IDs beyond Number.MAX_SAFE_INTEGER). */
  idStr?: string;
  source: string;
  sourceTrackId: string;
  name: string;
  artists: string[];
  album: string;
  cover: string;
  durationMs: number;
  extra?: Record<string, string>;
}

export interface HostPlaylist {
  id: number;
  /** Exact decimal string representation of `id`. */
  idStr?: string;
  source: string;
  sourceId: string;
  name: string;
  cover: string;
  trackCount: number;
  owner: string;
  local: boolean;
}

export interface HostSourceInfo {
  id: string;
  name: string;
  type: 'builtin' | 'lx' | 'plugin';
  active: boolean;
}

export interface HostLyricLine {
  atMs: number;
  text: string;
  trans?: string;
  roma?: string;
}

export interface HostRoute {
  page:
    | 'home'
    | 'daily'
    | 'qq_daily'
    | 'charts'
    | 'playlist'
    | 'search'
    | 'fm'
    | 'artist'
    | 'album'
    | 'user'
    | 'podcast'
    | 'podcasts'
    | 'downloads'
    | 'recent'
    | 'cloud'
    | 'style'
    | 'local'
    | 'week'
    | 'history_daily'
    | string;
  id?: number;
  idStr?: string;
  query?: string;
  kind?: SearchKind | 'user' | 'podcast' | string;
}

export interface HostSettingsSnapshot {
  appearance: 'light' | 'dark' | 'system' | string;
  dark: boolean;
  quality: string;
  qqQuality: string;
  searchSource: string;
  homeDailyMode: string;
  crossSourceFallback: boolean;
  lyricFurigana: boolean;
}

export interface HostAppInfo {
  name: string;
  version: string;
  apiVersion: string;
  platform: string;
  arch: string;
  locale: string;
}

export interface PlayerQueueSnapshot {
  index: number;
  items: HostTrack[];
}

export type PlayMode = 'order' | 'loop' | 'one' | 'shuffle';

export interface CatalogSearchOptions {
  query: string;
  source?: string;
  kind?: SearchKind | 'user' | 'podcast' | string;
  limit?: number;
  offset?: number;
}

export interface CatalogSearchResult {
  items: HostTrack[];
  total: number;
}

export interface PluginCommandDescriptor {
  id: string;
  title: string;
  description?: string;
}

export interface PluginTrackActionDescriptor {
  id: string;
  label: string;
}

export type BackdropTarget = 'home' | 'nowplaying';
export type BackdropKind = 'image' | 'video' | 'shader';
export type BackdropFit = 'cover' | 'contain';

export interface BackdropContribution {
  id: string;
  name: string;
  description?: string;
  targets?: BackdropTarget[];
}

export interface HostBackdropSpec {
  id: string;
  targets: BackdropTarget[];
  kind: BackdropKind;
  /** Absolute media path strictly inside user-allowed directories (for image/video). */
  path?: string;
  /** Optional fallback image/GIF path used when ffmpeg is unavailable for video. */
  previewPath?: string;
  /** GPU shader source (<= 32 KiB) compiled by the host (for shader). */
  shaderSource?: string;
  /** Opacity clamped to [0.05, 1.0] (default 0.85). */
  opacity?: number;
  /** Dark scrim veil clamped to [0.0, 0.9] (default 0.2). */
  dim?: number;
  /** Target decode/animation FPS clamped to [1, 30] (default 24). */
  fps?: number;
  /** Fit mode ('cover' | 'contain', default 'cover'). */
  fit?: BackdropFit;
  pauseWhenAudioPaused?: boolean;
}

export interface WorkshopItem {
  id: string;
  title: string;
  type: string;
  dir: string;
  filePath?: string;
  previewPath?: string;
  scenePkgPath?: string;
  hasScenePkg?: boolean;
  /** Reserved. Current workshop scans do not probe scene media or dimensions. */
  sceneMediaKind?: 'video' | 'image' | 'none';
  sceneWidth?: number;
  sceneHeight?: number;
  tags?: string[];
}

export interface RegistryEntry {
  id: string;
  name: string;
  version: string;
  apiVersion?: string;
  description?: string;
  author?: string;
  license?: string;
  homepage?: string;
  repository?: string;
  publishedAt?: string;
  engines?: { cloudy?: string };
  downloadUrl: string;
  /** Integrity digest of the ZIP archive against the index entry only; does NOT attest safety. */
  sha256: string;
  /** Optional Ed25519 signature over the raw ZIP. Only host verification establishes signer identity. */
  signature?: string;
  deprecated?: boolean;
  deprecatedReason?: string;
  revoked?: boolean;
  revokedReason?: string;
  permissions?: Permission[];
  sources?: string[];
}

export interface CloudyHostAPI {
  readonly apiVersion: '1.0' | '1.1' | '1.2' | '1.3';
  readonly hostVersion: string;
  readonly capabilities: {
    has(name: string): boolean;
    list(): string[];
  };
  readonly http: {
    request(options: HttpRequestOptions): Promise<HttpResponse>;
  };
  readonly crypto: {
    md5(text: string): string;
    sha256(text: string): string;
    hmacSha256(key: string, message: string): string;
    base64Encode(text: string): string;
    base64Decode(encoded: string): string;
    hexEncode(text: string): string;
    hexDecode(hexText: string): string;
    aesEncrypt(plain: string, key: string, iv?: string, mode?: 'cbc' | 'ecb'): string;
    aesDecrypt(cipherBase64: string, key: string, iv?: string, mode?: 'cbc' | 'ecb'): string;
    zlibInflate(base64Data: string): string;
    gzipDecompress(base64Data: string): string;
    xorBase64(plain: string, key: string): string;
    randomHex(bytes?: number): string;
    krcDecode(raw: string): string;
  };
  readonly storage: {
    get<T = unknown>(key: string): T | undefined;
    set(key: string, value: unknown): void;
    delete(key: string): void;
    keys(): string[];
    clear(): void;
  };
  readonly secrets: {
    get(key: string): string | undefined;
    has(key: string): boolean;
    set(key: string, value: string): void;
    delete(key: string): void;
    keys(): string[];
  };
  readonly cache: {
    get<T = unknown>(key: string): T | undefined;
    set(key: string, value: unknown, ttlMs?: number): void;
    delete(key: string): void;
    clear(): void;
  };
  readonly config: {
    get<T = unknown>(key: string, fallback?: T): T;
    all(): Record<string, unknown>;
    onChange(cb: (config: Record<string, unknown>) => void): Disposable;
  };
  readonly events: {
    on<T = unknown>(event: string, handler: (payload: T, eventName: string) => void): Disposable;
    emit(event: string, payload?: unknown): void;
  };
  readonly timers: {
    setTimeout(fn: () => void, delayMs: number): Disposable;
    setInterval(fn: () => void, intervalMs: number): Disposable;
    clear(disposable: Disposable): void;
  };
  readonly sources: {
    register(descriptor: SourceDescriptor, adapter: MusicSourceAdapter): Disposable;
  };
  readonly lyrics: {
    registerProvider(descriptor: LyricDescriptor, adapter: LyricProviderAdapter): Disposable;
  };
  readonly importers: {
    register(descriptor: ImporterDescriptor, adapter: URLImporterAdapter): Disposable;
  };
  readonly auth: {
    register(sourceId: string, adapter: AuthAdapter): Disposable;
  };
  readonly player: {
    getCurrentTrack(): PlayerSnapshot | null;
    getState(): PlayerSnapshot;
    onTrackChange(cb: (snapshot: PlayerSnapshot) => void): Disposable;
    onStateChange(cb: (snapshot: PlayerSnapshot) => void): Disposable;
    getQueue(): PlayerQueueSnapshot;
    getVolume(): number;
    getPlayMode(): PlayMode | string;
    getLyrics(): HostLyricLine[];
    onQueueChange(cb: (queueLength: number) => void): Disposable;
    play(): void;
    pause(): void;
    togglePlay(): void;
    next(): void;
    prev(): void;
    seek(positionMs: number): void;
    setVolume(volume: number): void;
    setShuffle(enabled: boolean): void;
    cycleRepeat(): void;
    jumpTo(index: number): void;
    playTracks(tracks: HostTrack[], startIndex?: number): void;
    addToQueue(tracks: HostTrack[]): number;
  };
  readonly library: {
    getPlaylists(): HostPlaylist[];
    getLocalPlaylists(): HostPlaylist[];
    getLocalPlaylistTracks(playlistId: HostID): HostTrack[];
    getRecentTracks(limit?: number): HostTrack[];
    isLiked(trackId: HostID): boolean;
    createLocalPlaylist(name: string): HostPlaylist;
    addToLocalPlaylist(playlistId: HostID, tracks: HostTrack[]): number;
    removeFromLocalPlaylist(playlistId: HostID, trackIds: HostID[]): number;
    deleteLocalPlaylist(playlistId: HostID): void;
  };
  readonly catalog: {
    getSources(): HostSourceInfo[];
    search(options: CatalogSearchOptions): Promise<CatalogSearchResult>;
    resolveTrack(trackId: HostID): HostTrack | null;
  };
  readonly ui: {
    toast(message: string): void;
    getRoute(): HostRoute;
    navigate(route: HostRoute): void;
    setNowPlaying(open: boolean): void;
    registerCommand(
      descriptor: PluginCommandDescriptor,
      handler: () => unknown | Promise<unknown>
    ): Disposable;
    registerTrackAction(
      descriptor: PluginTrackActionDescriptor,
      handler: (track: HostTrack) => unknown | Promise<unknown>
    ): Disposable;
    setBackdrop(spec: HostBackdropSpec): Disposable;
    clearBackdrop(id?: string): void;
  };
  readonly fs: {
    scanWorkshop(rootDir: string): WorkshopItem[];
    /** Requires fs:media.read. Accepts a single media file or directory within authorized roots. */
    scanLocalMedia(path: string): WorkshopItem[];
  };
  readonly settings: {
    getSnapshot(): HostSettingsSnapshot;
  };
  readonly app: {
    getInfo(): HostAppInfo;
  };
  readonly log: {
    log(...args: unknown[]): void;
    info(...args: unknown[]): void;
    warn(...args: unknown[]): void;
    error(...args: unknown[]): void;
  };
}

declare const cloudy: CloudyHostAPI;
