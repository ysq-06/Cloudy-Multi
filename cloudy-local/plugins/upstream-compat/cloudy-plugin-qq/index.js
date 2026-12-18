// Cloudy 1.5.5 upstream-compatible QQ Music plugin

const UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36";
const MUSICU_URL = "https://u.y.qq.com/cgi-bin/musicu.fcg";
const STREAM_URL = "https://u6.y.qq.com/cgi-bin/musics.fcg";
const LYRIC_URL = "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg";
const DISS_URL = "https://c.y.qq.com/qzone/fcg-bin/fcg_ucc_getcdinfo_bydissid.fcg";

const QUALITY_PROFILES = {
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
      const st = await host.storage.get("cookie");
      if (st && String(st).trim()) return String(st).trim();
    }
  } catch (_) {}
  return "";
}

async function saveCookie(cookie) {
  const val = String(cookie || "").trim();
  if (host.secrets && typeof host.secrets.set === "function") {
    try { await host.secrets.set("cookie", val); } catch (_) {}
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

async function musicu(payload, signal, url) {
  const cookie = await getCookie();
  const uin = parseCookieField(cookie, "uin") || parseCookieField(cookie, "wxuin") || "0";
  const body = Object.assign({
    comm: {
      ct: "19",
      cv: "1859",
      uin: uin,
      format: "json",
      inCharset: "utf-8",
      outCharset: "utf-8"
    }
  }, payload);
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
  const mid = item.mid || item.songmid || "";
  if (!mid) return null;
  const singerList = Array.isArray(item.singer) ? item.singer : [];
  const artists = singerList
    .filter((s) => s && s.name)
    .map((s) => ({ id: s.mid ? String(s.mid) : undefined, name: String(s.name) }));
  const albumObj = item.album || {};
  const albumMid = albumObj.mid || item.albummid || "";
  const albumName = albumObj.name || item.albumname || "";
  const intervalSec = Number(item.interval || 0);
  return {
    id: String(mid),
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

export async function account() {
  const cookie = await getCookie();
  if (!cookie) return null;
  const uin = parseCookieField(cookie, "uin") || parseCookieField(cookie, "p_uin") || parseCookieField(cookie, "wxuin");
  const key = parseCookieField(cookie, "qqmusic_key") || parseCookieField(cookie, "qm_keyst");
  if (!uin && !key) return null;
  return {
    id: String(uin || "qq_cookie"),
    name: uin ? "QQ " + uin.replace(/^o0*/, "") : "已配置 Cookie"
  };
}

export async function signIn() {
  host.signInPrompt({
    text: "请在弹出的 QQ 音乐网页窗口中扫码登录（支持 QQ / 微信扫码）"
  });
  const res = await host.webSignIn({
    url: "https://y.qq.com/",
    cookiesOf: "https://u.y.qq.com/",
    until: ["qqmusic_key"],
    userAgent: UA
  });
  if (!res || !res.cookie) {
    throw new Error("未获取到 QQ 音乐登录 Cookie");
  }
  await saveCookie(res.cookie);
  const acct = await account();
  return acct || { id: "qq", name: "QQ 音乐已登录" };
}

export async function signOut() {
  if (host.secrets && typeof host.secrets.remove === "function") {
    try { await host.secrets.remove("cookie"); } catch (_) {}
  }
  if (host.storage && typeof host.storage.remove === "function") {
    try { await host.storage.remove("cookie"); } catch (_) {}
  }
}

export async function setSetting({ key, value }) {
  if (key === "webLogin") {
    if (String(value) === "true") {
      await signIn();
    } else {
      await signOut();
    }
    return;
  }
  if (key === "cookie") {
    const val = String(value || "").trim();
    if (val) {
      await saveCookie(val);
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

  const isTracks = !kind || kind === "tracks" || kind === "song";
  if (isTracks && !haveLogin) {
    // 匿名 Lite 搜索单页不超过 30 条，失败或空结果时回退桌面搜索
    const liteLimit = Math.min(rawLimit, 30);
    const litePage = Math.floor(off / liteLimit) + 1;
    try {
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
              search_type: 7,
              num_per_page: liteLimit,
              page_num: litePage,
              highlight: 0,
              nqc_flag: 0,
              page_id: 1,
              grp: 1
            }
          }
        }),
        signal
      });
      if (liteRes.ok) {
        const liteData = await liteRes.json();
        const body = liteData && liteData.req && liteData.req.data && liteData.req.data.body;
        const list = (body && ((body.song && body.song.list) || body.item_song)) || [];
        if (Array.isArray(list) && list.length > 0) {
          const tracks = [];
          for (let i = 0; i < list.length; i++) {
            const t = mapTrack(list[i]);
            if (t) tracks.push(t);
          }
          if (tracks.length > 0) {
            return { tracks, total: off + tracks.length, more: list.length >= liteLimit };
          }
        }
      }
    } catch (_) {}
  }

  const num = kind === "tracks" || !kind ? rawLimit : Math.min(rawLimit, 30);
  const pageNum = Math.floor(off / num) + 1;
  const searchType = kind === "artist" || kind === "artists" ? 1 : kind === "album" || kind === "albums" ? 8 : kind === "playlist" || kind === "playlists" ? 3 : 0;

  const data = await musicu({
    "music.search.SearchCgiService": {
      module: "music.search.SearchCgiService",
      method: "DoSearchForQQMusicDesktop",
      param: {
        search_type: searchType,
        query: q,
        page_num: pageNum,
        num_per_page: num,
        grp: 1
      }
    }
  }, signal);

  const body = data && data["music.search.SearchCgiService"] && data["music.search.SearchCgiService"].data && data["music.search.SearchCgiService"].data.body;
  const meta = data && data["music.search.SearchCgiService"] && data["music.search.SearchCgiService"].data && data["music.search.SearchCgiService"].data.meta;

  if (searchType === 1) {
    const raw = (body && body.singer && Array.isArray(body.singer.list)) ? body.singer.list : [];
    const artists = raw
      .filter((s) => s && (s.singerMID || s.mid) && (s.singerName || s.name))
      .map((s) => {
        const mid = String(s.singerMID || s.mid);
        return { id: mid, name: String(s.singerName || s.name), imageUrl: String(s.singerPic || artistCoverUrl(mid)) };
      });
    const total = Number((meta && meta.sum) || (off + artists.length));
    return { artists, total, more: raw.length >= num };
  }
  if (searchType === 8) {
    const raw = (body && body.album && Array.isArray(body.album.list)) ? body.album.list : [];
    const albums = raw
      .filter((al) => al && al.albumMID && al.albumName)
      .map((al) => ({
        id: String(al.albumMID),
        name: String(al.albumName),
        imageUrl: String(al.albumPic || coverUrl(al.albumMID)),
        artists: al.singerName ? [{ id: String(al.singerMID || ""), name: String(al.singerName) }] : [],
        released: String(al.publicTime || "")
      }));
    const total = Number((meta && meta.sum) || (off + albums.length));
    return { albums, total, more: raw.length >= num };
  }
  if (searchType === 3) {
    const raw = (body && body.songlist && Array.isArray(body.songlist.list)) ? body.songlist.list : [];
    const playlists = raw
      .filter((pl) => pl && pl.dissid && pl.dissname)
      .map((pl) => ({
        id: String(pl.dissid),
        name: String(pl.dissname),
        imageUrl: String(pl.imgurl || ""),
        owner: String((pl.creator && pl.creator.name) || ""),
        trackCount: Number(pl.song_count || 0)
      }));
    const total = Number((meta && meta.sum) || (off + playlists.length));
    return { playlists, total, more: raw.length >= num };
  }

  const list = body && body.song && Array.isArray(body.song.list) ? body.song.list : (body && Array.isArray(body.item_song) ? body.item_song : []);
  const tracks = [];
  for (let i = 0; i < list.length; i++) {
    const t = mapTrack(list[i]);
    if (t) tracks.push(t);
  }
  const total = Number((meta && meta.sum) || (off + tracks.length));
  return {
    tracks,
    total,
    more: off + tracks.length < total
  };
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
  const uin = parseCookieField(cookie, "uin") || "0";

  for (let i = 0; i < profile.length; i++) {
    const spec = profile[i];
    const filename = spec.prefix + mediaMid + "." + spec.ext;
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
    }, signal, STREAM_URL);

    const info = data && data.req_0 && data.req_0.data && Array.isArray(data.req_0.data.midurlinfo) ? data.req_0.data.midurlinfo[0] : null;
    const sip = data && data.req_0 && data.req_0.data && Array.isArray(data.req_0.data.sip) && data.req_0.data.sip[0]
      ? data.req_0.data.sip[0]
      : "https://isure.stream.qqmusic.qq.com/";
    if (info && info.purl) {
      const base = sip.endsWith("/") ? sip : sip + "/";
      return {
        url: base + String(info.purl).replace(/^\/+/, ""),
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
