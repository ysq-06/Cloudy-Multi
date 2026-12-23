// Cloudy 1.5.5 upstream-compatible fnOS Music (飞牛音乐) plugin
// Protocol reference: Raduap/FN-Music-Apple (/music/api/v1)

const SIGN_PREFIX = "NDzZTVxnRKP8Z0jXg1VAMonaG8akvh";
const SIGN_KEY = "6D5602D4-A342-4799-A0F0-BB795E7167D0";
const UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36";

const trackTypeCache = {};
let lastLoginStatus = "";
let ignoredSettingToken = "";
let reloginInFlight = null;

function encodeUtf8Bytes(str) {
  const s = String(str || "");
  const bytes = [];
  for (let i = 0; i < s.length; i++) {
    let code = s.charCodeAt(i);
    if (code < 0x80) {
      bytes.push(code);
    } else if (code < 0x800) {
      bytes.push(0xc0 | (code >> 6), 0x80 | (code & 0x3f));
    } else if (code >= 0xd800 && code <= 0xdbff && i + 1 < s.length) {
      const low = s.charCodeAt(++i);
      const cp = 0x10000 + (((code - 0xd800) << 10) | (low - 0xdc00));
      bytes.push(
        0xf0 | (cp >> 18),
        0x80 | ((cp >> 12) & 0x3f),
        0x80 | ((cp >> 6) & 0x3f),
        0x80 | (cp & 0x3f)
      );
    } else {
      bytes.push(0xe0 | (code >> 12), 0x80 | ((code >> 6) & 0x3f), 0x80 | (code & 0x3f));
    }
  }
  return bytes;
}

const SHA256_K = [
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2
];

function rotr(x, n) {
  return (x >>> n) | (x << (32 - n));
}

function sha256Hex(str) {
  const bytes = encodeUtf8Bytes(str);
  const bitLen = bytes.length * 8;
  bytes.push(0x80);
  while ((bytes.length % 64) !== 56) bytes.push(0);
  const hi = Math.floor(bitLen / 0x100000000);
  const lo = bitLen >>> 0;
  bytes.push((hi >>> 24) & 0xff, (hi >>> 16) & 0xff, (hi >>> 8) & 0xff, hi & 0xff);
  bytes.push((lo >>> 24) & 0xff, (lo >>> 16) & 0xff, (lo >>> 8) & 0xff, lo & 0xff);

  const H = [
    0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a,
    0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19
  ];
  const W = new Array(64);
  for (let off = 0; off < bytes.length; off += 64) {
    for (let i = 0; i < 16; i++) {
      const j = off + i * 4;
      W[i] = ((bytes[j] << 24) | (bytes[j + 1] << 16) | (bytes[j + 2] << 8) | bytes[j + 3]) >>> 0;
    }
    for (let i = 16; i < 64; i++) {
      const s0 = rotr(W[i - 15], 7) ^ rotr(W[i - 15], 18) ^ (W[i - 15] >>> 3);
      const s1 = rotr(W[i - 2], 17) ^ rotr(W[i - 2], 19) ^ (W[i - 2] >>> 10);
      W[i] = (W[i - 16] + s0 + W[i - 7] + s1) >>> 0;
    }
    let a = H[0], b = H[1], c = H[2], d = H[3], e = H[4], f = H[5], g = H[6], h = H[7];
    for (let i = 0; i < 64; i++) {
      const S1 = rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25);
      const ch = (e & f) ^ ((~e) & g);
      const temp1 = (h + S1 + ch + SHA256_K[i] + W[i]) >>> 0;
      const S0 = rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22);
      const maj = (a & b) ^ (a & c) ^ (b & c);
      const temp2 = (S0 + maj) >>> 0;
      h = g; g = f; f = e; e = (d + temp1) >>> 0;
      d = c; c = b; b = a; a = (temp1 + temp2) >>> 0;
    }
    H[0] = (H[0] + a) >>> 0; H[1] = (H[1] + b) >>> 0;
    H[2] = (H[2] + c) >>> 0; H[3] = (H[3] + d) >>> 0;
    H[4] = (H[4] + e) >>> 0; H[5] = (H[5] + f) >>> 0;
    H[6] = (H[6] + g) >>> 0; H[7] = (H[7] + h) >>> 0;
  }
  let hex = "";
  for (let i = 0; i < 8; i++) {
    hex += ("00000000" + H[i].toString(16)).slice(-8);
  }
  return hex;
}

function md5Hex(s) {
  return String(host.crypto.md5(String(s || "")) || "").toLowerCase();
}

function toQuery(params) {
  if (!params) return "";
  const parts = [];
  const keys = Object.keys(params);
  for (let i = 0; i < keys.length; i++) {
    const k = keys[i];
    const v = params[k];
    if (v !== undefined && v !== null && String(v) !== "undefined" && String(v) !== "null") {
      parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(String(v)));
    }
  }
  return parts.join("&");
}

function normalizeBase(input) {
  let u = String(input || "").trim();
  if (!u) return "";
  if (!/^https?:\/\//i.test(u)) u = "http://" + u;
  u = u.replace(/\/+$/, "");
  if (!/\/music$/i.test(u)) u += "/music";
  return u;
}

function extractPathname(base, path) {
  const full = base + path;
  const m = full.match(/^https?:\/\/[^/?#]+(\/[^?#]*)?/i);
  return (m && m[1]) || "/";
}

function sortedQueryPayload(queryObj) {
  if (!queryObj) return "";
  const keys = Object.keys(queryObj).sort();
  const pairs = [];
  for (let i = 0; i < keys.length; i++) {
    const k = keys[i];
    const v = queryObj[k];
    if (v === undefined || v === null) continue;
    const vs = String(v);
    if (vs === "undefined" || vs === "null") continue;
    pairs.push(k + "=" + vs);
  }
  return pairs.join("&");
}

function buildAuthx(method, pathname, queryObj, bodyStr) {
  const payload = String(method || "GET").toUpperCase() === "GET"
    ? md5Hex(sortedQueryPayload(queryObj))
    : md5Hex(bodyStr || "");
  const nonce = String(Math.floor(Math.random() * 900000) + 100000);
  const ts = String(Date.now());
  const sign = md5Hex([SIGN_PREFIX, pathname, nonce, ts, payload, SIGN_KEY].join("_"));
  return "nonce=" + nonce + "&timestamp=" + ts + "&sign=" + sign;
}

async function getServer() {
  try {
    return normalizeBase(await host.setting("server"));
  } catch (_) {
    return "";
  }
}

async function getSettingSafe(key) {
  try {
    return String((await host.setting(key)) || "").trim();
  } catch (_) {
    return "";
  }
}

async function getToken() {
  try {
    if (host.secrets && typeof host.secrets.get === "function") {
      const sec = await host.secrets.get("token");
      if (sec && String(sec).trim()) return String(sec).trim();
    }
  } catch (_) {}
  try {
    if (host.storage && typeof host.storage.get === "function") {
      const st = await host.storage.get("token");
      if (st && String(st).trim()) return String(st).trim();
    }
  } catch (_) {}
  const settingVal = await getSettingSafe("token");
  if (settingVal) {
    let ignored = ignoredSettingToken;
    if (!ignored && host.storage && typeof host.storage.get === "function") {
      try {
        const storedIgnored = await host.storage.get("fnos_ignored_token");
        if (storedIgnored) {
          ignored = String(storedIgnored).trim();
          ignoredSettingToken = ignored;
        }
      } catch (_) {}
    }
    if (!ignored || settingVal !== ignored) {
      return settingVal;
    }
  }
  return "";
}

function emitAccountChanged() {
  if (host.emit && typeof host.emit === "function") {
    try { host.emit("accountChanged", null); } catch (_) {}
  }
}

async function saveToken(tok) {
  const val = String(tok || "").trim();
  if (val) {
    ignoredSettingToken = "";
    if (host.storage && typeof host.storage.remove === "function") {
      try { await host.storage.remove("fnos_ignored_token"); } catch (_) {}
    }
  }
  if (host.secrets && typeof host.secrets.set === "function") {
    try { await host.secrets.set("token", val); } catch (_) {}
  }
  if (host.storage && typeof host.storage.set === "function") {
    try { await host.storage.set("token", val); } catch (_) {}
  }
  emitAccountChanged();
}

async function getDeviceId() {
  try {
    if (host.storage && typeof host.storage.get === "function") {
      const saved = await host.storage.get("fnos_device_id");
      if (saved && String(saved).trim()) return String(saved).trim();
    }
  } catch (_) {}
  const id = md5Hex("cloudy-fnos-" + Date.now() + "-" + Math.random());
  try {
    if (host.storage && typeof host.storage.set === "function") {
      await host.storage.set("fnos_device_id", id);
    }
  } catch (_) {}
  return id;
}

async function setLoginStatus(msg) {
  const text = String(msg || "").trim();
  lastLoginStatus = text;
  if (host.storage && typeof host.storage.set === "function") {
    try { await host.storage.set("fnos_login_status", text); } catch (_) {}
  }
}

async function getLoginStatus() {
  if (host.storage && typeof host.storage.get === "function") {
    try {
      const saved = await host.storage.get("fnos_login_status");
      if (saved && String(saved).trim()) return String(saved).trim();
    } catch (_) {}
  }
  return lastLoginStatus;
}

async function rawCall(base, path, opts) {
  const o = opts || {};
  const method = String(o.method || "GET").toUpperCase();
  const query = o.query || null;
  const qs = toQuery(query);
  const url = base + path + (qs ? "?" + qs : "");
  const pathname = extractPathname(base, path);
  const bodyStr = o.body ? JSON.stringify(o.body) : "";
  const headers = {
    "User-Agent": UA,
    "authx": buildAuthx(method, pathname, query, bodyStr)
  };
  if (bodyStr) headers["Content-Type"] = "application/json";
  const tok = o.token !== undefined ? o.token : (await getToken());
  if (tok) headers["Cookie"] = "music-token=" + tok;

  const res = await fetch(url, {
    method,
    headers,
    body: bodyStr || undefined,
    signal: o.signal
  });
  let json = null;
  try {
    json = await res.json();
  } catch (_) {
    throw new Error("飞牛音乐服务响应异常 (HTTP " + res.status + ")");
  }
  return { status: res.status, json };
}

async function passwordLogin(base, username, password, signal) {
  const deviceId = await getDeviceId();
  const { status, json } = await rawCall(base, "/api/v1/user/password-login", {
    method: "POST",
    body: {
      username: String(username || "").trim(),
      password: sha256Hex(String(password || "")),
      deviceId
    },
    token: "",
    signal
  });
  if (!json) {
    throw new Error("飞牛音乐登录异常 (HTTP " + status + ")");
  }
  if (Number(json.code) !== 0) {
    throw new Error(json.msg || "飞牛音乐账号或密码错误 (" + json.code + ")");
  }
  const data = json.data || {};
  const tok = String(data.userToken || "").trim();
  if (!tok) {
    throw new Error("飞牛音乐登录成功但未返回 userToken");
  }
  await saveToken(tok);
  const u = data.user || {};
  const displayName = String(u.nickname || u.username || u.name || username || "飞牛用户").trim();
  if (host.storage && typeof host.storage.set === "function") {
    try { await host.storage.set("fnos_user", displayName); } catch (_) {}
  }
  await setLoginStatus("已登录：" + displayName + " [账密登录]");
  return { id: String(u.guid || u.id || username || "fnos"), name: displayName };
}

async function silentRelogin(base, signal) {
  if (reloginInFlight) return reloginInFlight;
  reloginInFlight = (async () => {
    const username = await getSettingSafe("username");
    const password = await getSettingSafe("password");
    if (!username || !password) return false;
    try {
      await passwordLogin(base, username, password, signal);
      return true;
    } catch (_) {
      return false;
    }
  })().finally(() => {
    reloginInFlight = null;
  });
  return reloginInFlight;
}

async function apiCall(path, opts) {
  const base = await getServer();
  if (!base) throw new Error("请先在插件设置中填写飞牛 NAS 地址");
  let { json } = await rawCall(base, path, opts);
  if (json && Number(json.code) === 99999) {
    const ok = await silentRelogin(base, opts && opts.signal);
    if (ok) {
      ({ json } = await rawCall(base, path, opts));
    }
  }
  if (!json || Number(json.code) !== 0) {
    throw new Error((json && json.msg) || "飞牛音乐接口请求失败");
  }
  return json.data || {};
}

function cleanCover(v) {
  const s = String(v || "").trim();
  return /^[a-z]+_/i.test(s) ? s : "";
}

function coverUrl(base, coverId, size) {
  const cid = cleanCover(coverId);
  if (!base || !cid) return "";
  return base + "/api/v1/static/cover?" + toQuery({ coverId: cid, size: size || 600 });
}

function inferStreamType(codec, path) {
  let ext = String(codec || "").toLowerCase().trim();
  if (!ext && path && String(path).indexOf(".") >= 0) {
    ext = String(path).split(".").pop().toLowerCase().trim();
  }
  if (ext === "flac" || ext === "mp3" || ext === "ogg" || ext === "wav" || ext === "m4a" || ext === "aac") {
    return ext;
  }
  if (ext === "mp4" || ext === "alac") return "m4a";
  return "mp3";
}

function mapTrack(base, j) {
  if (!j || !j.guid) return null;
  const id = String(j.guid);
  const spec = j.audioSpec || {};
  trackTypeCache[id] = inferStreamType(spec.codec, spec.path);

  const album = j.album || {};
  const albumId = album.guid ? String(album.guid) : "";
  const coverId = cleanCover(j.coverId) || cleanCover(album.coverId);
  const artistList = Array.isArray(j.artists) ? j.artists : [];
  const artists = artistList
    .filter((a) => a && a.name)
    .map((a) => ({ id: a.guid ? String(a.guid) : undefined, name: String(a.name) }));

  return {
    id,
    name: String(j.title || "未知歌曲"),
    artists,
    album: {
      id: albumId || undefined,
      name: String(album.name || ""),
      imageUrl: coverUrl(base, coverId, 600)
    },
    duration: Number(j.duration || 0)
  };
}

function mapAlbum(base, j) {
  if (!j || !j.guid) return null;
  const artistList = Array.isArray(j.artists) ? j.artists : [];
  const artists = artistList
    .filter((a) => a && a.name)
    .map((a) => ({ id: a.guid ? String(a.guid) : undefined, name: String(a.name) }));
  return {
    id: String(j.guid),
    name: String(j.name || "未知专辑"),
    imageUrl: coverUrl(base, j.coverId, 600),
    artists,
    released: String(j.releaseDate || ""),
    trackCount: Number(j.trackCount || 0)
  };
}

function mapArtist(base, j) {
  if (!j || !j.guid) return null;
  return {
    id: String(j.guid),
    name: String(j.name || "未知歌手"),
    imageUrl: coverUrl(base, j.coverId, 500),
    albumCount: Number(j.albumCount || 0),
    trackCount: Number(j.trackCount || 0)
  };
}

function mapPlaylist(base, j) {
  if (!j || !j.guid) return null;
  return {
    id: String(j.guid),
    name: String(j.name || "未命名歌单"),
    imageUrl: coverUrl(base, j.coverId, 600),
    trackCount: Number(j.trackCount || 0)
  };
}

async function signInByWeb(base) {
  if (!base.startsWith("https://")) {
    throw new Error("网页登录仅支持 HTTPS 地址，局域网 HTTP 请填写用户名与密码");
  }
  await setLoginStatus("正在打开飞牛音乐网页登录窗口...");
  host.signInPrompt({
    text: "请在弹出的网页窗口中登录飞牛音乐（支持 fnOS NAS OAuth）"
  });
  const res = await host.webSignIn({
    url: base + "/",
    cookiesOf: base + "/api/v1/user/info",
    until: ["music-token"],
    userAgent: UA
  });
  const raw = (res && res.cookie) || "";
  const m = raw.match(/(?:^|;\s*)music-token=([^;]+)/);
  const tok = m && m[1] ? String(m[1]).trim() : "";
  if (!tok) {
    await setLoginStatus("网页窗口登录失败：未获取到 music-token");
    throw new Error("未获取到飞牛 music-token");
  }
  await saveToken(tok);
  await setLoginStatus("已登录 [网页窗口]");
  return (await account()) || { id: "fnos", name: "飞牛音乐已登录" };
}

export async function account() {
  const tok = await getToken();
  if (!tok) return null;
  const server = await getServer();
  let name = "";
  try {
    if (host.storage && typeof host.storage.get === "function") {
      const saved = await host.storage.get("fnos_user");
      if (saved && String(saved).trim()) name = String(saved).trim();
    }
  } catch (_) {}
  if (!name) name = await getSettingSafe("username");
  return {
    id: name || "fnos",
    name: (name || "飞牛音乐") + (server ? "" : "（待填地址）")
  };
}

export async function signIn(arg) {
  const signal = arg && arg.signal;
  const base = await getServer();
  if (!base) {
    await setLoginStatus("登录失败：请先填写飞牛 NAS 地址");
    throw new Error("请先在插件设置填写飞牛 NAS 地址");
  }
  const username = await getSettingSafe("username");
  const password = await getSettingSafe("password");
  if (username && password) {
    return await passwordLogin(base, username, password, signal);
  }
  return await signInByWeb(base);
}

export async function signOut() {
  if (host.secrets && typeof host.secrets.remove === "function") {
    try { await host.secrets.remove("token"); } catch (_) {}
  }
  if (host.storage && typeof host.storage.remove === "function") {
    try { await host.storage.remove("token"); } catch (_) {}
    try { await host.storage.remove("fnos_user"); } catch (_) {}
  }
  const settingVal = await getSettingSafe("token");
  if (settingVal) {
    ignoredSettingToken = settingVal;
    if (host.storage && typeof host.storage.set === "function") {
      try { await host.storage.set("fnos_ignored_token", settingVal); } catch (_) {}
    }
  }
  await setLoginStatus("已退出登录并清除凭据");
  emitAccountChanged();
}

export async function action({ key }) {
  if (key === "checkStatus") {
    const server = await getServer();
    const acct = await account();
    const status = await getLoginStatus();
    if (acct) {
      return "已登录：" + acct.name + "（地址：" + (server || "未设置") + "）" + (status ? " · " + status : "");
    }
    return "当前未登录（地址：" + (server || "未设置") + "）" + (status ? " · " + status : "，请填写账密或 Token 后登录");
  }
  if (key === "testConnection") {
    const base = await getServer();
    if (!base) {
      throw new Error("请先填写飞牛 NAS 服务地址");
    }
    const start = Date.now();
    const tok = await getToken();
    const { status, json } = await rawCall(base, "/api/v1/user/info", { method: "GET", token: tok });
    const ms = Date.now() - start;
    if (!json) {
      throw new Error("无法解析响应（HTTP " + status + "，" + ms + "ms）");
    }
    if (Number(json.code) === 0) {
      const u = json.data || {};
      const name = String(u.nickname || u.username || u.name || "已连接").trim();
      return "连接成功：" + name + "（" + ms + "ms）";
    }
    if (Number(json.code) === 99999) {
      return "服务可达（" + ms + "ms），但当前未登录或 Token 已过期";
    }
    return "服务可达（" + ms + "ms），返回：" + String(json.msg || ("code " + json.code));
  }
  if (key === "clearLogin") {
    await signOut();
    return "已退出登录并清除飞牛音乐凭据";
  }
  return "";
}

export async function setSetting({ key, value }) {
  if (key === "checkStatus") {
    return;
  }
  if (key === "clearLogin") {
    await signOut();
    return;
  }
  if (key === "webLogin") {
    if (String(value) === "true") {
      const base = await getServer();
      if (!base) {
        throw new Error("请先填写飞牛 NAS 地址并保存");
      }
      const username = await getSettingSafe("username");
      const password = await getSettingSafe("password");
      if (username && password) {
        await passwordLogin(base, username, password, null);
        return;
      }
      if (base.startsWith("https://")) {
        signInByWeb(base).catch((e) => console.warn("fnos webSignIn:", e && e.message ? e.message : e));
        return;
      }
      throw new Error("请先填写飞牛音乐用户名与密码（或填入 HTTPS NAS 地址使用网页登录）");
    } else {
      await signOut();
    }
    return;
  }
  if (key === "token") {
    const val = String(value || "").trim();
    if (val) {
      await saveToken(val);
      await setLoginStatus("已登录 [手动 Token]");
    } else {
      await signOut();
    }
    return;
  }
  if (key === "server") {
    const raw = String(value || "").trim();
    if (!raw) {
      await setLoginStatus("已清空服务地址");
      return;
    }
    const norm = normalizeBase(raw);
    if (!/^https?:\/\/[^/\s:?#]+(:\d+)?(\/|$)/i.test(norm)) {
      throw new Error("请输入有效的 HTTP/HTTPS 服务地址，例如 http://192.168.1.10:5666");
    }
    await setLoginStatus("服务地址已更新：" + norm);
  }
}

export async function search({ query, kind, limit, offset, signal }) {
  const q = String(query || "").trim();
  const k = String(kind || "").toLowerCase();
  if (!q) return { tracks: [], artists: [], albums: [], playlists: [], total: 0, more: false };

  const base = await getServer();
  const size = Math.max(1, Math.min(Number(limit) || 20, 50));
  const off = Math.max(0, Number(offset) || 0);
  const page = Math.floor(off / size) + 1;

  if (k === "artists" || k === "artist") {
    const data = await apiCall("/api/v1/search/artist", { query: { q, page, size }, signal });
    const raw = Array.isArray(data.list) ? data.list : [];
    const artists = raw.map((x) => mapArtist(base, x)).filter(Boolean);
    const total = Number(data.total || artists.length);
    return { artists, total, more: off + artists.length < total };
  }
  if (k === "albums" || k === "album") {
    const data = await apiCall("/api/v1/search/album", { query: { q, page, size }, signal });
    const raw = Array.isArray(data.list) ? data.list : [];
    const albums = raw.map((x) => mapAlbum(base, x)).filter(Boolean);
    const total = Number(data.total || albums.length);
    return { albums, total, more: off + albums.length < total };
  }
  if (k && k !== "tracks" && k !== "song") {
    return { tracks: [], artists: [], albums: [], playlists: [], total: 0, more: false };
  }

  const data = await apiCall("/api/v1/search/track", { query: { q, page, size }, signal });
  const raw = Array.isArray(data.list) ? data.list : [];
  const tracks = raw.map((x) => mapTrack(base, x)).filter(Boolean);
  const total = Number(data.total || tracks.length);
  return { tracks, total, more: off + tracks.length < total };
}

export async function stream({ id, quality, signal }) {
  const trackId = String(id || "").trim();
  if (!trackId) throw new Error("缺少飞牛曲目 guid");
  const base = await getServer();
  if (!base) throw new Error("请先在插件设置填写飞牛 NAS 地址");

  let tok = await getToken();
  if (!tok) {
    await silentRelogin(base, signal);
    tok = await getToken();
  }
  const path = "/api/v1/track/stream";
  const query = { guid: trackId };
  const pathname = extractPathname(base, path);
  const headers = {
    "User-Agent": UA,
    "authx": buildAuthx("GET", pathname, query, "")
  };
  if (tok) headers["Cookie"] = "music-token=" + tok;

  return {
    url: base + path + "?" + toQuery(query),
    type: trackTypeCache[trackId] || "mp3",
    quality: String(quality || "lossless"),
    headers
  };
}

export async function lyrics({ id, signal }) {
  const trackId = String(id || "").trim();
  if (!trackId) return { lrc: "", translation: "" };
  try {
    const data = await apiCall("/api/v1/lyric/list", { query: { trackGUID: trackId }, signal });
    const list = Array.isArray(data.list) ? data.list : [];
    for (let i = 0; i < list.length; i++) {
      const content = list[i] && list[i].content ? String(list[i].content).trim() : "";
      if (content) return { lrc: content, translation: "" };
    }
  } catch (_) {}
  return { lrc: "", translation: "" };
}

export async function playlists({ signal } = {}) {
  const base = await getServer();
  const data = await apiCall("/api/v1/playlist/list", { query: { page: 1, size: 200 }, signal });
  const list = Array.isArray(data.list) ? data.list : [];
  return list.map((x) => mapPlaylist(base, x)).filter(Boolean);
}

export async function playlist({ id, signal }) {
  const pid = String(id || "").trim();
  if (!pid) throw new Error("缺少歌单 ID");
  const base = await getServer();
  const data = await apiCall("/api/v1/track/playlist-detail/list", {
    query: { playlistGUID: pid, page: 1, size: 500 },
    signal
  });
  const tracks = (Array.isArray(data.list) ? data.list : []).map((x) => mapTrack(base, x)).filter(Boolean);
  let cover = "";
  for (let i = 0; i < tracks.length; i++) {
    if (tracks[i].album && tracks[i].album.imageUrl) {
      cover = tracks[i].album.imageUrl;
      break;
    }
  }
  return {
    id: pid,
    name: String(data.name || "飞牛歌单"),
    imageUrl: cover,
    tracks
  };
}

export async function album({ id, signal }) {
  const aid = String(id || "").trim();
  if (!aid) throw new Error("缺少专辑 ID");
  const base = await getServer();
  const [infoData, tracksData] = await Promise.all([
    apiCall("/api/v1/album/detail", { query: { albumGUID: aid }, signal }).catch(() => null),
    apiCall("/api/v1/track/album-detail/list", { query: { albumGUID: aid, page: 1, size: 500 }, signal })
  ]);
  const mappedAlbum = (infoData && mapAlbum(base, infoData)) || { id: aid, name: "飞牛专辑" };
  const tracks = (Array.isArray(tracksData.list) ? tracksData.list : []).map((x) => mapTrack(base, x)).filter(Boolean);
  if (!mappedAlbum.imageUrl) {
    for (let i = 0; i < tracks.length; i++) {
      if (tracks[i].album && tracks[i].album.imageUrl) {
        mappedAlbum.imageUrl = tracks[i].album.imageUrl;
        break;
      }
    }
  }
  return { album: mappedAlbum, tracks };
}

export async function artist({ id, signal }) {
  const gid = String(id || "").trim();
  if (!gid) throw new Error("缺少歌手 ID");
  const base = await getServer();
  const [tracksData, albumsData] = await Promise.all([
    apiCall("/api/v1/track/artist-detail/list", { query: { artistGUID: gid, page: 1, size: 200 }, signal }),
    apiCall("/api/v1/album/artist-detail/list", { query: { artistGUID: gid, page: 1, size: 200 }, signal }).catch(() => ({ list: [] }))
  ]);
  const tracks = (Array.isArray(tracksData.list) ? tracksData.list : []).map((x) => mapTrack(base, x)).filter(Boolean);
  const albums = (Array.isArray(albumsData.list) ? albumsData.list : []).map((x) => mapAlbum(base, x)).filter(Boolean);
  let artistName = "飞牛歌手";
  for (let i = 0; i < tracks.length; i++) {
    const a = (tracks[i].artists || []).find((x) => x.id === gid) || (tracks[i].artists || [])[0];
    if (a && a.name) {
      artistName = a.name;
      break;
    }
  }
  return {
    artist: {
      id: gid,
      name: artistName,
      imageUrl: (albums[0] && albums[0].imageUrl) || ""
    },
    tracks,
    albums
  };
}

export async function liked({ offset, signal } = {}) {
  const base = await getServer();
  const size = 200;
  const off = Math.max(0, Number(offset) || 0);
  const page = Math.floor(off / size) + 1;
  const data = await apiCall("/api/v1/favorite-track/list", {
    query: { page, size, sort: "favoriteAt,desc" },
    signal
  });
  const tracks = (Array.isArray(data.list) ? data.list : []).map((x) => mapTrack(base, x)).filter(Boolean);
  const total = Number(data.total || tracks.length);
  return { tracks, total, more: off + tracks.length < total };
}

export async function like({ id, on, signal }) {
  const trackId = String(id || "").trim();
  if (!trackId) return;
  await apiCall(on ? "/api/v1/favorite-track/create" : "/api/v1/favorite-track/delete", {
    method: "POST",
    body: { trackGUID: trackId },
    signal
  });
}

export async function recent({ signal } = {}) {
  const base = await getServer();
  const data = await apiCall("/api/v1/play-history/list", { query: { page: 1, size: 100 }, signal });
  return (Array.isArray(data.list) ? data.list : []).map((x) => mapTrack(base, x)).filter(Boolean);
}

export async function played({ id, signal }) {
  const trackId = String(id || "").trim();
  if (!trackId) return;
  await apiCall("/api/v1/event/report", {
    method: "POST",
    body: {
      events: [
        {
          eventType: "track_play",
          occurredAt: Date.now(),
          payload: { trackGUID: trackId }
        }
      ]
    },
    signal
  });
}
