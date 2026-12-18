// Cloudy 1.5.5 upstream-compatible Kugou Music plugin

const GATEWAY = "https://gateway.kugou.com";
const LOGIN_ORIGIN = "https://login-user.kugou.com";
const LYRICS_HOST = "https://lyrics.kugou.com";
const ANDROID_SALT = "OIlwieks28dk2k092lksi2UIkp";
const WEB_SALT = "NVPh5oo715z5DIWAeQlhMDsWXXQV4hwt";
const APP_ID = "1005";
const SRC_APP_ID = "2919";
const CLIENT_VER = "12020";
const UA = "Android12-AndroidPhone-11440-18-0-NetMusic-wifi";
const WEB_UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";
const B64_ALPHA = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function md5Hex(text) {
  return String(host.crypto.md5(String(text || "")) || "").toLowerCase();
}

function signatureAndroid(params, body) {
  const keys = Object.keys(params).sort();
  let joined = "";
  for (let i = 0; i < keys.length; i++) {
    const k = keys[i];
    if (k === "signature") continue;
    const v = params[k];
    if (v === undefined || v === null) continue;
    joined += k + "=" + (typeof v === "object" ? JSON.stringify(v) : String(v));
  }
  return md5Hex(ANDROID_SALT + joined + (body || "") + ANDROID_SALT);
}

function signatureWeb(params, body) {
  const keys = Object.keys(params).sort();
  let joined = "";
  for (let i = 0; i < keys.length; i++) {
    const k = keys[i];
    if (k === "signature") continue;
    const v = params[k];
    if (v === undefined || v === null) continue;
    joined += k + "=" + (typeof v === "object" ? JSON.stringify(v) : String(v));
  }
  return md5Hex(WEB_SALT + joined + (body || "") + WEB_SALT);
}

function signStreamKey(hash, mid, userid, appid) {
  const pidver = appid === "3116" ? "1005" : "200";
  return md5Hex(
    String(hash || "").toLowerCase() +
      "57ae12eb6890223e355ccfcb74edf70d" +
      appid +
      mid +
      (userid || "0")
  ) + ":" + pidver;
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

function decodeBase64Utf8(input) {
  if (!input || typeof input !== "string") return "";
  const clean = input.replace(/[^A-Za-z0-9+/=]/g, "");
  const bytes = [];
  for (let i = 0; i < clean.length; i += 4) {
    const c1 = B64_ALPHA.indexOf(clean.charAt(i));
    const c2 = B64_ALPHA.indexOf(clean.charAt(i + 1));
    const ch3 = clean.charAt(i + 2);
    const ch4 = clean.charAt(i + 3);
    const c3 = ch3 === "=" ? -1 : B64_ALPHA.indexOf(ch3);
    const c4 = ch4 === "=" ? -1 : B64_ALPHA.indexOf(ch4);
    if (c1 < 0 || c2 < 0) break;
    bytes.push((c1 << 2) | (c2 >> 4));
    if (c3 >= 0) bytes.push(((c2 & 15) << 4) | (c3 >> 2));
    if (c4 >= 0) bytes.push(((c3 & 3) << 6) | c4);
  }
  let pct = "";
  for (let i = 0; i < bytes.length; i++) {
    pct += "%" + ("00" + bytes[i].toString(16)).slice(-2);
  }
  try {
    return decodeURIComponent(pct);
  } catch (_) {
    let out = "";
    for (let i = 0; i < bytes.length; i++) out += String.fromCharCode(bytes[i]);
    return out;
  }
}

async function getAuthConfig() {
  let token = "";
  let userid = "";
  let nickname = "";
  let avatar = "";
  let dfid = "";
  try { token = String((await host.setting("token")) || "").trim(); } catch (_) {}
  try { userid = String((await host.setting("userid")) || "").trim(); } catch (_) {}
  try { dfid = String((await host.setting("dfid")) || "").trim(); } catch (_) {}
  if (!token && host.secrets && typeof host.secrets.get === "function") {
    try { token = String((await host.secrets.get("token")) || "").trim(); } catch (_) {}
  }
  if (!userid && host.secrets && typeof host.secrets.get === "function") {
    try { userid = String((await host.secrets.get("userid")) || "").trim(); } catch (_) {}
  }
  if (!token && host.storage && typeof host.storage.get === "function") {
    try {
      const sess = await host.storage.get("kugou_session");
      if (sess && typeof sess === "object") {
        if (sess.token) token = String(sess.token).trim();
        if (!userid && sess.userid) userid = String(sess.userid).trim();
        if (sess.nickname) nickname = String(sess.nickname).trim();
        if (sess.avatar) avatar = String(sess.avatar).trim();
      }
    } catch (_) {}
  }
  let mid = "";
  if (host.storage && typeof host.storage.get === "function") {
    try { mid = String((await host.storage.get("kugou_mid")) || "").trim(); } catch (_) {}
  }
  if (!mid) {
    mid = md5Hex((dfid || "cloudy-kugou-mid") + ":" + Date.now());
    if (host.storage && typeof host.storage.set === "function") {
      try { await host.storage.set("kugou_mid", mid); } catch (_) {}
    }
  }
  return {
    token,
    userid: userid || "0",
    nickname,
    avatar,
    dfid: dfid || "-",
    mid
  };
}

async function saveKugouSession(sess) {
  if (host.storage && typeof host.storage.set === "function") {
    await host.storage.set("kugou_session", sess);
  }
  if (host.secrets && typeof host.secrets.set === "function") {
    try {
      if (sess.token) await host.secrets.set("token", String(sess.token));
      if (sess.userid) await host.secrets.set("userid", String(sess.userid));
    } catch (_) {}
  }
}

async function requestGateway(path, extraParams, auth, signal) {
  const clienttime = String(Math.floor(Date.now() / 1000));
  const params = Object.assign({
    appid: APP_ID,
    clientver: CLIENT_VER,
    mid: auth.mid,
    uuid: auth.mid,
    dfid: auth.dfid,
    clienttime,
    userid: auth.userid,
    token: auth.token || ""
  }, extraParams || {});
  params.signature = signatureAndroid(params, "");
  const headers = {
    "User-Agent": UA,
    "dfid": auth.dfid,
    "mid": auth.mid,
    "clienttime": clienttime
  };
  if (auth.token) {
    headers["Cookie"] = "token=" + auth.token + "; userid=" + auth.userid;
  }
  const res = await fetch(GATEWAY + path + "?" + toQuery(params), {
    method: "GET",
    headers,
    signal
  });
  if (!res.ok) throw new Error("酷狗网关 HTTP " + res.status);
  return await res.json();
}

function normalizeImageUrl(raw) {
  if (!raw) return "";
  return String(raw).replace(/\{size\}/g, "400").replace(/^http:\/\//, "https://");
}

function mapSong(item) {
  if (!item) return null;
  const hash = String(item.FileHash || item.hash || "").trim();
  if (!hash) return null;
  const albumId = item.AlbumID || item.album_id || "";
  const title = String(item.SongName || item.OriSongName || item.FileName || "").trim();
  const singerRaw = String(item.SingerName || "").trim();
  const singers = singerRaw
    ? singerRaw.split(/[、/,&]/).map((s) => s.trim()).filter(Boolean).map((name) => ({ name }))
    : [];
  const durationSec = Number(item.Duration || item.duration || 0);
  const trackId = albumId ? hash + ":" + String(albumId) : hash;
  return {
    id: trackId,
    name: title || "未知曲目",
    artists: singers,
    album: {
      id: albumId ? String(albumId) : undefined,
      name: String(item.AlbumName || ""),
      imageUrl: normalizeImageUrl(item.Image || item.album_img || "")
    },
    duration: durationSec > 0 ? Math.round(durationSec * 1000) : 0
  };
}

function parseTrackId(id) {
  const raw = String(id || "").trim();
  const idx = raw.indexOf(":");
  if (idx >= 0) {
    return { hash: raw.slice(0, idx), albumId: raw.slice(idx + 1) };
  }
  return { hash: raw, albumId: "" };
}

export async function account() {
  const auth = await getAuthConfig();
  if (!auth.token) return null;
  const label = auth.nickname || (auth.userid && auth.userid !== "0" ? "酷狗 UID " + auth.userid : "已配置 Token");
  return {
    id: auth.userid || "kugou",
    name: label,
    avatar: auth.avatar || undefined
  };
}

function buildWebLoginParams(auth, extra) {
  const params = Object.assign({
    appid: APP_ID,
    clientver: "20000",
    clienttime: String(Date.now()),
    mid: auth.mid,
    uuid: auth.mid,
    dfid: auth.dfid
  }, extra || {});
  params.signature = signatureWeb(params, "");
  return params;
}

export async function signIn() {
  const auth = await getAuthConfig();
  const startParams = buildWebLoginParams(auth, {
    type: "1",
    plat: "4",
    srcappid: SRC_APP_ID,
    qrcode_txt: "https://h5.kugou.com/apps/loginQRCode/html/index.html?appid=" + APP_ID + "&"
  });
  const startRes = await fetch(LOGIN_ORIGIN + "/v2/qrcode?" + toQuery(startParams), {
    method: "GET",
    headers: { "User-Agent": WEB_UA }
  });
  if (!startRes.ok) {
    throw new Error("获取酷狗登录二维码失败 (" + startRes.status + ")");
  }
  const startBody = await startRes.json();
  const key = (startBody && startBody.data && (startBody.data.qrcode || startBody.data.unikey)) || "";
  if (!key) {
    throw new Error("酷狗接口未返回登录二维码");
  }
  const qrUrl = "https://h5.kugou.com/apps/loginQRCode/html/index.html?qrcode=" + encodeURIComponent(String(key));
  host.signInPrompt({ qr: qrUrl });

  for (let i = 0; i < 90; i++) {
    await sleep(1500);
    const pollParams = buildWebLoginParams(auth, {
      plat: "4",
      srcappid: SRC_APP_ID,
      qrcode: String(key)
    });
    let res;
    try {
      res = await fetch(LOGIN_ORIGIN + "/v2/get_userinfo_qrcode?" + toQuery(pollParams), {
        method: "GET",
        headers: { "User-Agent": WEB_UA }
      });
    } catch (_) {
      continue;
    }
    if (!res.ok) continue;
    const body = await res.json();
    const data = (body && body.data) || {};
    const st = Number(data.status);
    if (st === 0) {
      throw new Error("酷狗登录二维码已过期，请刷新重试");
    }
    if (st === 2) {
      host.signInPrompt({
        name: String(data.nickname || "已扫码"),
        avatar: String(data.pic || "")
      });
      continue;
    }
    if (st === 4 && data.userid && data.token) {
      const sess = {
        userid: String(data.userid),
        token: String(data.token),
        nickname: String(data.nickname || ("酷狗用户 " + data.userid)),
        avatar: String(data.pic || "").replace(/^http:\/\//, "https://")
      };
      await saveKugouSession(sess);
      return {
        id: sess.userid,
        name: sess.nickname,
        avatar: sess.avatar || undefined
      };
    }
  }
  throw new Error("酷狗二维码登录超时");
}

function parseKugouCookie(raw) {
  const out = { userid: "", token: "" };
  const s = String(raw || "");
  const parts = s.split(";");
  for (let i = 0; i < parts.length; i++) {
    const seg = parts[i].trim();
    const eq = seg.indexOf("=");
    if (eq <= 0) continue;
    const k = seg.slice(0, eq).trim();
    const v = seg.slice(eq + 1).trim();
    if ((k === "KugooID" || k === "userid") && v && !out.userid) out.userid = v;
    if ((k === "t" || k === "token") && v && !out.token) out.token = v;
  }
  return out;
}

async function webLoginFlow() {
  const res = await host.webSignIn({
    url: "https://www.kugou.com/",
    cookiesOf: "https://www.kugou.com/",
    until: ["KugooID"],
    userAgent: WEB_UA
  });
  if (!res || !res.cookie) {
    throw new Error("未获取到酷狗官网登录 Cookie");
  }
  const kv = parseKugouCookie(res.cookie);
  if (!kv.token && !kv.userid) {
    throw new Error("登录 Cookie 中缺少酷狗 Token/KugooID");
  }
  await saveKugouSession({
    userid: kv.userid || "0",
    token: kv.token,
    nickname: kv.userid ? "酷狗 UID " + kv.userid : "酷狗网页已登录",
    avatar: ""
  });
}

export async function signOut() {
  if (host.secrets && typeof host.secrets.remove === "function") {
    try { await host.secrets.remove("token"); } catch (_) {}
    try { await host.secrets.remove("userid"); } catch (_) {}
  }
  if (host.storage && typeof host.storage.remove === "function") {
    try { await host.storage.remove("kugou_session"); } catch (_) {}
  }
}

export async function setSetting({ key, value }) {
  if (key === "webLogin") {
    if (String(value) === "true") {
      await webLoginFlow();
    } else {
      await signOut();
    }
    return;
  }
  if (key === "token" && !String(value || "").trim()) {
    await signOut();
  }
}

export async function search({ query, limit, offset, signal }) {
  const q = String(query || "").trim();
  if (!q) return { tracks: [], total: 0, more: false };
  const pagesize = Math.max(1, Math.min(Number(limit) || 20, 40));
  const off = Math.max(0, Number(offset) || 0);
  const page = Math.floor(off / pagesize) + 1;
  const auth = await getAuthConfig();

  const data = await requestGateway("/v2/search/song", {
    keyword: q,
    page,
    pagesize,
    platform: "WebFilter",
    iscorrection: 1,
    privilege_filter: 0
  }, auth, signal);

  const lists = data && data.data && Array.isArray(data.data.lists) ? data.data.lists : [];
  const tracks = [];
  for (let i = 0; i < lists.length; i++) {
    const t = mapSong(lists[i]);
    if (t) tracks.push(t);
  }
  const total = Number((data && data.data && data.data.total) || tracks.length);
  return {
    tracks,
    total,
    more: off + tracks.length < total
  };
}

export async function stream({ id, quality, signal }) {
  const { hash, albumId } = parseTrackId(id);
  if (!hash) throw new Error("缺少酷狗歌曲 Hash");
  let targetQ = String(quality || "").toLowerCase();
  if (!targetQ) {
    try { targetQ = String((await host.setting("defaultQuality")) || "high").toLowerCase(); } catch (_) { targetQ = "high"; }
  }
  const qualityOrder = targetQ === "lossless" ? ["flac", "320", "128"] : targetQ === "standard" ? ["128", "320"] : ["320", "128"];
  const auth = await getAuthConfig();

  for (let i = 0; i < qualityOrder.length; i++) {
    const q = qualityOrder[i];
    const keyParts = signStreamKey(hash, auth.mid, auth.userid, APP_ID).split(":");
    const res = await requestGateway("/v5/url", {
      hash: hash.toLowerCase(),
      album_id: albumId || "0",
      album_audio_id: "0",
      behavior: "play",
      cmd: "26",
      key: keyParts[0],
      pidversion: keyParts[1] || "200",
      pid: "2",
      quality: q,
      version: CLIENT_VER,
      vipType: auth.token ? "6" : "0",
      IsFreePart: "0"
    }, auth, signal);

    const urls = res && Array.isArray(res.url) ? res.url : [];
    const picked = urls.find((u) => typeof u === "string" && u.startsWith("http"));
    if (picked) {
      const isFlac = q === "flac" || picked.indexOf(".flac") >= 0;
      return {
        url: picked,
        type: isFlac ? "flac" : "mp3",
        quality: isFlac ? "lossless" : q === "320" ? "high" : "standard",
        headers: { "User-Agent": UA }
      };
    }
  }
  throw new Error("酷狗未返回可播放流 URL（版权限制或需要有效会员 Token）");
}

export async function lyrics({ id, signal }) {
  const { hash } = parseTrackId(id);
  if (!hash) return { lrc: "", translation: "" };
  const sUrl = LYRICS_HOST + "/v1/search?" + toQuery({
    ver: 1,
    man: "yes",
    client: "mobi",
    hash: hash.toLowerCase(),
    duration: 0
  });
  const sRes = await fetch(sUrl, { method: "GET", headers: { "User-Agent": UA }, signal });
  if (!sRes.ok) return { lrc: "", translation: "" };
  const sData = await sRes.json();
  const cand = sData && Array.isArray(sData.candidates) && sData.candidates[0];
  if (!cand || !cand.id || !cand.accesskey) return { lrc: "", translation: "" };

  const dUrl = LYRICS_HOST + "/download?" + toQuery({
    ver: 1,
    client: "pc",
    id: cand.id,
    accesskey: cand.accesskey,
    fmt: "lrc",
    charset: "utf8"
  });
  const dRes = await fetch(dUrl, { method: "GET", headers: { "User-Agent": UA }, signal });
  if (!dRes.ok) return { lrc: "", translation: "" };
  const dData = await dRes.json();
  return {
    lrc: dData && dData.content ? decodeBase64Utf8(String(dData.content)) : "",
    translation: ""
  };
}
