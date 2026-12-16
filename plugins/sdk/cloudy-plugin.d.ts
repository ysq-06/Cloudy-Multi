/**
 * Cloudy Multi Plugin SDK Type Definitions (API v1.0)
 *
 * Plugins run inside an isolated goja JavaScript sandbox and communicate
 * exclusively through the global `cloudy` object and exported lifecycle hooks.
 */

export type Permission =
  | 'network:http'
  | 'source:register'
  | 'storage:local'
  | 'events:subscribe';

export type QualityTier = 'standard' | 'high' | 'lossless';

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

export interface HttpRequestOptions {
  url: string;
  method?: 'GET' | 'POST' | 'HEAD' | 'PUT' | 'DELETE';
  query?: Record<string, string>;
  headers?: Record<string, string>;
  body?: string;
  timeoutMs?: number;
}

export interface HttpResponse {
  status: number;
  headers: Record<string, string>;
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

export interface StreamRequestTrack extends TrackItem {
  source: string;
}

export interface StreamResult {
  url: string;
  format?: string;
  quality?: QualityTier;
  headers?: Record<string, string>;
}

export interface LyricResult {
  lrc?: string;
  trans?: string;
  krc?: string;
  lines?: Array<{
    atMs: number;
    text: string;
    trans?: string;
  }>;
}

export interface PlaylistItem {
  id: string;
  name: string;
  cover?: string;
  count?: number;
  owner?: string;
}

export interface MusicSourceAdapter {
  search(query: string, kind: SearchKind, limit: number): Promise<TrackItem[]> | TrackItem[];
  getStream(track: StreamRequestTrack, quality: QualityTier): Promise<StreamResult> | StreamResult;
  getLyrics?(track: StreamRequestTrack): Promise<LyricResult | null> | LyricResult | null;
  getUserPlaylists?(): Promise<PlaylistItem[]> | PlaylistItem[];
  getPlaylistTracks?(playlist: PlaylistItem): Promise<TrackItem[]> | TrackItem[];
}

export interface CloudyHostAPI {
  readonly apiVersion: '1.0';
  readonly hostVersion: string;
  readonly http: {
    request(options: HttpRequestOptions): Promise<HttpResponse>;
  };
  readonly crypto: {
    md5(text: string): string;
    sha256(text: string): string;
    base64Encode(text: string): string;
    base64Decode(encoded: string): string;
    xorBase64(plain: string, key: string): string;
    randomHex(bytes?: number): string;
    krcDecode(raw: string): string;
  };
  readonly storage: {
    get<T = unknown>(key: string): T | undefined;
    set(key: string, value: unknown): void;
    delete(key: string): void;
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
  readonly log: {
    log(...args: unknown[]): void;
    info(...args: unknown[]): void;
    warn(...args: unknown[]): void;
    error(...args: unknown[]): void;
  };
}

declare const cloudy: CloudyHostAPI;
