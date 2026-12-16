# Cloudy Multi Mobile Core Loopback API Contract (`v1.04`)

- **Binary**: `libcloudycore.so` (`GOOS=linux GOARCH=arm64 CGO_ENABLED=0 -tags mobile`)
- **Env Inputs**:
  - `CLOUDY_DATA_DIR`: Writable app files directory (e.g. `context.filesDir.absolutePath`). Defaults to OS temp dir if unset.
  - `CLOUDY_AUTH_TOKEN`: Required shared secret sent via `X-Auth-Token` header on all `/api/*` HTTP requests.
  - `CLOUDY_LISTEN`: Listen address, default `127.0.0.1:0`.
- **Stdout Ready Line**: Single JSON line printed immediately upon bind:
  `{"port":12345,"version":"1.04"}`
- **Auth Middleware**: Every `/api/*` route checks `r.Header.Get("X-Auth-Token") == expectedToken`; returns HTTP `401` JSON `{"error":"unauthorized"}` if invalid.
- **Error Envelope**: Non-2xx responses return `{"error":"<human-readable message>","code":"<optional>"}`.

---

## Data Models

### `Track`
```json
{
  "id": 186016,
  "name": "晴天",
  "artists": "周杰伦",
  "album": "叶惠美",
  "picUrl": "https://...",
  "durationMs": 269000,
  "source": "netease",
  "fee": 8,
  "playable": true
}
```
> Note: `source` is `"netease"` (positive `id`) or `"qq"` (negative synthetic `id`).

### `Playlist`
```json
{
  "id": 3136952023,
  "name": "私人雷达",
  "coverUrl": "https://...",
  "trackCount": 30,
  "playCount": 123456,
  "source": "netease",
  "description": "...",
  "tracks": []
}
```

### `StreamInfo`
```json
{
  "url": "https://...",
  "format": "flac",
  "level": "lossless",
  "sourceId": "lx-1",
  "sourceName": "栖弦Dev1.1.2",
  "alternate": true
}
```

### `LyricLine`
```json
{
  "timeMs": 12340,
  "text": "故事的小黄花",
  "trans": ""
}
```

### `LXEntryView`
```json
{
  "id": "lx-1",
  "name": "栖弦Dev1.1.2",
  "baseUrl": "",
  "isJsBridge": true,
  "enabled": true,
  "platforms": ["netease", "qq"],
  "health": {
    "checking": false,
    "checked": true,
    "ok": true,
    "label": "畅通(网易/QQ) 45ms",
    "resolvedUrl": ""
  }
}
```

### `MobileSettings`
```json
{
  "quality": "exhigh",
  "qqQuality": "exhigh",
  "searchSource": "all",
  "crossSourceFallback": true,
  "dimVipTracks": true,
  "lxSourceEnabled": false,
  "lxManualHealthCheck": false,
  "lxQualityBestMatch": false,
  "lxMirrorUrl": "",
  "sourceOrder": ["netease", "qq"]
}
```

### `AuthStatus`
```json
{
  "neteaseSignedIn": false,
  "neteaseUid": 0,
  "neteaseNickname": "",
  "neteaseAvatar": "",
  "qqSignedIn": false
}
```

---

## Endpoints

### System
- `GET /api/health` -> `{"ok":true,"version":"1.04"}`

### Discovery & Search
- `GET /api/search?q=<query>&mode=all|netease|qq&limit=30&offset=0` -> `{"tracks":[Track],"total":120}`
- `GET /api/suggest?q=<query>` -> `{"queries":["晴天","晴天 周杰伦"]}`
- `GET /api/charts` -> `{"playlists":[Playlist]}`
- `GET /api/featured` -> `{"playlists":[Playlist],"guestNotice":"..."}`
- `GET /api/playlist?id=<int64>` -> `Playlist` (including `tracks`)

### Playback & Lyrics
- `GET /api/stream?id=<int64>&level=<standard|higher|exhigh|lossless|hires>` -> `StreamInfo`
- `POST /api/stream/skip?id=<int64>` -> `{"skippedName":"QQ 音乐","reset":false}`
- `GET /api/lyrics?id=<int64>` -> `{"lines":[LyricLine]}`

### Local Aggregated Playlists
- `GET /api/local-playlists` -> `{"playlists":[Playlist]}`
- `POST /api/local-playlists/{id}/tracks` body: `Track` -> `{"added":1}`
- `DELETE /api/local-playlists/{id}/tracks/{trackId}` -> `{"ok":true}`

### Settings & LX Custom Sources
- `GET /api/settings` -> `MobileSettings`
- `PUT /api/settings` body: `MobileSettings` -> `MobileSettings`
- `GET /api/lx/sources` -> `{"sourceOrder":["netease","qq"],"entries":[LXEntryView],"mirrors":["https://gh.llkk.cc/",...]}`
- `POST /api/lx/import-file` body: `{"name":"a.js","content":"..."}` -> `{"imported":1,"entries":[LXEntryView]}`
- `POST /api/lx/import-url` body: `{"url":"https://..."}` -> `{"imported":1,"usedUrl":"...","entries":[LXEntryView]}`
- `GET /api/lx/export` -> raw JSON download (`ExportBundle`)
- `POST /api/lx/reorder` body: `{"sourceOrder":["lx-1","netease","qq"]}` -> `{"sourceOrder":[...]}`
- `POST /api/lx/toggle` body: `{"id":"lx-1","enabled":true}` -> `{"ok":true}`
- `DELETE /api/lx/sources/{id}` -> `{"ok":true}`
- `POST /api/lx/health` -> `{"okCount":2,"total":3,"entries":[LXEntryView]}`
- `POST /api/lx/health/{id}` -> `{"entry":LXEntryView}`

### Authentication
- `GET /api/auth/status` -> `AuthStatus`
- `POST /api/auth/netease/qr` -> `{"key":"...","url":"https://music.163.com/login?codekey=..."}`
- `GET /api/auth/netease/qr/poll?key=<key>` -> `{"code":801,"message":"等待扫码","status":AuthStatus}` (`800` expired, `801` waiting, `802` confirming, `803` signed in)
- `POST /api/auth/netease/cookie` body: `{"cookie":"MUSIC_U=..."}` -> `AuthStatus`
- `POST /api/auth/netease/logout` -> `AuthStatus`
- `POST /api/auth/qq/cookie` body: `{"cookie":"uin=...; qm_keyst=..."}` -> `AuthStatus`
- `POST /api/auth/qq/logout` -> `AuthStatus`
