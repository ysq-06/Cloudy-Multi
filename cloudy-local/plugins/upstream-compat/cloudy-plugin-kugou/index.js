// Cloudy 1.5.5 upstream-compatible Kugou Music plugin

const GATEWAY = "https://gateway.kugou.com";
const LOGIN_ORIGIN = "https://login-user.kugou.com";
const LYRICS_HOST = "https://lyrics.kugou.com";
const ANDROID_SALT = "OIlwieks28dk2k092lksi2UIkp";
const WEB_SALT = "NVPh5oo715z5DIWAeQlhMDsWXXQV4hwt";
const APP_ID = "1005";
const SRC_APP_ID = "2919";
const CLIENT_VER = "20489";
const STREAM_CLIENT_VER = "11430";
const UA = "Android15-1070-11083-46-0-DiscoveryDRADProtocol-wifi";
const WEB_UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";
const B64_ALPHA = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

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
  return md5Hex(
    String(hash || "").toLowerCase() +
      "57ae12eb6890223e355ccfcb74edf70d" +
      appid +
      mid +
      (userid || "0")
  );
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

async function getLoginStatus() {
  if (host.storage && typeof host.storage.get === "function") {
    try {
      const s = await host.storage.get("kugou_login_status");
      if (typeof s === "string") return s.trim();
    } catch (_) {}
  }
  return "";
}

async function setLoginStatus(msg) {
  if (host.storage && typeof host.storage.set === "function") {
    try {
      await host.storage.set("kugou_login_status", String(msg || "").trim());
    } catch (_) {}
  }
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
  emitAccountChanged();
}

async function requestGateway(path, extraParams, auth, signal, extraHeaders, clientVer) {
  const clienttime = String(Math.floor(Date.now() / 1000));
  const params = Object.assign({
    appid: APP_ID,
    clientver: clientVer || CLIENT_VER,
    mid: auth.mid,
    uuid: auth.uuid || "-",
    dfid: auth.dfid,
    clienttime
  }, extraParams || {});
  if (auth.token && auth.userid && auth.userid !== "0") {
    params.userid = auth.userid;
    params.token = auth.token;
  }
  params.signature = signatureAndroid(params, "");
  const headers = Object.assign({
    "User-Agent": UA,
    "dfid": auth.dfid,
    "mid": auth.mid,
    "clienttime": clienttime
  }, extraHeaders || {});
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
  return String(raw).replace(/\{size\}/gi, "400").replace(/^http:\/\//, "https://");
}

function mapSong(item) {
  if (!item) return null;
  const stdHash = String(item.FileHash || item.hash || "").trim();
  const hqHash = String(item.HQFileHash || "").trim();
  const sqHash = String(item.SQFileHash || item.ResFileHash || "").trim();
  const primaryHash = stdHash || hqHash || sqHash;
  if (!primaryHash) return null;
  const albumId = String(item.AlbumID || item.album_id || "").trim();
  const title = String(item.SongName || item.OriSongName || item.FileName || "").replace(/<[^>]+>/g, "").trim();
  const singerRaw = String(item.SingerName || "").replace(/<[^>]+>/g, "").trim();
  const singers = singerRaw
    ? singerRaw.split(/[、/,&]/).map((s) => s.trim()).filter(Boolean).map((name) => ({ name }))
    : [];
  const durationSec = Number(item.Duration || item.duration || 0);
  const trackId = [primaryHash, albumId || "0", hqHash, sqHash].join(":");
  return {
    id: trackId,
    name: title || "未知曲目",
    artists: singers,
    album: {
      id: albumId || undefined,
      name: String(item.AlbumName || "").replace(/<[^>]+>/g, ""),
      imageUrl: normalizeImageUrl(item.Image || item.album_img || "")
    },
    duration: durationSec > 0 ? Math.round(durationSec * 1000) : 0
  };
}

function parseTrackId(id) {
  const parts = String(id || "").trim().split(":");
  const hash = (parts[0] || "").trim();
  const albumId = (parts[1] && parts[1] !== "0") ? parts[1].trim() : "";
  const hqHash = (parts[2] || "").trim();
  const sqHash = (parts[3] || "").trim();
  return { hash, albumId, hqHash, sqHash };
}

export async function account() {
  const auth = await getAuthConfig();
  if (!auth.token) return null;
  const label = auth.nickname || (auth.userid && auth.userid !== "0" ? "酷狗 UID " + auth.userid : "已配置 Token");
  return {
    id: auth.userid || "kugou",
    name: label,
    imageUrl: normalizeImageUrl(auth.avatar) || undefined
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

export async function signIn(arg) {
  const signal = arg && arg.signal;
  if (signal && signal.aborted) {
    throw new Error("登录已取消");
  }
  const auth = await getAuthConfig();
  const startParams = buildWebLoginParams(auth, {
    type: "1",
    plat: "4",
    srcappid: SRC_APP_ID,
    qrcode_txt: "https://h5.kugou.com/apps/loginQRCode/html/index.html?appid=" + APP_ID + "&"
  });
  const startRes = await fetch(LOGIN_ORIGIN + "/v2/qrcode?" + toQuery(startParams), {
    method: "GET",
    headers: { "User-Agent": WEB_UA },
    signal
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
  host.signInPrompt({ qr: qrUrl, text: "请使用酷狗音乐 App 扫码登录" });

  for (let i = 0; i < 90; i++) {
    await sleep(1500, signal);
    if (signal && signal.aborted) {
      throw new Error("登录已取消");
    }
    const pollParams = buildWebLoginParams(auth, {
      plat: "4",
      srcappid: SRC_APP_ID,
      qrcode: String(key)
    });
    let res;
    try {
      res = await fetch(LOGIN_ORIGIN + "/v2/get_userinfo_qrcode?" + toQuery(pollParams), {
        method: "GET",
        headers: { "User-Agent": WEB_UA },
        signal
      });
    } catch (e) {
      if ((signal && signal.aborted) || (e && e.name === "AbortError")) {
        throw new Error("登录已取消");
      }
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
        scanned: true,
        name: String(data.nickname || "已扫码"),
        avatar: normalizeImageUrl(data.pic || "")
      });
      continue;
    }
    if (st === 4 && data.userid && data.token) {
      const sess = {
        userid: String(data.userid),
        token: String(data.token),
        nickname: String(data.nickname || ("酷狗用户 " + data.userid)),
        avatar: normalizeImageUrl(data.pic || "")
      };
      await saveKugouSession(sess);
      await setLoginStatus("二维码登录成功（" + sess.nickname + "）");
      return {
        id: sess.userid,
        name: sess.nickname,
        imageUrl: sess.avatar || undefined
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
  await setLoginStatus("网页登录成功" + (kv.userid ? "（UID: " + kv.userid + "）" : ""));
}

export async function signOut() {
  if (host.secrets && typeof host.secrets.remove === "function") {
    try { await host.secrets.remove("token"); } catch (_) {}
    try { await host.secrets.remove("userid"); } catch (_) {}
  }
  if (host.storage && typeof host.storage.remove === "function") {
    try { await host.storage.remove("kugou_session"); } catch (_) {}
  }
  await setLoginStatus("已退出登录");
  emitAccountChanged();
}

export async function action({ key }) {
  if (key === "checkStatus") {
    const acct = await account();
    const auth = await getAuthConfig();
    const status = await getLoginStatus();
    if (acct) {
      return "已登录：" + acct.name + "（UID: " + auth.userid + "）" + (status ? " · " + status : "");
    }
    if (auth.userid && auth.userid !== "0") {
      return "未登录：已填写 UserID " + auth.userid + "，但缺少 Token" + (status ? " · " + status : "");
    }
    return "当前未登录" + (status ? " · " + status : "，可点击上方「登录」或填写 Token");
  }
  if (key === "clearLogin") {
    await signOut();
    return "已退出登录并清除酷狗音乐凭据";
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
      await webLoginFlow();
    } else {
      await signOut();
    }
    return;
  }
  if (key === "token") {
    const val = String(value || "").trim();
    if (!val) {
      await signOut();
      return;
    }
    // Clear stale QR profile so a newly pasted token never shows old account info.
    if (host.storage && typeof host.storage.remove === "function") {
      try { await host.storage.remove("kugou_session"); } catch (_) {}
    }
    if (host.secrets && typeof host.secrets.set === "function") {
      try { await host.secrets.set("token", val); } catch (_) {}
    }
    await setLoginStatus("已更新手动 Token");
    emitAccountChanged();
    return;
  }
  if (key === "userid") {
    const val = String(value || "").trim();
    if (host.secrets && typeof host.secrets.set === "function" && val) {
      try { await host.secrets.set("userid", val); } catch (_) {}
    }
    emitAccountChanged();
  }
}

export async function search({ query, kind, limit, offset, signal }) {
  const q = String(query || "").trim();
  if (!q) return { tracks: [], total: 0, more: false };
  if (kind && kind !== "tracks" && kind !== "song") {
    return { artists: [], albums: [], playlists: [], total: 0, more: false };
  }
  const pagesize = Math.max(1, Math.min(Number(limit) || 20, 30));
  const off = Math.max(0, Number(offset) || 0);
  const page = Math.floor(off / pagesize) + 1;
  const auth = await getAuthConfig();

  const data = await requestGateway("/v2/search/song", {
    keyword: q,
    page,
    pagesize,
    platform: "AndroidFilter",
    iscorrection: 1,
    privilegefilter: 0,
    area_code: 1,
    dopicfull: 1
  }, auth, signal, {
    "x-router": "complexsearch.kugou.com",
    "kg-rc": "1",
    "kg-thash": "5d816a0",
    "kg-rec": "1",
    "kg-rf": "B9EDA08A64250DEFFBCADDEE00F8F25F"
  }, CLIENT_VER);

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
  const { hash, albumId, hqHash, sqHash } = parseTrackId(id);
  if (!hash) throw new Error("缺少酷狗歌曲 Hash");
  let targetQ = String(quality || "").toLowerCase();
  if (!targetQ) {
    try { targetQ = String((await host.setting("defaultQuality")) || "high").toLowerCase(); } catch (_) { targetQ = "high"; }
  }
  const specs = [];
  if (targetQ === "lossless" || targetQ === "hires") {
    specs.push({ q: "flac", h: sqHash || hash, label: "lossless" });
    specs.push({ q: "320", h: hqHash || hash, label: "high" });
    specs.push({ q: "128", h: hash, label: "standard" });
  } else if (targetQ === "standard") {
    specs.push({ q: "128", h: hash, label: "standard" });
    specs.push({ q: "320", h: hqHash || hash, label: "high" });
  } else {
    specs.push({ q: "320", h: hqHash || hash, label: "high" });
    specs.push({ q: "128", h: hash, label: "standard" });
  }
  const auth = await getAuthConfig();

  for (let i = 0; i < specs.length; i++) {
    const spec = specs[i];
    const hLower = String(spec.h || hash).toLowerCase();
    const key = signStreamKey(hLower, auth.mid, auth.userid, APP_ID);
    const res = await requestGateway("/v5/url", {
      hash: hLower,
      album_id: albumId || "0",
      album_audio_id: "0",
      area_code: "1",
      ssa_flag: "is_fromtrack",
      page_id: "151369488",
      ppage_id: "463467626,350369493,788954147",
      cdnBackup: "1",
      behavior: "play",
      cmd: "26",
      key,
      pidversion: "3001",
      pid: "2",
      quality: spec.q,
      version: STREAM_CLIENT_VER,
      vipType: auth.token ? "6" : "0",
      IsFreePart: "0"
    }, auth, signal, {
      "x-router": "trackercdn.kugou.com",
      "kg-rc": "1",
      "kg-thash": "5d816a0"
    }, STREAM_CLIENT_VER);

    const urls = res && Array.isArray(res.url) ? res.url : [];
    const picked = urls.find((u) => typeof u === "string" && u.startsWith("http"));
    if (picked) {
      const isFlac = spec.q === "flac" || picked.indexOf(".flac") >= 0;
      return {
        url: picked,
        type: isFlac ? "flac" : "mp3",
        quality: isFlac ? "lossless" : spec.label,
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
