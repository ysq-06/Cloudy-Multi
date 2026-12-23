// Cloudy 1.5.5 upstream-compatible Bodian Music plugin

const BD_API = "https://bd-api.kuwo.cn/api/";
const LYRIC_API = "https://mlyric.kuwo.cn/mobi.s";
const QR_CONTENT_PREFIX = "https://bodian-oia.kuwo.cn/bodian/download.html?pageName=login_pc&pt=3";
const SIGN_SEED = "kuwotest";
const UA = "Dart/3.3 (dart:io)";
const WEB_UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";

function emitAccountChanged() {
  if (host.emit && typeof host.emit === "function") {
    try { host.emit("accountChanged", null); } catch (_) {}
  }
}

function sleep(ms, signal) {
  if (signal && signal.aborted) {
    return Promise.reject(new Error("登录已取消"));
  }
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      if (signal && typeof signal.removeEventListener === "function") {
        try { signal.removeEventListener("abort", onAbort); } catch (_) {}
      }
      resolve();
    }, ms);
    function onAbort() {
      clearTimeout(timer);
      reject(new Error("登录已取消"));
    }
    if (signal && typeof signal.addEventListener === "function") {
      try { signal.addEventListener("abort", onAbort, { once: true }); } catch (_) {}
    }
  });
}

function md5Lower(s) {
  return String(host.crypto.md5(String(s || "")) || "").toLowerCase();
}

function toQuery(params) {
  const parts = [];
  const keys = Object.keys(params);
  for (let i = 0; i < keys.length; i++) {
    const k = keys[i];
    const v = params[k];
    if (v !== undefined && v !== null) {
      parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(String(v)));
    }
  }
  return parts.join("&");
}

function signQuery(apiPath, params, bodyText) {
  const qStr = toQuery(params || {});
  const chars = [];
  for (let i = 0; i < qStr.length; i++) {
    const ch = qStr.charAt(i);
    if ((ch >= "a" && ch <= "z") || (ch >= "A" && ch <= "Z") || (ch >= "0" && ch <= "9")) {
      chars.push(ch);
    }
  }
  chars.sort();
  const bodyDigest = bodyText ? md5Lower(bodyText + SIGN_SEED) : "";
  const seed = SIGN_SEED + chars.join("") + bodyDigest;
  const signedPath = "/api/" + String(apiPath || "").replace(/^\/+/, "");
  return md5Lower(seed + signedPath);
}

async function ensureDevId() {
  if (host.storage && typeof host.storage.get === "function") {
    try {
      const saved = await host.storage.get("bodian_devid");
      if (typeof saved === "string" && saved.length >= 16) return saved;
    } catch (_) {}
  }
  const created = md5Lower("bd-dev-" + Date.now() + "-" + Math.random());
  if (host.storage && typeof host.storage.set === "function") {
    try { await host.storage.set("bodian_devid", created); } catch (_) {}
  }
  return created;
}

async function getSession() {
  let sess = { uid: "", token: "", nickname: "", avatar: "", cookie: "" };
  try {
    const c = await host.setting("cookie");
    if (c && String(c).trim()) sess.cookie = String(c).trim();
  } catch (_) {}
  if (!sess.cookie && host.secrets && typeof host.secrets.get === "function") {
    try {
      const sc = await host.secrets.get("cookie");
      if (sc && String(sc).trim()) sess.cookie = String(sc).trim();
    } catch (_) {}
  }
  if (host.storage && typeof host.storage.get === "function") {
    try {
      const st = await host.storage.get("bodian_session");
      if (st && typeof st === "object") {
        if (st.uid) sess.uid = String(st.uid).trim();
        if (st.token) sess.token = String(st.token).trim();
        if (st.nickname) sess.nickname = String(st.nickname).trim();
        if (st.avatar) sess.avatar = String(st.avatar).trim();
      }
      if (!sess.cookie) {
        const sc = await host.storage.get("bodian_cookie");
        if (typeof sc === "string" && sc.trim()) sess.cookie = sc.trim();
      }
    } catch (_) {}
  }
  if ((!sess.uid || !sess.token) && sess.cookie) {
    const mUid = sess.cookie.match(/(?:^|;\s*)bodian_uid=([^;]+)/);
    const mTok = sess.cookie.match(/(?:^|;\s*)bodian_token=([^;]+)/);
    if (mUid && mTok) {
      sess.uid = mUid[1].trim();
      sess.token = mTok[1].trim();
      if (!sess.nickname) sess.nickname = "波点用户 " + sess.uid;
    }
  }
  return sess;
}

async function getLoginStatus() {
  if (host.storage && typeof host.storage.get === "function") {
    try {
      const s = await host.storage.get("bodian_login_status");
      if (typeof s === "string") return s.trim();
    } catch (_) {}
  }
  return "";
}

async function setLoginStatus(msg) {
  if (host.storage && typeof host.storage.set === "function") {
    try {
      await host.storage.set("bodian_login_status", String(msg || "").trim());
    } catch (_) {}
  }
}

async function saveSession(sess) {
  if (host.storage && typeof host.storage.set === "function") {
    await host.storage.set("bodian_session", sess);
    try { await host.storage.remove("bodian_cookie"); } catch (_) {}
  }
  if (host.secrets && typeof host.secrets.set === "function" && sess.uid && sess.token) {
    try {
      await host.secrets.set("cookie", "bodian_uid=" + sess.uid + "; bodian_token=" + sess.token);
    } catch (_) {}
  }
  emitAccountChanged();
}

async function apiRequest(endpoint, params, opts, signal) {
  const options = opts || {};
  const method = options.method || (options.body ? "POST" : "GET");
  const bodyText = options.body ? JSON.stringify(options.body) : "";
  const devid = await ensureDevId();
  const sess = await getSession();
  const reqParams = Object.assign({
    uid: sess.uid && sess.token ? sess.uid : "-1",
    token: sess.uid && sess.token ? sess.token : ""
  }, params || {});
  if (options.signed) {
    reqParams.timestamp = Date.now();
    reqParams.sign = signQuery(endpoint, reqParams, bodyText);
  }

  const headers = {
    "User-Agent": UA,
    "plat": "win",
    "channel": "W1",
    "ver": "1.1.7",
    "svrver": "13",
    "api-ver": "application/json",
    "brand": "Windows",
    "net": "wifi",
    "devid": devid,
    "qimei36": devid
  };
  if (sess.uid && sess.token) {
    headers["uid"] = sess.uid;
    headers["token"] = sess.token;
  } else if (sess.cookie) {
    headers["Cookie"] = sess.cookie;
  }
  if (bodyText) {
    headers["Content-Type"] = "application/json";
  }
  const fetchOpts = { method, headers, signal };
  if (bodyText) fetchOpts.body = bodyText;

  const qs = toQuery(reqParams);
  const res = await fetch(BD_API + endpoint + (qs ? "?" + qs : ""), fetchOpts);
  if (!res.ok) throw new Error("波点接口 HTTP " + res.status);
  const json = await res.json();
  if (json && typeof json.code === "number" && json.code !== 200 && json.code !== 0) {
    throw new Error(json.msg || json.message || ("波点接口错误 " + json.code));
  }
  return json && json.data !== undefined ? json.data : json;
}

function normalizeImageUrl(raw) {
  const u = String(raw || "").trim();
  if (!u) return "";
  const secure = u.startsWith("http://") ? "https://" + u.slice(7) : u;
  return secure.replace(/\.webp(?=$|[?#])/i, ".jpg");
}

function mapTrack(item) {
  if (!item) return null;
  const rid = item.id || item.musicrid || item.rid || item.musicRid || "";
  if (!rid) return null;
  const cleanId = String(rid).replace(/^MUSIC_/, "");
  let artists = [];
  if (Array.isArray(item.artists) && item.artists.length > 0) {
    artists = item.artists
      .map((a) => String((a && a.name) || "").trim())
      .filter(Boolean)
      .map((name) => ({ name }));
  } else {
    const artistStr = String(item.artist || "").trim();
    if (artistStr) {
      artists = artistStr.split(/[&/,、]/).map((s) => s.trim()).filter(Boolean).map((name) => ({ name }));
    }
  }
  const durationSec = Number(item.duration || 0);
  return {
    id: cleanId,
    name: String(item.name || item.songName || "未知曲目"),
    artists,
    album: {
      id: item.albumid ? String(item.albumid) : undefined,
      name: String(item.album || ""),
      imageUrl: normalizeImageUrl(item.albumPic || item.albumPic120 || item.pic || item.albumpic || "")
    },
    duration: durationSec > 0 ? Math.round(durationSec * 1000) : 0
  };
}

export async function account() {
  const sess = await getSession();
  if (sess.uid && sess.token) {
    return {
      id: sess.uid,
      name: sess.nickname || ("波点用户 " + sess.uid),
      imageUrl: sess.avatar || undefined
    };
  }
  if (sess.cookie) {
    return { id: "bodian", name: "已配置波点 Cookie" };
  }
  return null;
}

export async function signIn(arg) {
  const signal = arg && arg.signal;
  if (signal && signal.aborted) {
    throw new Error("登录已取消");
  }
  const data = await apiRequest("ucenter/login/qrCode", {}, { signed: true }, signal);
  const qrCode = String((data && data.qrCode) || "").trim();
  if (!qrCode) {
    throw new Error("波点音乐没有返回登录二维码");
  }
  host.signInPrompt({
    qr: QR_CONTENT_PREFIX + "&id=" + encodeURIComponent(qrCode),
    text: "请使用波点音乐 App 扫码登录"
  });

  for (let i = 0; i < 90; i++) {
    await sleep(1500, signal);
    if (signal && signal.aborted) {
      throw new Error("登录已取消");
    }
    let stData;
    try {
      stData = await apiRequest("ucenter/login/qrCodeStatus", { qrCode }, { signed: true }, signal);
    } catch (e) {
      if ((signal && signal.aborted) || (e && e.name === "AbortError")) {
        throw new Error("登录已取消");
      }
      continue;
    }
    const status = Number(stData && stData.status);
    if (status === 2) {
      throw new Error("波点二维码已失效，请刷新重试");
    }
    if (status === 3) {
      const loginData = await apiRequest("ucenter/users/login", {}, {
        method: "POST",
        signed: true,
        body: { authType: 10, qrCode }
      }, signal);
      const user = (loginData && loginData.userInfo) || {};
      const uid = String((loginData && loginData.id) || user.id || "");
      const token = String((loginData && loginData.token) || "");
      if (!uid || !token) {
        throw new Error("波点音乐登录失败，未返回会话凭据");
      }
      const sess = {
        uid,
        token,
        nickname: String(user.nickname || user.name || ("波点用户 " + uid)),
        avatar: normalizeImageUrl(user.headImg || user.avatar || "")
      };
      await saveSession(sess);
      await setLoginStatus("二维码登录成功（" + sess.nickname + "）");
      return {
        id: sess.uid,
        name: sess.nickname,
        imageUrl: sess.avatar || undefined
      };
    }
  }
  throw new Error("波点二维码登录超时");
}

export async function signOut() {
  if (host.secrets && typeof host.secrets.remove === "function") {
    try { await host.secrets.remove("cookie"); } catch (_) {}
  }
  if (host.storage && typeof host.storage.remove === "function") {
    try { await host.storage.remove("bodian_session"); } catch (_) {}
    try { await host.storage.remove("bodian_cookie"); } catch (_) {}
  }
  await setLoginStatus("已退出登录");
  emitAccountChanged();
}

export async function action({ key }) {
  if (key === "checkStatus") {
    const acct = await account();
    const sess = await getSession();
    const status = await getLoginStatus();
    if (sess.uid && sess.token) {
      return "已登录：" + (acct ? acct.name : ("波点用户 " + sess.uid)) + "（UID: " + sess.uid + "）" + (status ? " · " + status : "");
    }
    if (sess.cookie) {
      return "已配置 Cookie（未解析到 UID / Token）" + (status ? " · " + status : "");
    }
    return "当前未登录" + (status ? " · " + status : "，可点击上方「登录」或填写 Cookie");
  }
  if (key === "clearLogin") {
    await signOut();
    return "已退出登录并清除波点音乐凭据";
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
      const res = await host.webSignIn({
        url: "https://www.kuwo.cn/",
        cookiesOf: "https://www.kuwo.cn/",
        until: ["userid"],
        userAgent: WEB_UA
      });
      if (!res || !res.cookie) {
        throw new Error("未获取到酷我/波点网页登录 Cookie");
      }
      if (host.storage && typeof host.storage.remove === "function") {
        try { await host.storage.remove("bodian_session"); } catch (_) {}
      }
      if (host.secrets && typeof host.secrets.set === "function") {
        try { await host.secrets.set("cookie", res.cookie); } catch (_) {}
      }
      if (host.storage && typeof host.storage.set === "function") {
        try { await host.storage.set("bodian_cookie", res.cookie); } catch (_) {}
      }
      await setLoginStatus("网页登录成功");
      emitAccountChanged();
    } else {
      await signOut();
    }
    return;
  }
  if (key === "cookie") {
    const val = String(value || "").trim();
    if (!val) {
      await signOut();
      return;
    }
    // Clear previous QR session so stale UID/token/nickname never bleed through.
    if (host.storage && typeof host.storage.remove === "function") {
      try { await host.storage.remove("bodian_session"); } catch (_) {}
      try { await host.storage.remove("bodian_cookie"); } catch (_) {}
    }
    if (host.secrets && typeof host.secrets.set === "function") {
      try { await host.secrets.set("cookie", val); } catch (_) {}
    }
    await setLoginStatus("已更新手动 Cookie");
    emitAccountChanged();
  }
}

export async function search({ query, kind, limit, offset, signal }) {
  const q = String(query || "").trim();
  if (!q) return { tracks: [], total: 0, more: false };
  if (kind && kind !== "tracks" && kind !== "song") {
    return { artists: [], albums: [], playlists: [], total: 0, more: false };
  }
  const rn = Math.min(Math.max(Number(limit) || 20, 1), 30);
  const off = Math.max(0, Number(offset) || 0);
  const pn = Math.floor(off / rn);

  const data = await apiRequest("search/music/list", {
    keyword: q,
    pn,
    rn,
    correct: 1
  }, null, signal);

  const list = data && Array.isArray(data.resultList)
    ? data.resultList
    : (data && Array.isArray(data.list) ? data.list : []);
  const tracks = [];
  for (let i = 0; i < list.length; i++) {
    const t = mapTrack(list[i]);
    if (t) tracks.push(t);
  }
  const total = Number((data && data.total) || tracks.length);
  return {
    tracks,
    total,
    more: off + tracks.length < total
  };
}

export async function stream({ id, quality, signal }) {
  const musicId = String(id || "").replace(/^MUSIC_/, "").trim();
  if (!musicId) throw new Error("缺少波点歌曲 ID");
  let targetQ = String(quality || "").toLowerCase();
  if (!targetQ) {
    try { targetQ = String((await host.setting("defaultQuality")) || "high").toLowerCase(); } catch (_) { targetQ = "high"; }
  }
  const brOrder = targetQ === "lossless"
    ? [{ br: "2000", format: "flac", q: "lossless" }, { br: "320", format: "mp3", q: "high" }, { br: "128", format: "mp3", q: "standard" }]
    : targetQ === "standard"
      ? [{ br: "128", format: "mp3", q: "standard" }, { br: "320", format: "mp3", q: "high" }]
      : [{ br: "320", format: "mp3", q: "high" }, { br: "128", format: "mp3", q: "standard" }];

  const devid = await ensureDevId();
  for (let i = 0; i < brOrder.length; i++) {
    const spec = brOrder[i];
    try {
      const data = await apiRequest("play/music/v2/audioUrl", {
        devId: devid,
        musicId,
        format: spec.format,
        br: spec.br,
        freeSign: ""
      }, null, signal);
      const url = data && (data.audioHttpsUrl || data.audioUrl || data.url);
      if (url && String(url).startsWith("http")) {
        const fmt = String((data && data.format) || spec.format || "mp3").toLowerCase();
        return {
          url: String(url),
          type: fmt === "flac" ? "flac" : "mp3",
          quality: fmt === "flac" ? "lossless" : (Number(data.bitrate) >= 320 ? "high" : spec.q),
          headers: { "User-Agent": UA }
        };
      }
    } catch (_) {}
  }

  throw new Error("波点音乐未能获取到完整可播放音频流");
}

function buildLrcFromList(list) {
  if (!Array.isArray(list) || list.length === 0) return "";
  const lines = [];
  for (let i = 0; i < list.length; i++) {
    const row = list[i];
    if (!row) continue;
    const text = String(row.lineLyric || "").trim();
    const sec = Number(row.time || 0);
    const min = Math.floor(sec / 60);
    const rem = sec - min * 60;
    const mm = ("00" + min).slice(-2);
    const ss = ("00" + Math.floor(rem)).slice(-2);
    const cs = ("00" + Math.floor((rem - Math.floor(rem)) * 100)).slice(-2);
    lines.push("[" + mm + ":" + ss + "." + cs + "]" + text);
  }
  return lines.join("\n");
}

export async function lyrics({ id, signal }) {
  const musicId = String(id || "").replace(/^MUSIC_/, "").trim();
  if (!musicId) return { lrc: "", translation: "" };
  const qs = toQuery({
    f: "web",
    source: "kwplayer_ar_4.2.5.0_xiaomi.apk",
    type: "lyric",
    rid: musicId
  });
  const res = await fetch(LYRIC_API + "?" + qs, {
    method: "GET",
    headers: { "User-Agent": UA },
    signal
  });
  if (!res.ok) return { lrc: "", translation: "" };
  const data = await res.json();
  const lrclist = data && data.data && data.data.lrclist;
  return {
    lrc: buildLrcFromList(lrclist),
    translation: ""
  };
}
