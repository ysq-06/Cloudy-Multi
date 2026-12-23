// Cloudy 1.5.5 upstream-compatible QQ Music plugin

const UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36";
const MUSICU_URL = "https://u.y.qq.com/cgi-bin/musicu.fcg";
const STREAM_URL = "https://u6.y.qq.com/cgi-bin/musics.fcg";
const LYRIC_URL = "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg";
const DISS_URL = "https://c.y.qq.com/qzone/fcg-bin/fcg_ucc_getcdinfo_bydissid.fcg";
const PROFILE_URL = "https://c.y.qq.com/rsc/fcgi-bin/fcg_get_profile_homepage.fcg";
const WX_APPID = "wx48db31d50e334801";
const WX_REDIRECT_URI = "https://y.qq.com/portal/wx_redirect.html?login_type=2&surl=https://y.qq.com/";
const WX_CONNECT_URL = "https://open.weixin.qq.com/connect/qrconnect";
const WX_POLL_URL = "https://lp.open.weixin.qq.com/connect/l/qrconnect";

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

const QUALITY_PROFILES = {
  hires: [
    { prefix: "AI00", ext: "flac", q: "hires", type: "flac" },
    { prefix: "F000", ext: "flac", q: "lossless", type: "flac" },
    { prefix: "M800", ext: "mp3", q: "high", type: "mp3" },
    { prefix: "M500", ext: "mp3", q: "standard", type: "mp3" }
  ],
  lossless: [
    { prefix: "F000", ext: "flac", q: "lossless", type: "flac" },
    { prefix: "M800", ext: "mp3", q: "high", type: "mp3" },
    { prefix: "M500", ext: "mp3", q: "standard", type: "mp3" }
  ],
  high: [
    { prefix: "M800", ext: "mp3", q: "high", type: "mp3" },
    { prefix: "M500", ext: "mp3", q: "standard", type: "mp3" }
  ],
  standard: [
    { prefix: "M500", ext: "mp3", q: "standard", type: "mp3" },
    { prefix: "C400", ext: "m4a", q: "standard", type: "m4a" }
  ]
};

const B64_ALPHA = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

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
    for (let i = 0; i < bytes.length; i++) {
      out += String.fromCharCode(bytes[i]);
    }
    return out;
  }
}

function toQuery(params) {
  const parts = [];
  for (const k of Object.keys(params)) {
    const v = params[k];
    if (v !== undefined && v !== null) {
      parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(String(v)));
    }
  }
  return parts.join("&");
}

let ignoredSettingCookie = "";

async function getCookie() {
  try {
    if (host.secrets && typeof host.secrets.get === "function") {
      const sec = await host.secrets.get("cookie");
      if (sec && String(sec).trim()) return String(sec).trim();
    }
  } catch (_) {}
  try {
    if (host.storage && typeof host.storage.get === "function") {
      const st = await host.storage.get("cookie");
      if (st && String(st).trim()) return String(st).trim();
    }
  } catch (_) {}
  try {
    const s = await host.setting("cookie");
    const settingVal = s ? String(s).trim() : "";
    if (settingVal) {
      let ignored = ignoredSettingCookie;
      if (!ignored && host.storage && typeof host.storage.get === "function") {
        try {
          const storedIgnored = await host.storage.get("qq_ignored_cookie");
          if (storedIgnored) {
            ignored = String(storedIgnored).trim();
            ignoredSettingCookie = ignored;
          }
        } catch (_) {}
      }
      if (!ignored || settingVal !== ignored) {
        return settingVal;
      }
    }
  } catch (_) {}
  return "";
}

function emitAccountChanged() {
  if (host.emit && typeof host.emit === "function") {
    try { host.emit("accountChanged", null); } catch (_) {}
  }
}

async function saveCookie(cookie) {
  const val = String(cookie || "").trim();
  if (val) {
    ignoredSettingCookie = "";
    if (host.storage && typeof host.storage.remove === "function") {
      try { await host.storage.remove("qq_ignored_cookie"); } catch (_) {}
    }
  }
  if (host.secrets && typeof host.secrets.set === "function") {
    try {
      await host.secrets.set("cookie", val);
      // Do not leave a plaintext copy in plugin storage when secrets works.
      if (host.storage && typeof host.storage.remove === "function") {
        try { await host.storage.remove("cookie"); } catch (_) {}
      }
      return;
    } catch (_) {}
  }
  if (host.storage && typeof host.storage.set === "function") {
    try { await host.storage.set("cookie", val); } catch (_) {}
  }
}

function parseCookieField(cookie, key) {
  if (!cookie) return "";
  const segs = cookie.split(";");
  for (let i = 0; i < segs.length; i++) {
    const seg = segs[i].trim();
    const eq = seg.indexOf("=");
    if (eq <= 0) continue;
    if (seg.slice(0, eq).trim() === key) {
      return seg.slice(eq + 1).trim();
    }
  }
  return "";
}

function buildHeaders(cookie, extra) {
  const h = {
    "Referer": "https://y.qq.com/",
    "Origin": "https://y.qq.com",
    "User-Agent": UA
  };
  if (cookie) h["Cookie"] = cookie;
  if (extra) {
    for (const k of Object.keys(extra)) h[k] = extra[k];
  }
  return h;
}

async function musicu(payload, signal, url, extraComm) {
  const cookie = await getCookie();
  const rawUin = parseCookieField(cookie, "uin") || parseCookieField(cookie, "wxuin") || "0";
  const uin = rawUin.replace(/^o0*/i, "") || "0";
  const authst = parseCookieField(cookie, "qqmusic_key") || parseCookieField(cookie, "qm_keyst");
  const comm = Object.assign({
    ct: "19",
    cv: "1859",
    uin: uin,
    format: "json",
    inCharset: "utf-8",
    outCharset: "utf-8"
  }, extraComm || {});
  if (authst && !comm.authst) {
    comm.authst = authst;
  }
  const body = Object.assign({ comm }, payload);
  const res = await fetch(url || MUSICU_URL, {
    method: "POST",
    headers: buildHeaders(cookie, { "Content-Type": "application/json" }),
    body: JSON.stringify(body),
    signal
  });
  if (!res.ok) {
    throw new Error("QQ API HTTP " + res.status);
  }
  return await res.json();
}

function coverUrl(albumMid) {
  if (!albumMid) return "";
  return "https://y.gtimg.cn/music/photo_new/T002R300x300M000" + albumMid + ".jpg";
}

function mapTrack(item) {
  if (!item) return null;
  const mid = String(item.mid || item.songmid || "").trim();
  if (!mid) return null;
  const mediaMid = String((item.file && (item.file.media_mid || item.file.mediaMid)) || item.strMediaMid || "").trim();
  const compositeId = mediaMid && mediaMid !== mid ? mid + "|" + mediaMid : mid;
  const singerList = Array.isArray(item.singer) ? item.singer : [];
  const artists = singerList
    .filter((s) => s && s.name)
    .map((s) => ({ id: s.mid ? String(s.mid) : undefined, name: String(s.name) }));
  const albumObj = item.album || {};
  const albumMid = albumObj.mid || item.albummid || "";
  const albumName = albumObj.name || item.albumname || "";
  const intervalSec = Number(item.interval || 0);
  return {
    id: compositeId,
    name: String(item.name || item.title || item.songname || ""),
    artists,
    album: {
      id: albumMid ? String(albumMid) : undefined,
      name: String(albumName),
      imageUrl: coverUrl(albumMid)
    },
    duration: intervalSec > 0 ? Math.round(intervalSec * 1000) : 0
  };
}

function parseTrackId(id) {
  const raw = String(id || "").trim();
  const idx = raw.indexOf("|");
  if (idx >= 0) {
    return { songmid: raw.slice(0, idx), mediaMid: raw.slice(idx + 1) || raw.slice(0, idx) };
  }
  return { songmid: raw, mediaMid: raw };
}

function cleanNumericQQ(uin) {
  return String(uin || "").trim().replace(/^o/i, "").replace(/^0+/, "");
}

function defaultQQAvatar(uin) {
  const clean = cleanNumericQQ(uin);
  if (!/^\d{5,11}$/.test(clean)) return "";
  return "https://q1.qlogo.cn/g?b=qq&nk=" + clean + "&s=100";
}

function normalizeQQAvatar(raw) {
  const u = String(raw || "").trim();
  if (!u) return "";
  if (u.startsWith("//")) return "https:" + u;
  if (u.startsWith("http://")) return "https://" + u.slice(7);
  return u;
}

function hash33(str) {
  let seed = 5381;
  const s = String(str || "");
  for (let i = 0; i < s.length; i++) {
    seed = ((seed << 5) + seed + s.charCodeAt(i)) & 0x7fffffff;
  }
  return seed;
}

function firstNonEmpty() {
  for (let i = 0; i < arguments.length; i++) {
    const s = String(arguments[i] || "").trim();
    if (s) return s;
  }
  return "";
}

let lastProfileAttemptUin = "";

async function fetchAndCacheQQProfile(cookie, uin, key) {
  const clean = cleanNumericQQ(uin);
  if (!clean) return { nick: "", avatar: "" };
  let nick = "";
  let avatar = "";
  const lowerKey = String(key || "").toLowerCase();
  const skipNetwork = !key || key.length < 8 || lowerKey.indexOf("mock") >= 0 || lowerKey.indexOf("test") >= 0 || lowerKey.indexOf("fixture") >= 0;
  if (!skipNetwork) {
    const gtk = hash33(key);
    // Tier 1: modern musicu GetLoginUserInfo
    try {
      const res = await fetch(MUSICU_URL, {
        method: "POST",
        headers: { "Content-Type": "application/json", "User-Agent": UA, "Referer": "https://y.qq.com/", "Cookie": cookie },
        body: JSON.stringify({
          comm: { uin: clean, authst: key, format: "json", ct: 24, cv: 4747474, g_tk: gtk },
          req_0: { module: "music.UserInfo.userInfoServer", method: "GetLoginUserInfo", param: {} }
        })
      });
      if (res.ok) {
        const data = await res.json();
        const req0 = data && data.req_0;
        if (Number(data && data.code) === 0 && req0 && Number(req0.code) === 0 && req0.data) {
          const d = req0.data;
          const info = d.info || {};
          const creator = d.creator || {};
          const n = firstNonEmpty(info.nick, d.nick, d.nickname, creator.nick);
          if (n && n !== clean) nick = n;
          avatar = normalizeQQAvatar(firstNonEmpty(info.logo, info.headurl, info.headpic, d.logo, d.headurl, d.headpic, creator.headpic, creator.headurl));
        }
      }
    } catch (_) {}

    // Tier 2: legacy profile homepage CGI with reqfrom/reqtype/g_tk
    if (!nick || !avatar) {
      try {
        const res = await fetch(
          PROFILE_URL + "?format=json&inCharset=utf8&outCharset=utf-8&cid=205360838&reqfrom=1&reqtype=0&g_tk=" + gtk + "&userid=" + encodeURIComponent(clean),
          {
            method: "GET",
            headers: { "User-Agent": UA, "Referer": "https://y.qq.com/", "Cookie": cookie }
          }
        );
        if (res.ok) {
          const data = await res.json();
          if (Number(data && data.code) === 0) {
            const creator = data && data.data && data.data.creator;
            if (creator) {
              if (!nick) {
                const n = firstNonEmpty(creator.nick);
                if (n && n !== clean) nick = n;
              }
              if (!avatar) {
                avatar = normalizeQQAvatar(firstNonEmpty(creator.headpic, creator.headurl));
              }
            }
          }
        }
      } catch (_) {}
    }

    // Tier 3: creator info from user's own playlist
    if (!nick) {
      try {
        const plRes = await fetch(MUSICU_URL, {
          method: "POST",
          headers: { "Content-Type": "application/json", "User-Agent": UA, "Referer": "https://y.qq.com/", "Cookie": cookie },
          body: JSON.stringify({
            comm: { uin: clean, authst: key, format: "json", ct: 24, cv: 0 },
            req_0: { module: "music.musicasset.PlaylistBaseRead", method: "GetPlaylistByUin", param: { uin: clean } }
          })
        });
        if (plRes.ok) {
          const plData = await plRes.json();
          const list = plData && plData.req_0 && plData.req_0.data && plData.req_0.data.v_playlist;
          if (Array.isArray(list)) {
            let tid = 0;
            for (const item of list) {
              if (!item.invalid && item.tid > 0 && Number(item.dirId) === 201) {
                tid = item.tid;
                break;
              }
            }
            if (!tid) {
              for (const item of list) {
                if (!item.invalid && item.tid > 0) {
                  tid = item.tid;
                  break;
                }
              }
            }
            if (tid > 0) {
              const infoRes = await fetch(MUSICU_URL, {
                method: "POST",
                headers: { "Content-Type": "application/json", "User-Agent": UA, "Referer": "https://y.qq.com/", "Cookie": cookie },
                body: JSON.stringify({
                  comm: { ct: 24, cv: 0 },
                  req_1: {
                    module: "music.srfDissInfo.aiDissInfo",
                    method: "uniform_get_Dissinfo",
                    param: { disstid: tid, enc_host_uin: "", tag: 1, userinfo: 1, song_begin: 0, song_num: 1 }
                  }
                })
              });
              if (infoRes.ok) {
                const infoData = await infoRes.json();
                const creator = infoData && infoData.req_1 && infoData.req_1.data && infoData.req_1.data.dirinfo && infoData.req_1.data.dirinfo.creator;
                if (creator) {
                  const n = firstNonEmpty(creator.nick);
                  if (n && n !== clean) nick = n;
                  if (!avatar) avatar = normalizeQQAvatar(firstNonEmpty(creator.headurl, creator.headpic));
                }
              }
            }
          }
        }
      } catch (_) {}
    }
  }
  if (!avatar) avatar = defaultQQAvatar(clean);
  if (host.storage && typeof host.storage.set === "function") {
    if (nick) {
      try { await host.storage.set("qq_nick", nick); } catch (_) {}
    }
    if (avatar) {
      try { await host.storage.set("qq_avatar", avatar); } catch (_) {}
    }
  }
  return { nick, avatar };
}

export async function account() {
  const cookie = await getCookie();
  if (!cookie) return null;
  const uin = parseCookieField(cookie, "uin") || parseCookieField(cookie, "p_uin") || parseCookieField(cookie, "wxuin");
  const key = parseCookieField(cookie, "qqmusic_key") || parseCookieField(cookie, "qm_keyst");
  if (!uin && !key) return null;
  const cleanUin = cleanNumericQQ(uin);
  let nick = "";
  let avatar = "";
  let storedUin = "";
  try {
    if (host.storage && typeof host.storage.get === "function") {
      storedUin = String((await host.storage.get("qq_profile_uin")) || "").trim();
      if (!storedUin || storedUin === cleanUin) {
        const savedNick = await host.storage.get("qq_nick");
        if (savedNick && String(savedNick).trim()) nick = String(savedNick).trim();
        const savedAvatar = await host.storage.get("qq_avatar");
        if (savedAvatar && String(savedAvatar).trim()) avatar = normalizeQQAvatar(savedAvatar);
      }
    }
  } catch (_) {}
  if ((!nick || !avatar) && cleanUin && lastProfileAttemptUin !== cleanUin) {
    lastProfileAttemptUin = cleanUin;
    const prof = await fetchAndCacheQQProfile(cookie, cleanUin, key);
    if (prof.nick) nick = prof.nick;
    if (prof.avatar) avatar = prof.avatar;
    if (host.storage && typeof host.storage.set === "function") {
      try { await host.storage.set("qq_profile_uin", cleanUin); } catch (_) {}
    }
  }
  if (!avatar) avatar = defaultQQAvatar(cleanUin);
  return {
    id: String(cleanUin || uin || "qq_cookie"),
    name: nick || (cleanUin ? "QQ " + cleanUin : "已配置 Cookie"),
    imageUrl: avatar || undefined
  };
}

let bgLoginGen = 0;
let lastLoginStatus = "";

async function setLoginStatus(msg) {
  const text = String(msg || "").trim();
  lastLoginStatus = text;
  if (host.storage && typeof host.storage.set === "function") {
    try { await host.storage.set("qq_login_status", text); } catch (_) {}
  }
}

async function getLoginStatus() {
  if (host.storage && typeof host.storage.get === "function") {
    try {
      const saved = await host.storage.get("qq_login_status");
      if (saved && String(saved).trim()) return String(saved).trim();
    } catch (_) {}
  }
  return lastLoginStatus;
}

async function fetchWeChatUUID(signal) {
  const connectQs = toQuery({
    appid: WX_APPID,
    redirect_uri: WX_REDIRECT_URI,
    response_type: "code",
    scope: "snsapi_login",
    state: "STATE",
    href: "https://y.qq.com/mediastyle/music_v17/src/css/popup_wechat.css"
  });
  const pageRes = await fetch(WX_CONNECT_URL + "?" + connectQs + "#wechat_redirect", {
    method: "GET",
    headers: { "User-Agent": UA },
    signal
  });
  if (!pageRes.ok) {
    throw new Error("获取微信登录二维码失败: HTTP " + pageRes.status);
  }
  const pageHtml = await pageRes.text();
  const uuidMatch = pageHtml.match(/uuid=([a-zA-Z0-9_-]+)"/);
  const uuid = uuidMatch && uuidMatch[1] ? String(uuidMatch[1]).trim() : "";
  if (!uuid) {
    throw new Error("未能从微信登录页解析二维码 uuid");
  }
  return uuid;
}

async function pollWeChatQR(uuid, signal, gen) {
  let last = "";
  const deadline = Date.now() + 180 * 1000;
  while (Date.now() < deadline) {
    if (gen !== bgLoginGen || (signal && signal.aborted)) {
      throw new Error("登录已取消");
    }
    const pollParams = { uuid, _: String(Date.now()) };
    if (last) pollParams.last = last;
    let pollText = "";
    try {
      const pollRes = await fetch(WX_POLL_URL + "?" + toQuery(pollParams), {
        method: "GET",
        headers: {
          "Referer": "https://open.weixin.qq.com/",
          "User-Agent": UA
        },
        signal
      });
      if (gen !== bgLoginGen || (signal && signal.aborted)) {
        throw new Error("登录已取消");
      }
      if (!pollRes.ok) {
        await sleep(500);
        if (gen !== bgLoginGen || (signal && signal.aborted)) {
          throw new Error("登录已取消");
        }
        continue;
      }
      pollText = await pollRes.text();
      if (gen !== bgLoginGen || (signal && signal.aborted)) {
        throw new Error("登录已取消");
      }
    } catch (e) {
      if (gen !== bgLoginGen || (signal && signal.aborted) || (e && e.name === "AbortError")) {
        throw e;
      }
      await sleep(500);
      if (gen !== bgLoginGen || (signal && signal.aborted)) {
        throw new Error("登录已取消");
      }
      continue;
    }

    const m = pollText.match(/window\.wx_errcode=(\d+);\s*window\.wx_code='([^']*)'/);
    if (!m) {
      await sleep(300);
      continue;
    }
    const errcode = m[1];
    const wxCode = m[2];
    if (errcode === "408") {
      await sleep(300);
      continue;
    }
    if (errcode === "404") {
      last = "404";
      await setLoginStatus("微信已扫码，等待手机端确认");
      host.signInPrompt({ name: "已扫码，请在微信点击确认登录" });
      continue;
    }
    if (errcode === "402") {
      const msg = "微信登录二维码已过期，请重新扫码";
      await setLoginStatus("微信扫码登录失败：" + msg);
      throw new Error(msg);
    }
    if (errcode === "403") {
      const msg = "已在手机端取消登录";
      await setLoginStatus("微信扫码登录失败：" + msg);
      throw new Error(msg);
    }
    if (errcode === "405") {
      if (!wxCode) {
        const msg = "微信扫码成功但未返回授权码";
        await setLoginStatus("微信扫码登录失败：" + msg);
        throw new Error(msg);
      }
      const exRes = await fetch(MUSICU_URL, {
        method: "POST",
        headers: {
          "Referer": "https://y.qq.com/",
          "Origin": "https://y.qq.com",
          "User-Agent": UA,
          "Content-Type": "application/json"
        },
        body: JSON.stringify({
          comm: { ct: 24, cv: 0, tmeLoginType: 1 },
          req: {
            module: "music.login.LoginServer",
            method: "Login",
            param: { code: wxCode, strAppid: WX_APPID }
          }
        }),
        signal
      });
      if (gen !== bgLoginGen || (signal && signal.aborted)) {
        throw new Error("登录已取消");
      }
      if (!exRes.ok) {
        const msg = "QQ 音乐登录交换凭据失败: HTTP " + exRes.status;
        await setLoginStatus("微信扫码登录失败：" + msg);
        throw new Error(msg);
      }
      const out = await exRes.json();
      if (gen !== bgLoginGen || (signal && signal.aborted)) {
        throw new Error("登录已取消");
      }
      if (!out || Number(out.code) !== 0 || !out.req || Number(out.req.code) !== 0) {
        const c1 = out && out.code !== undefined ? out.code : "?";
        const c2 = out && out.req && out.req.code !== undefined ? out.req.code : "?";
        const msg = "QQ 音乐扫码登录失败 (" + c1 + "/" + c2 + ")";
        await setLoginStatus("微信扫码登录失败：" + msg);
        throw new Error(msg);
      }
      const d = out.req.data || {};
      const id = String(d.musicid || d.uin || "").trim();
      const musickey = String(d.musickey || "").trim();
      const loginType = d.loginType !== undefined && d.loginType !== null ? Number(d.loginType) : 1;
      const nick = firstNonEmpty(d.nick, d.nickname, d.str_nick);
      let avatar = normalizeQQAvatar(firstNonEmpty(d.headurl, d.headpic, d.logo)) || defaultQQAvatar(id);
      if (!id || id === "0" || !musickey) {
        const msg = "QQ 音乐登录未返回有效密钥";
        await setLoginStatus("微信扫码登录失败：" + msg);
        throw new Error(msg);
      }
      const cookieStr = "uin=" + id + "; qm_keyst=" + musickey + "; qqmusic_key=" + musickey + "; tmeLoginType=" + loginType;
      if (gen !== bgLoginGen || (signal && signal.aborted)) {
        throw new Error("登录已取消");
      }
      await saveCookie(cookieStr);
      lastProfileAttemptUin = cleanNumericQQ(id);
      if (host.storage && typeof host.storage.remove === "function") {
        try { await host.storage.remove("qq_nick"); } catch (_) {}
        try { await host.storage.remove("qq_avatar"); } catch (_) {}
      }
      if (host.storage && typeof host.storage.set === "function") {
        try { await host.storage.set("qq_profile_uin", cleanNumericQQ(id)); } catch (_) {}
        if (nick) {
          try { await host.storage.set("qq_nick", nick); } catch (_) {}
        }
        if (avatar) {
          try { await host.storage.set("qq_avatar", avatar); } catch (_) {}
        }
      }
      if (!nick || !avatar) {
        const prof = await fetchAndCacheQQProfile(cookieStr, id, musickey);
        if (!nick && prof.nick) d.nick = prof.nick;
        if (!avatar && prof.avatar) avatar = prof.avatar;
      }
      const displayName = nick || d.nick || ("QQ " + id);
      await setLoginStatus("已登录：" + displayName + " [微信扫码]");
      emitAccountChanged();
      return { id, name: displayName, imageUrl: avatar || undefined };
    }
  }
  const timeoutMsg = "微信登录二维码已超时，请重新扫码";
  await setLoginStatus("微信扫码登录失败：" + timeoutMsg);
  throw new Error(timeoutMsg);
}

async function signInByWeb(signal) {
  if (signal && signal.aborted) {
    throw new Error("登录已取消");
  }
  const startedAt = Date.now();
  await setLoginStatus("正在打开 QQ 音乐网页登录窗口...");
  host.signInPrompt({
    text: "请在弹出的 QQ 音乐网页窗口中扫码登录（支持 QQ / 微信扫码）"
  });
  try {
    const res = await host.webSignIn({
      url: "https://y.qq.com/",
      cookiesOf: "https://u.y.qq.com/",
      until: ["qqmusic_key", "uin"],
      userAgent: UA
    });
    if (!res || !res.cookie) {
      throw new Error("未获取到 QQ 音乐登录 Cookie");
    }
    await saveCookie(res.cookie);
    lastProfileAttemptUin = "";
    if (host.storage && typeof host.storage.remove === "function") {
      try { await host.storage.remove("qq_nick"); } catch (_) {}
      try { await host.storage.remove("qq_avatar"); } catch (_) {}
    }
    const acct = (await account()) || { id: "qq", name: "QQ 音乐已登录" };
    const elapsed = Date.now() - startedAt;
    await setLoginStatus("已登录：" + acct.name + (elapsed < 2000 ? " [网页窗口复用已有会话]" : " [网页窗口登录]"));
    emitAccountChanged();
    return acct;
  } catch (e) {
    const msg = (e && e.message) ? String(e.message) : String(e || "未知错误");
    await setLoginStatus("网页窗口登录失败：" + msg);
    throw e;
  }
}

export async function signIn(arg) {
  const signal = arg && arg.signal;
  const gen = ++bgLoginGen;
  let mode = String((arg && arg.method) || "").trim().toLowerCase();
  if (!mode) {
    try {
      mode = String((await host.setting("loginMode")) || "wechat").trim().toLowerCase();
    } catch (_) {
      mode = "wechat";
    }
  }
  if (mode === "web") {
    return await signInByWeb(signal);
  }
  let uuid = "";
  try {
    uuid = await fetchWeChatUUID(signal);
  } catch (e) {
    const msg = (e && e.message) ? String(e.message) : String(e || "未知错误");
    await setLoginStatus("微信扫码登录失败：" + msg);
    throw e;
  }
  await setLoginStatus("等待微信扫码（请在弹窗中扫码确认）");
  host.signInPrompt({
    qr: "https://open.weixin.qq.com/connect/confirm?uuid=" + uuid,
    text: "请使用微信扫码登录 QQ 音乐"
  });
  return await pollWeChatQR(uuid, signal, gen);
}

export async function signOut() {
  ++bgLoginGen;
  if (host.secrets && typeof host.secrets.remove === "function") {
    try { await host.secrets.remove("cookie"); } catch (_) {}
  }
  if (host.storage && typeof host.storage.remove === "function") {
    lastProfileAttemptUin = "";
    try { await host.storage.remove("cookie"); } catch (_) {}
    try { await host.storage.remove("qq_nick"); } catch (_) {}
    try { await host.storage.remove("qq_avatar"); } catch (_) {}
    try { await host.storage.remove("qq_profile_uin"); } catch (_) {}
  }
  try {
    const s = await host.setting("cookie");
    const settingVal = s ? String(s).trim() : "";
    if (settingVal) {
      ignoredSettingCookie = settingVal;
      if (host.storage && typeof host.storage.set === "function") {
        try { await host.storage.set("qq_ignored_cookie", settingVal); } catch (_) {}
      }
    }
  } catch (_) {}
  await setLoginStatus("已退出登录并清除 Cookie");
  emitAccountChanged();
}

export async function action({ key }) {
  if (key === "checkStatus") {
    const acct = await account();
    const cookie = await getCookie();
    const status = await getLoginStatus();
    if (acct) {
      return "已登录：" + acct.name + "（ID: " + acct.id + "）" + (status ? " · " + status : "");
    }
    if (cookie) {
      return "Cookie 不完整：缺少 uin 或 qqmusic_key" + (status ? " · " + status : "");
    }
    return "当前未登录" + (status ? " · " + status : "，可点击上方「登录」或填写 Cookie");
  }
  if (key === "clearLogin") {
    await signOut();
    return "已退出登录并清除 QQ 音乐 Cookie";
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
      const gen = ++bgLoginGen;
      let mode = "";
      try {
        mode = String((await host.setting("loginMode")) || "wechat").trim().toLowerCase();
      } catch (_) {
        mode = "wechat";
      }
      if (mode === "web") {
        signInByWeb().catch((e) => console.warn("qq webSignIn:", e && e.message ? e.message : e));
        return;
      }
      let uuid = "";
      try {
        uuid = await fetchWeChatUUID(null);
      } catch (e) {
        const msg = (e && e.message) ? String(e.message) : String(e || "未知错误");
        await setLoginStatus("微信扫码登录失败：" + msg);
        throw e;
      }
      await setLoginStatus("等待微信扫码（已在浏览器打开二维码，请在 3 分钟内扫码确认）");
      host.openURL("https://open.weixin.qq.com/connect/qrcode/" + uuid);
      pollWeChatQR(uuid, null, gen).catch((e) => console.warn("qq qr login:", e && e.message ? e.message : e));
    } else {
      ++bgLoginGen;
      await signOut();
    }
    return;
  }
  if (key === "cookie") {
    const val = String(value || "").trim();
    if (val) {
      await saveCookie(val);
      lastProfileAttemptUin = "";
      if (host.storage && typeof host.storage.remove === "function") {
        try { await host.storage.remove("qq_nick"); } catch (_) {}
        try { await host.storage.remove("qq_avatar"); } catch (_) {}
        try { await host.storage.remove("qq_profile_uin"); } catch (_) {}
      }
      const uin = parseCookieField(val, "uin") || parseCookieField(val, "p_uin") || parseCookieField(val, "wxuin");
      const k = parseCookieField(val, "qqmusic_key") || parseCookieField(val, "qm_keyst");
      if (uin && k) {
        const cleanUin = cleanNumericQQ(uin);
        lastProfileAttemptUin = cleanUin;
        const prof = await fetchAndCacheQQProfile(val, cleanUin, k);
        if (host.storage && typeof host.storage.set === "function" && cleanUin) {
          try { await host.storage.set("qq_profile_uin", cleanUin); } catch (_) {}
        }
        const displayName = prof.nick || ("QQ " + cleanUin);
        await setLoginStatus("已登录：" + displayName + " [手动 Cookie]");
      } else {
        await setLoginStatus("已保存 Cookie，但缺少 uin 或 qqmusic_key");
      }
      emitAccountChanged();
    } else {
      await signOut();
    }
  }
}

function artistCoverUrl(singerMid) {
  if (!singerMid) return "";
  return "https://y.gtimg.cn/music/photo_new/T001R500x500M000" + singerMid + ".jpg";
}

function searchId() {
  return String(Math.floor(Math.random() * 9000000000) + 1000000000);
}

export async function search({ query, kind, limit, offset, signal }) {
  const q = String(query || "").trim();
  if (!q) return { tracks: [], total: 0, more: false };
  const rawLimit = Math.max(1, Math.min(Number(limit) || 20, 50));
  const off = Math.max(0, Number(offset) || 0);
  const cookie = await getCookie();
  const haveLogin = Boolean(parseCookieField(cookie, "uin") && (parseCookieField(cookie, "qqmusic_key") || parseCookieField(cookie, "qm_keyst")));

  const isArtist = kind === "artist" || kind === "artists";
  const isAlbum = kind === "album" || kind === "albums";
  const isPlaylist = kind === "playlist" || kind === "playlists";
  const isTracks = !isArtist && !isAlbum && !isPlaylist;
  const searchType = isArtist ? 1 : isAlbum ? 2 : isPlaylist ? 3 : 0;

  async function queryMode(useDesktop) {
    const num = useDesktop ? (isTracks ? rawLimit : Math.min(rawLimit, 30)) : Math.min(rawLimit, 30);
    const pageNum = Math.floor(off / num) + 1;
    const reqType = !useDesktop && isTracks ? 7 : searchType;
    let body = null;
    let meta = null;
    if (useDesktop) {
      const data = await musicu({
        "music.search.SearchCgiService": {
          module: "music.search.SearchCgiService",
          method: "DoSearchForQQMusicDesktop",
          param: {
            search_type: reqType,
            query: q,
            page_num: pageNum,
            num_per_page: num,
            grp: 1
          }
        }
      }, signal);
      const node = data && data["music.search.SearchCgiService"];
      if (!node || (node.code !== undefined && node.code !== 0)) return null;
      body = node.data && node.data.body;
      meta = node.data && node.data.meta;
    } else {
      const liteRes = await fetch(MUSICU_URL, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "User-Agent": "okhttp/3.14.9",
          "Cookie": "tmeLoginType=-1"
        },
        body: JSON.stringify({
          comm: {
            ct: 11,
            cv: "1003006",
            v: "1003006",
            tmeAppID: "qqmusiclight",
            nettype: "NETWORK_WIFI",
            udid: "0",
            uid: "0"
          },
          req: {
            module: "music.search.SearchCgiService",
            method: "DoSearchForQQMusicLite",
            param: {
              search_id: searchId(),
              remoteplace: "search.android.keyboard",
              query: q,
              search_type: reqType,
              num_per_page: num,
              page_num: pageNum,
              highlight: 0,
              nqc_flag: 0,
              page_id: 1,
              grp: 1
            }
          }
        }),
        signal
      });
      if (!liteRes.ok) return null;
      const liteData = await liteRes.json();
      const node = liteData && liteData.req;
      if (!node || (node.code !== undefined && node.code !== 0)) return null;
      body = node.data && node.data.body;
      meta = node.data && node.data.meta;
    }
    if (!body) return null;

    if (isArtist) {
      const raw = body.singer && Array.isArray(body.singer.list) ? body.singer.list : (Array.isArray(body.singer) ? body.singer : []);
      const artists = raw
        .filter((s) => s && (s.singerMID || s.singer_mid || s.mid) && (s.singerName || s.singer_name || s.name))
        .map((s) => {
          const mid = String(s.singerMID || s.singer_mid || s.mid);
          return {
            id: mid,
            name: String(s.singerName || s.singer_name || s.name),
            imageUrl: String(s.singerPic || s.singer_pic || artistCoverUrl(mid)),
            trackCount: Number(s.songNum || s.song_num || 0)
          };
        });
      const total = Number((meta && meta.sum) || (off + artists.length));
      return { artists, total, more: raw.length >= num };
    }
    if (isAlbum) {
      const raw = body.album && Array.isArray(body.album.list) ? body.album.list : (Array.isArray(body.item_album) ? body.item_album : []);
      const albums = raw
        .filter((al) => al && (al.albumMID || al.album_mid || al.mid) && (al.albumName || al.album_name || al.name))
        .map((al) => {
          const mid = String(al.albumMID || al.album_mid || al.mid);
          const sName = String(al.singerName || al.singer_name || (Array.isArray(al.singer_list) && al.singer_list[0] && al.singer_list[0].name) || "");
          const sMid = String(al.singerMID || al.singer_mid || (Array.isArray(al.singer_list) && al.singer_list[0] && al.singer_list[0].mid) || "");
          return {
            id: mid,
            name: String(al.albumName || al.album_name || al.name),
            imageUrl: String(al.albumPic || al.album_pic || coverUrl(mid)),
            artists: sName ? [{ id: sMid, name: sName }] : [],
            released: String(al.publicTime || al.public_time || "")
          };
        });
      const total = Number((meta && meta.sum) || (off + albums.length));
      return { albums, total, more: raw.length >= num };
    }
    if (isPlaylist) {
      const raw = body.songlist && Array.isArray(body.songlist.list) ? body.songlist.list : (Array.isArray(body.item_songlist) ? body.item_songlist : []);
      const playlists = raw
        .filter((pl) => pl && (pl.dissid || pl.id) && (pl.dissname || pl.name))
        .map((pl) => ({
          id: String(pl.dissid || pl.id),
          name: String(pl.dissname || pl.name),
          imageUrl: String(pl.imgurl || pl.picurl || ""),
          owner: String((pl.creator && (pl.creator.name || pl.creator.nick)) || ""),
          trackCount: Number(pl.song_count || pl.songnum || 0)
        }));
      const total = Number((meta && meta.sum) || (off + playlists.length));
      return { playlists, total, more: raw.length >= num };
    }

    const list = body.song && Array.isArray(body.song.list) ? body.song.list : (Array.isArray(body.item_song) ? body.item_song : []);
    const tracks = [];
    for (let i = 0; i < list.length; i++) {
      const t = mapTrack(list[i]);
      if (t) tracks.push(t);
    }
    const total = Number((meta && meta.sum) || (off + tracks.length));
    return {
      tracks,
      total,
      more: off + tracks.length < total || list.length >= num
    };
  }

  function hasItems(res) {
    if (!res) return false;
    return (res.tracks && res.tracks.length > 0) ||
      (res.artists && res.artists.length > 0) ||
      (res.albums && res.albums.length > 0) ||
      (res.playlists && res.playlists.length > 0);
  }

  const primaryDesktop = haveLogin || !isTracks;
  try {
    const first = await queryMode(primaryDesktop);
    if (hasItems(first)) return first;
  } catch (_) {}
  try {
    const second = await queryMode(!primaryDesktop);
    if (second) return second;
  } catch (_) {}
  return { tracks: [], artists: [], albums: [], playlists: [], total: 0, more: false };
}

export async function suggest({ query, signal }) {
  const q = String(query || "").trim();
  if (!q) return [];
  const data = await musicu({
    "music.smartbox.SmartboxCgi": {
      module: "music.smartbox.SmartboxCgi",
      method: "GetSmartBoxResult",
      param: {
        search_key: q,
        search_id: String(Date.now())
      }
    }
  }, signal);

  const res = data && data["music.smartbox.SmartboxCgi"] && data["music.smartbox.SmartboxCgi"].data;
  const seen = {};
  const out = [];
  const buckets = [
    res && res.song && res.song.itemlist,
    res && res.singer && res.singer.itemlist,
    res && res.album && res.album.itemlist
  ];
  for (let b = 0; b < buckets.length; b++) {
    const items = buckets[b];
    if (!Array.isArray(items)) continue;
    for (let i = 0; i < items.length; i++) {
      const name = items[i] && items[i].name ? String(items[i].name).trim() : "";
      if (name && !seen[name]) {
        seen[name] = true;
        out.push(name);
      }
    }
  }
  return out.slice(0, 12);
}

export async function stream({ id, quality, signal }) {
  const { songmid, mediaMid } = parseTrackId(id);
  if (!songmid) throw new Error("缺少歌曲 ID");
  let targetQ = String(quality || "").toLowerCase();
  if (!QUALITY_PROFILES[targetQ]) {
    try {
      const def = await host.setting("defaultQuality");
      if (def && QUALITY_PROFILES[def]) targetQ = def;
    } catch (_) {}
  }
  const profile = QUALITY_PROFILES[targetQ] || QUALITY_PROFILES.high;
  const cookie = await getCookie();
  const guid = String(Math.floor(Math.random() * 9000000000) + 1000000000);
  const rawUin = parseCookieField(cookie, "uin") || "0";
  const uin = rawUin.replace(/^o0*/i, "") || "0";

  for (let i = 0; i < profile.length; i++) {
    const spec = profile[i];
    const filename = spec.prefix + songmid + mediaMid + "." + spec.ext;
    const data = await musicu({
      req_0: {
        module: "vkey.GetVkeyServer",
        method: "CgiGetVkey",
        param: {
          filename: [filename],
          guid,
          songmid: [songmid],
          songtype: [0],
          uin,
          loginflag: 1,
          platform: "20"
        }
      }
    }, signal, STREAM_URL, { ct: 24, cv: 0 });

    const info = data && data.req_0 && data.req_0.data && Array.isArray(data.req_0.data.midurlinfo) ? data.req_0.data.midurlinfo[0] : null;
    const sip = data && data.req_0 && data.req_0.data && Array.isArray(data.req_0.data.sip) && data.req_0.data.sip[0]
      ? data.req_0.data.sip[0]
      : "https://isure.stream.qqmusic.qq.com/";
    const purl = info && info.purl ? String(info.purl) : "";
    const upperPurl = purl.toUpperCase();
    if (purl && !upperPurl.includes("RS01") && !upperPurl.includes("RS02")) {
      const base = sip.endsWith("/") ? sip : sip + "/";
      return {
        url: base + purl.replace(/^\/+/, ""),
        type: spec.type,
        quality: spec.q,
        headers: {
          "Referer": "https://y.qq.com/",
          "User-Agent": UA
        }
      };
    }
  }
  throw new Error("QQ 音乐未能获取到可播放音频地址（可能需要有效 VIP Cookie）");
}

export async function lyrics({ id, signal }) {
  const { songmid } = parseTrackId(id);
  if (!songmid) return { lrc: "", translation: "" };
  const cookie = await getCookie();
  const qs = toQuery({
    songmid,
    g_tk: "5381",
    format: "json",
    inCharset: "utf8",
    outCharset: "utf-8",
    nobase64: "0"
  });
  const res = await fetch(LYRIC_URL + "?" + qs, {
    method: "GET",
    headers: buildHeaders(cookie),
    signal
  });
  if (!res.ok) return { lrc: "", translation: "" };
  const data = await res.json();
  return {
    lrc: data && data.lyric ? decodeBase64Utf8(String(data.lyric)) : "",
    translation: data && data.trans ? decodeBase64Utf8(String(data.trans)) : ""
  };
}

export async function playlist({ id, signal }) {
  const rawId = String(id || "").trim();
  const m = rawId.match(/(\d{5,})/);
  const disstid = m ? m[1] : rawId;
  if (!disstid) throw new Error("歌单 ID 无效");
  const cookie = await getCookie();
  const qs = toQuery({
    type: "1",
    json: "1",
    utf8: "1",
    onlysong: "0",
    new_format: "1",
    disstid,
    format: "json",
    inCharset: "utf8",
    outCharset: "utf-8"
  });
  const res = await fetch(DISS_URL + "?" + qs, {
    method: "GET",
    headers: buildHeaders(cookie, { "Referer": "https://y.qq.com/n/ryqq/playlist/" + disstid }),
    signal
  });
  if (!res.ok) throw new Error("获取 QQ 歌单失败: HTTP " + res.status);
  const data = await res.json();
  const cd = data && Array.isArray(data.cdlist) && data.cdlist[0];
  if (!cd) throw new Error("歌单不存在或无权访问");
  const songlist = Array.isArray(cd.songlist) ? cd.songlist : [];
  const tracks = [];
  for (let i = 0; i < songlist.length; i++) {
    const t = mapTrack(songlist[i]);
    if (t) tracks.push(t);
  }
  return {
    id: String(cd.disstid || disstid),
    name: String(cd.dissname || ""),
    imageUrl: String(cd.logo || ""),
    owner: String(cd.nickname || ""),
    tracks
  };
}

export async function artist({ id, signal }) {
  const mid = String(id || "").trim();
  if (!mid) throw new Error("歌手 ID 无效");
  const data = await musicu({
    req: {
      module: "musichall.song_list_server",
      method: "GetSingerSongList",
      param: {
        singerMid: mid,
        order: 1,
        num: 50,
        begin: 0
      }
    }
  }, signal);
  const node = data && data.req && data.req.data;
  const raw = (node && Array.isArray(node.songList)) ? node.songList : [];
  const tracks = [];
  let name = "";
  for (let i = 0; i < raw.length; i++) {
    const t = mapTrack(raw[i] && raw[i].songInfo);
    if (t) {
      if (!name && t.artists && t.artists[0] && t.artists[0].name) name = t.artists[0].name;
      tracks.push(t);
    }
  }
  return {
    artist: {
      id: mid,
      name: name || mid,
      imageUrl: artistCoverUrl(mid),
      trackCount: Number((node && node.totalNum) || tracks.length)
    },
    tracks
  };
}

export async function album({ id, signal }) {
  const mid = String(id || "").trim();
  if (!mid) throw new Error("专辑 ID 无效");
  const data = await musicu({
    req: {
      module: "music.musichallAlbum.AlbumSongList",
      method: "GetAlbumSongList",
      param: {
        albumMid: mid,
        begin: 0,
        num: 100,
        order: 2
      }
    }
  }, signal);
  const node = data && data.req && data.req.data;
  const raw = (node && Array.isArray(node.songList)) ? node.songList : [];
  const tracks = [];
  let albumName = "";
  let singerName = "";
  for (let i = 0; i < raw.length; i++) {
    const t = mapTrack(raw[i] && raw[i].songInfo);
    if (t) {
      if (!albumName && t.album && t.album.name) albumName = t.album.name;
      if (!singerName && t.artists && t.artists[0] && t.artists[0].name) singerName = t.artists[0].name;
      tracks.push(t);
    }
  }
  return {
    album: {
      id: mid,
      name: albumName || mid,
      imageUrl: coverUrl(mid),
      artists: singerName ? [{ name: singerName }] : [],
      trackCount: tracks.length
    },
    tracks
  };
}
