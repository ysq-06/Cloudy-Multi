// Cloudy 1.5.5 upstream-compatible Bodian Music plugin

const BD_API = "https://bd-api.kuwo.cn/api/";
const LYRIC_API = "https://mlyric.kuwo.cn/mobi.s";
const SECRET = "c662697f3664c6943f59907d502b60c7";
const UA = "Mozilla/5.0 (Linux; Android 13) AppleWebKit/537.36 (KHTML, like Gecko) Mobile Safari/537.36";

function md5Upper(s) {
  return String(host.crypto.md5(String(s || "")) || "").toUpperCase();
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

function signQuery(params) {
  const reqParams = Object.assign({
    timestamp: Date.now()
  }, params || {});
  const keys = Object.keys(reqParams).sort();
  let joined = "";
  for (let i = 0; i < keys.length; i++) {
    joined += keys[i] + String(reqParams[keys[i]]);
  }
  reqParams.sign = md5Upper(SECRET + joined);
  return toQuery(reqParams);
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
  return "";
}

async function bdGet(endpoint, params, signal) {
  const cookie = await getCookie();
  const headers = {
    "User-Agent": UA,
    "plat": "ar",
    "channel": "xiaomi",
    "ver": "4.2.5"
  };
  if (cookie) headers["Cookie"] = cookie;
  const qs = signQuery(params);
  const res = await fetch(BD_API + endpoint + "?" + qs, {
    method: "GET",
    headers,
    signal
  });
  if (!res.ok) throw new Error("波点接口 HTTP " + res.status);
  return await res.json();
}

function mapTrack(item) {
  if (!item) return null;
  const rid = item.id || item.musicrid || item.rid || "";
  if (!rid) return null;
  const cleanId = String(rid).replace(/^MUSIC_/, "");
  const artistStr = String(item.artist || item.artists || "").trim();
  const artists = artistStr
    ? artistStr.split(/[&/,、]/).map((s) => s.trim()).filter(Boolean).map((name) => ({ name }))
    : [];
  const durationSec = Number(item.duration || 0);
  return {
    id: cleanId,
    name: String(item.name || item.songName || "未知曲目"),
    artists,
    album: {
      id: item.albumid ? String(item.albumid) : undefined,
      name: String(item.album || ""),
      imageUrl: String(item.pic || item.albumpic || "")
    },
    duration: durationSec > 0 ? Math.round(durationSec * 1000) : 0
  };
}

export async function account() {
  const cookie = await getCookie();
  if (!cookie) return null;
  return {
    id: "bodian",
    name: "已配置波点 Cookie"
  };
}

export async function signOut() {
  if (host.secrets && typeof host.secrets.remove === "function") {
    await host.secrets.remove("cookie");
  }
}

export async function search({ query, limit, offset, signal }) {
  const q = String(query || "").trim();
  if (!q) return { tracks: [], total: 0, more: false };
  const rn = Math.max(1, Math.min(Number(limit) || 20, 40));
  const off = Math.max(0, Number(offset) || 0);
  const pn = Math.floor(off / rn);

  const data = await bdGet("search/music/list", {
    keyword: q,
    pn,
    rn,
    uid: "-1",
    devId: "0"
  }, signal);

  const list = data && data.data && Array.isArray(data.data.resultList)
    ? data.data.resultList
    : (data && data.data && Array.isArray(data.data.list) ? data.data.list : []);
  const tracks = [];
  for (let i = 0; i < list.length; i++) {
    const t = mapTrack(list[i]);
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
  const musicId = String(id || "").replace(/^MUSIC_/, "").trim();
  if (!musicId) throw new Error("缺少波点歌曲 ID");
  let targetQ = String(quality || "").toLowerCase();
  if (!targetQ) {
    try { targetQ = String((await host.setting("defaultQuality")) || "high").toLowerCase(); } catch (_) { targetQ = "high"; }
  }
  const brOrder = targetQ === "lossless"
    ? [{ br: "2000kflac", q: "lossless", type: "flac" }, { br: "320kmp3", q: "high", type: "mp3" }, { br: "128kmp3", q: "standard", type: "mp3" }]
    : targetQ === "standard"
      ? [{ br: "128kmp3", q: "standard", type: "mp3" }, { br: "320kmp3", q: "high", type: "mp3" }]
      : [{ br: "320kmp3", q: "high", type: "mp3" }, { br: "128kmp3", q: "standard", type: "mp3" }];

  for (let i = 0; i < brOrder.length; i++) {
    const spec = brOrder[i];
    try {
      const data = await bdGet("play/music/v2/audioUrl", {
        musicId,
        br: spec.br,
        uid: "-1",
        devId: "0"
      }, signal);
      const url = data && data.data && (data.data.audioUrl || data.data.url);
      if (url && String(url).startsWith("http")) {
        return {
          url: String(url),
          type: spec.type,
          quality: spec.q,
          headers: { "User-Agent": UA }
        };
      }
    } catch (_) {}
  }
  throw new Error("波点音乐未能获取到可播放音频流");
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
