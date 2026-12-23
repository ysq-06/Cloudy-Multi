// Cloudy 1.5.5 upstream-compatible Bilibili Music plugin

const BILI_API = "https://api.bilibili.com";
const PASSPORT_API = "https://passport.bilibili.com";
const UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36";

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

const MIXIN_KEY_ENC_TAB = [
  46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35,
  27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13,
  37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4,
  22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52
];

let wbiCache = { mixinKey: "", expiresAt: 0 };
let buvidCache = { cookie: "", expiresAt: 0 };

function stripHtmlTags(s) {
  return String(s || "").replace(/<[^>]+>/g, "").trim();
}

function parseDurationToMs(raw) {
  if (typeof raw === "number" && raw > 0) return Math.round(raw * 1000);
  const text = String(raw || "").trim();
  if (!text) return 0;
  const parts = text.split(":").map((n) => Number(n));
  if (parts.some((n) => Number.isNaN(n))) return 0;
  if (parts.length === 2) return (parts[0] * 60 + parts[1]) * 1000;
  if (parts.length === 3) return (parts[0] * 3600 + parts[1] * 60 + parts[2]) * 1000;
  return 0;
}

function normalizeImageUrl(raw) {
  if (!raw) return "";
  let s = String(raw).trim();
  if (s.startsWith("//")) return "https:" + s;
  if (s.startsWith("http://")) return "https://" + s.slice(7);
  return s;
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

async function getCookie() {
  try {
    const s = await host.setting("cookie");
    if (s && String(s).trim()) return String(s).trim();
  } catch (_) {}
  try {
    if (host.secrets && typeof host.secrets.get === "function") {
      const sec = await host.secrets.get("cookie");
      if (sec && String(sec).trim()) return String(sec).trim();
    }
  } catch (_) {}
  try {
    if (host.storage && typeof host.storage.get === "function") {
      const st = await host.storage.get("bili_cookie");
      if (st && String(st).trim()) return String(st).trim();
    }
  } catch (_) {}
  return "";
}

async function saveBiliCookie(cookie) {
  const val = String(cookie || "").trim();
  if (host.secrets && typeof host.secrets.set === "function") {
    try {
      await host.secrets.set("cookie", val);
      if (host.storage && typeof host.storage.remove === "function") {
        try { await host.storage.remove("bili_cookie"); } catch (_) {}
      }
      emitAccountChanged();
      return;
    } catch (_) {}
  }
  if (host.storage && typeof host.storage.set === "function") {
    try { await host.storage.set("bili_cookie", val); } catch (_) {}
  }
  emitAccountChanged();
}

function extractBiliCookiesFromUrl(urlStr) {
  const u = String(urlStr || "");
  const qIdx = u.indexOf("?");
  if (qIdx < 0) return "";
  const query = u.slice(qIdx + 1).split("#")[0];
  const wanted = { SESSDATA: true, bili_jct: true, DedeUserID: true, DedeUserID__ckMd5: true, sid: true };
  const pairs = [];
  const segs = query.split("&");
  for (let i = 0; i < segs.length; i++) {
    const eq = segs[i].indexOf("=");
    if (eq <= 0) continue;
    let k = segs[i].slice(0, eq);
    let v = segs[i].slice(eq + 1);
    try { k = decodeURIComponent(k); } catch (_) {}
    try { v = decodeURIComponent(v); } catch (_) {}
    if (wanted[k] && v) {
      pairs.push(k + "=" + v);
    }
  }
  return pairs.join("; ");
}

function buildHeaders(cookie) {
  const h = {
    "Referer": "https://www.bilibili.com/",
    "Origin": "https://www.bilibili.com",
    "User-Agent": UA
  };
  if (cookie) h["Cookie"] = cookie;
  return h;
}

function extractWbiKey(u) {
  const s = String(u || "");
  const slash = s.lastIndexOf("/");
  const file = slash >= 0 ? s.slice(slash + 1) : s;
  const dot = file.indexOf(".");
  return dot >= 0 ? file.slice(0, dot) : file;
}

async function ensureBuvid(signal) {
  if (buvidCache.cookie && Date.now() < buvidCache.expiresAt) {
    return buvidCache.cookie;
  }
  try {
    const res = await fetch(BILI_API + "/x/frontend/finger/spi", {
      method: "GET",
      headers: buildHeaders(""),
      signal
    });
    if (!res.ok) return "";
    const json = await res.json();
    const d = (json && json.data) || {};
    const parts = [];
    if (d.b_3) parts.push("buvid3=" + String(d.b_3));
    if (d.b_4) parts.push("buvid4=" + String(d.b_4));
    const ck = parts.join("; ");
    if (ck) {
      buvidCache = { cookie: ck, expiresAt: Date.now() + 30 * 60 * 1000 };
    }
    return ck;
  } catch (_) {
    return "";
  }
}

async function getMixinKey(cookie, signal, forceRefresh) {
  if (!forceRefresh && wbiCache.mixinKey && Date.now() < wbiCache.expiresAt) {
    return wbiCache.mixinKey;
  }
  const effectiveCookie = cookie || (await ensureBuvid(signal));
  const res = await fetch(BILI_API + "/x/web-interface/nav", {
    method: "GET",
    headers: buildHeaders(effectiveCookie),
    signal
  });
  if (!res.ok) throw new Error("获取 B 站 WBI 密钥失败: HTTP " + res.status);
  const data = await res.json();
  const wbiImg = data && data.data && data.data.wbi_img;
  const imgKey = extractWbiKey(wbiImg && wbiImg.img_url);
  const subKey = extractWbiKey(wbiImg && wbiImg.sub_url);
  const rawKey = imgKey + subKey;
  if (!rawKey) throw new Error("B 站未返回有效 WBI img/sub 参数");
  let mixed = "";
  for (let i = 0; i < MIXIN_KEY_ENC_TAB.length; i++) {
    const idx = MIXIN_KEY_ENC_TAB[i];
    if (idx < rawKey.length) mixed += rawKey.charAt(idx);
  }
  const mixinKey = mixed.slice(0, 32);
  wbiCache = { mixinKey, expiresAt: Date.now() + 10 * 60 * 1000 };
  return mixinKey;
}

async function signWbiQuery(params, cookie, signal, forceRefresh) {
  const mixinKey = await getMixinKey(cookie, signal, forceRefresh);
  const signed = Object.assign({}, params, {
    wts: Math.floor(Date.now() / 1000)
  });
  const keys = Object.keys(signed).sort();
  const parts = [];
  for (let i = 0; i < keys.length; i++) {
    const k = keys[i];
    const cleanVal = String(signed[k]).replace(/[!'()*]/g, "");
    parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(cleanVal));
  }
  const qs = parts.join("&");
  const wRid = String(host.crypto.md5(qs + mixinKey) || "").toLowerCase();
  return qs + "&w_rid=" + wRid;
}

async function biliGet(path, params, useWbi, signal) {
  const userCookie = await getCookie();
  let effectiveCookie = userCookie || (await ensureBuvid(signal));
  let qs = useWbi ? await signWbiQuery(params, effectiveCookie, signal, false) : toQuery(params);
  let res = await fetch(BILI_API + path + (qs ? "?" + qs : ""), {
    method: "GET",
    headers: buildHeaders(effectiveCookie),
    signal
  });
  let parsed = null;
  if (res.ok) {
    parsed = await res.json();
  }
  const blocked = res.status === 412 || (parsed && (Number(parsed.code) === -352 || Number(parsed.code) === -412 || Number(parsed.code) === -403));
  if (useWbi && blocked) {
    wbiCache = { mixinKey: "", expiresAt: 0 };
    if (!userCookie) {
      buvidCache = { cookie: "", expiresAt: 0 };
      effectiveCookie = await ensureBuvid(signal);
    }
    qs = await signWbiQuery(params, effectiveCookie, signal, true);
    res = await fetch(BILI_API + path + (qs ? "?" + qs : ""), {
      method: "GET",
      headers: buildHeaders(effectiveCookie),
      signal
    });
    if (!res.ok) throw new Error("B 站接口 HTTP " + res.status);
    return await res.json();
  }
  if (!res.ok) throw new Error("B 站接口 HTTP " + res.status);
  return parsed;
}

function parseTrackId(id) {
  const raw = String(id || "").trim();
  const idx = raw.indexOf(":");
  if (idx >= 0) {
    return { bvid: raw.slice(0, idx), cid: raw.slice(idx + 1) };
  }
  return { bvid: raw, cid: "" };
}

export async function account() {
  const cookie = await getCookie();
  if (!cookie) return null;
  try {
    const res = await fetch(BILI_API + "/x/web-interface/nav", {
      method: "GET",
      headers: buildHeaders(cookie)
    });
    if (!res.ok) return null;
    const data = await res.json();
    if (!data || !data.data || !data.data.isLogin) return null;
    return {
      id: String(data.data.mid || "bili"),
      name: String(data.data.uname || "B 站用户"),
      imageUrl: normalizeImageUrl((data.data && data.data.face) || "")
    };
  } catch (_) {
    return { id: "bili", name: "已配置 B 站 Cookie" };
  }
}

function extractBiliCookiesFromHeaders(headers) {
  if (!headers) return "";
  let rawList = [];
  if (typeof headers.getSetCookie === "function") {
    try { rawList = headers.getSetCookie() || []; } catch (_) {}
  }
  if ((!rawList || rawList.length === 0) && typeof headers.get === "function") {
    try {
      const single = headers.get("set-cookie");
      if (single) rawList = [String(single)];
    } catch (_) {}
  }
  if (!rawList || rawList.length === 0) return "";
  const joined = rawList.join("\n");
  const wanted = ["SESSDATA", "bili_jct", "DedeUserID", "DedeUserID__ckMd5", "sid", "buvid3", "buvid4"];
  const pairs = [];
  const seen = {};
  for (let i = 0; i < wanted.length; i++) {
    const key = wanted[i];
    const re = new RegExp("(?:^|[;\\s,])" + key + "=([^;\\s,]+)");
    const m = joined.match(re);
    if (m && m[1] && !seen[key]) {
      seen[key] = true;
      pairs.push(key + "=" + m[1]);
    }
  }
  return pairs.join("; ");
}

export async function signIn(arg) {
  const signal = arg && arg.signal;
  if (signal && signal.aborted) {
    throw new Error("登录已取消");
  }
  const genRes = await fetch(PASSPORT_API + "/x/passport-login/web/qrcode/generate", {
    method: "GET",
    headers: buildHeaders(""),
    signal
  });
  if (!genRes.ok) {
    throw new Error("获取 B 站登录二维码失败 (" + genRes.status + ")");
  }
  const genJson = await genRes.json();
  const key = (genJson && genJson.data && genJson.data.qrcode_key) || "";
  const url = (genJson && genJson.data && genJson.data.url) || "";
  if (!key || !url) {
    throw new Error("B 站接口未返回有效二维码");
  }
  host.signInPrompt({ qr: String(url), text: "请使用哔哩哔哩 App 扫码登录" });

  for (let i = 0; i < 90; i++) {
    await sleep(2000, signal);
    if (signal && signal.aborted) {
      throw new Error("登录已取消");
    }
    let pollRes;
    try {
      const qs = toQuery({ qrcode_key: String(key), source: "main-fe-header" });
      pollRes = await fetch(PASSPORT_API + "/x/passport-login/web/qrcode/poll?" + qs, {
        method: "GET",
        headers: buildHeaders(""),
        signal
      });
    } catch (e) {
      if ((signal && signal.aborted) || (e && e.name === "AbortError")) {
        throw new Error("登录已取消");
      }
      continue;
    }
    if (!pollRes.ok) continue;
    const pollJson = await pollRes.json();
    const data = (pollJson && pollJson.data) || {};
    const code = Number(data.code);
    if (code === 86038 || code === 86039) {
      throw new Error("B 站二维码已过期，请刷新重试");
    }
    if (code === 86090) {
      host.signInPrompt({ scanned: true, name: "已扫码，请在手机确认" });
      continue;
    }
    if (code === 0) {
      let cookieStr = extractBiliCookiesFromUrl(data.url || "");
      if (!cookieStr || cookieStr.indexOf("SESSDATA=") < 0) {
        const headerCookie = extractBiliCookiesFromHeaders(pollRes.headers);
        if (headerCookie) {
          cookieStr = cookieStr ? cookieStr + "; " + headerCookie : headerCookie;
        }
      }
      if (!cookieStr) {
        throw new Error("登录成功但未解析到 B 站凭据，请重扫码或手动填 SESSDATA");
      }
      await saveBiliCookie(cookieStr);
      const acct = await account();
      return acct || { id: "bili", name: "B 站已登录" };
    }
  }
  throw new Error("B 站二维码登录超时");
}

export async function signOut() {
  if (host.secrets && typeof host.secrets.remove === "function") {
    try { await host.secrets.remove("cookie"); } catch (_) {}
  }
  if (host.storage && typeof host.storage.remove === "function") {
    try { await host.storage.remove("bili_cookie"); } catch (_) {}
  }
  emitAccountChanged();
}

export async function action({ key }) {
  if (key === "checkStatus") {
    const cookie = await getCookie();
    if (!cookie) {
      return "当前未登录，可点击上方「登录」或填写含 SESSDATA 的 Cookie";
    }
    const acct = await account();
    if (acct) {
      return "已登录：" + acct.name + "（UID: " + acct.id + "）";
    }
    return "已填写 Cookie，但校验未通过（可能已过期）";
  }
  if (key === "clearLogin") {
    await signOut();
    return "已退出登录并清除 B 站 Cookie";
  }
  return "";
}

export async function setSetting({ key, value }) {
  if (key === "webLogin") {
    if (String(value) === "true") {
      const res = await host.webSignIn({
        url: "https://passport.bilibili.com/login",
        cookiesOf: "https://api.bilibili.com/",
        until: ["SESSDATA"],
        userAgent: UA
      });
      if (!res || !res.cookie) {
        throw new Error("未获取到 B 站登录 Cookie");
      }
      await saveBiliCookie(res.cookie);
    } else {
      await signOut();
    }
    return;
  }
  if (key === "cookie") {
    const val = String(value || "").trim();
    if (val) {
      await saveBiliCookie(val);
    } else {
      await signOut();
    }
  }
}

export async function search({ query, kind, limit, offset, signal }) {
  const k = String(kind || "").toLowerCase();
  if (k && k !== "tracks" && k !== "song") {
    return { tracks: [], artists: [], albums: [], playlists: [], total: 0, more: false };
  }
  const q = String(query || "").trim();
  if (!q) return { tracks: [], total: 0, more: false };
  const pageSize = Math.max(1, Math.min(Number(limit) || 20, 40));
  const off = Math.max(0, Number(offset) || 0);
  const page = Math.floor(off / pageSize) + 1;

  const data = await biliGet("/x/web-interface/wbi/search/type", {
    search_type: "video",
    keyword: q,
    page,
    page_size: pageSize
  }, true, signal);

  const list = data && data.data && Array.isArray(data.data.result) ? data.data.result : [];
  const tracks = [];
  for (let i = 0; i < list.length; i++) {
    const item = list[i];
    if (!item || !item.bvid) continue;
    const author = String(item.author || "UP 主").trim();
    tracks.push({
      id: String(item.bvid),
      name: stripHtmlTags(item.title || item.bvid),
      artists: author ? [{ name: author }] : [],
      album: {
        name: "B 站音频",
        imageUrl: normalizeImageUrl(item.pic || "")
      },
      duration: parseDurationToMs(item.duration)
    });
  }
  const total = Number((data && data.data && data.data.numResults) || tracks.length);
  return {
    tracks,
    total,
    more: off + tracks.length < total
  };
}

async function resolveCid(bvid, cid, signal) {
  if (cid) return cid;
  const view = await biliGet("/x/web-interface/view", { bvid }, false, signal);
  const resolved = view && view.data && (view.data.cid || (Array.isArray(view.data.pages) && view.data.pages[0] && view.data.pages[0].cid));
  if (!resolved) throw new Error("未获取到 B 站视频 cid");
  return String(resolved);
}

export async function stream({ id, quality, signal }) {
  const parsed = parseTrackId(id);
  if (!parsed.bvid) throw new Error("缺少 B 站 bvid");
  const cid = await resolveCid(parsed.bvid, parsed.cid, signal);

  let targetQ = String(quality || "").toLowerCase();
  if (!targetQ) {
    try { targetQ = String((await host.setting("defaultQuality")) || "high").toLowerCase(); } catch (_) { targetQ = "high"; }
  }

  const data = await biliGet("/x/player/wbi/playurl", {
    bvid: parsed.bvid,
    cid,
    fnval: 4048,
    fnver: 0,
    fourk: 1,
    qn: 80
  }, true, signal);

  const dashAudio = data && data.data && data.data.dash && Array.isArray(data.data.dash.audio)
    ? data.data.dash.audio
    : [];
  const flacAudio = data && data.data && data.data.dash && data.data.dash.flac && data.data.dash.flac.audio;
  const candidates = [];
  if (flacAudio && (flacAudio.baseUrl || flacAudio.base_url)) {
    candidates.push({ url: flacAudio.baseUrl || flacAudio.base_url, id: Number(flacAudio.id || 30251), type: "flac", q: "lossless" });
  }
  const sortedDash = dashAudio.slice().sort((a, b) => Number(b.id || 0) - Number(a.id || 0));
  for (let i = 0; i < sortedDash.length; i++) {
    const a = sortedDash[i];
    const u = a && (a.baseUrl || a.base_url);
    if (!u) continue;
    const aid = Number(a.id || 0);
    candidates.push({
      url: u,
      id: aid,
      type: "m4a",
      q: aid >= 30280 ? "high" : "standard"
    });
  }
  if (candidates.length > 0) {
    let chosen = candidates[0];
    if (targetQ === "standard") {
      chosen = candidates[candidates.length - 1];
    } else if (targetQ === "high") {
      chosen = candidates.find((c) => c.q === "high") || candidates[0];
    }
    return {
      url: chosen.url,
      type: chosen.type,
      quality: chosen.q,
      headers: {
        "Referer": "https://www.bilibili.com/",
        "Origin": "https://www.bilibili.com",
        "User-Agent": UA
      }
    };
  }
  const durl = data && data.data && Array.isArray(data.data.durl) && data.data.durl[0];
  if (durl && durl.url) {
    return {
      url: String(durl.url),
      type: "m4a",
      quality: "standard",
      headers: { "Referer": "https://www.bilibili.com/", "User-Agent": UA }
    };
  }
  throw new Error("未获取到 B 站可播放音频流");
}

function fmtLrcTime(sec) {
  const s = Math.max(0, Number(sec) || 0);
  const min = Math.floor(s / 60);
  const rem = s - min * 60;
  const mm = ("00" + min).slice(-2);
  const ss = ("00" + Math.floor(rem)).slice(-2);
  const cs = ("00" + Math.floor((rem - Math.floor(rem)) * 100)).slice(-2);
  return "[" + mm + ":" + ss + "." + cs + "]";
}

export async function lyrics({ id, signal }) {
  const parsed = parseTrackId(id);
  if (!parsed.bvid) return { lrc: "", translation: "" };
  try {
    const cid = await resolveCid(parsed.bvid, parsed.cid, signal);
    const data = await biliGet("/x/player/wbi/v2", { bvid: parsed.bvid, cid }, true, signal);
    const subs = data && data.data && data.data.subtitle && Array.isArray(data.data.subtitle.subtitles)
      ? data.data.subtitle.subtitles
      : [];
    const sub = subs.find((x) => x && x.subtitle_url);
    if (!sub) return { lrc: "", translation: "" };
    const subRes = await fetch(normalizeImageUrl(sub.subtitle_url), {
      method: "GET",
      headers: buildHeaders(""),
      signal
    });
    if (!subRes.ok) return { lrc: "", translation: "" };
    const subData = await subRes.json();
    const body = subData && Array.isArray(subData.body) ? subData.body : [];
    const lrcLines = [];
    for (let i = 0; i < body.length; i++) {
      const line = body[i];
      if (!line || !line.content) continue;
      lrcLines.push(fmtLrcTime(line.from) + String(line.content).trim());
    }
    return { lrc: lrcLines.join("\n"), translation: "" };
  } catch (_) {
    return { lrc: "", translation: "" };
  }
}
