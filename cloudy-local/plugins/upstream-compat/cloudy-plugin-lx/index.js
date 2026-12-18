// Cloudy 1.5.5 upstream-compatible LX Custom HTTP Source plugin

function qualityToLX(q) {
  const norm = String(q || "").toLowerCase();
  if (norm === "lossless" || norm === "hires" || norm === "flac") return "flac";
  if (norm === "standard" || norm === "128k") return "128k";
  return "320k";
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

async function getConfig() {
  let baseUrl = "";
  let apiKey = "";
  let platform = "tx";
  let defaultQuality = "high";
  try { baseUrl = String((await host.setting("baseUrl")) || "").trim().replace(/\/+$/, ""); } catch (_) {}
  try { apiKey = String((await host.setting("apiKey")) || "").trim(); } catch (_) {}
  if (!apiKey && host.secrets && typeof host.secrets.get === "function") {
    try { apiKey = String((await host.secrets.get("apiKey")) || "").trim(); } catch (_) {}
  }
  try {
    const p = String((await host.setting("platform")) || "").trim();
    if (p) platform = p;
  } catch (_) {}
  try {
    const q = String((await host.setting("defaultQuality")) || "").trim();
    if (q) defaultQuality = q;
  } catch (_) {}
  return { baseUrl, apiKey, platform, defaultQuality };
}

function buildHeaders(apiKey) {
  const h = {
    "User-Agent": "lx-music-request/2.0",
    "Accept": "application/json"
  };
  if (apiKey) h["X-Request-Key"] = apiKey;
  return h;
}

export async function account() {
  const cfg = await getConfig();
  if (!cfg.baseUrl) return null;
  return {
    id: "lx-" + cfg.platform,
    name: "LX (" + cfg.platform + ")"
  };
}

export async function signOut() {
  if (host.secrets && typeof host.secrets.remove === "function") {
    await host.secrets.remove("apiKey");
  }
}

export async function search({ query, limit, offset, signal }) {
  const cfg = await getConfig();
  const q = String(query || "").trim();
  if (!cfg.baseUrl || !q) return { tracks: [], total: 0, more: false };
  const pageSize = Math.max(1, Math.min(Number(limit) || 20, 40));
  const off = Math.max(0, Number(offset) || 0);
  const page = Math.floor(off / pageSize) + 1;

  try {
    const qs = toQuery({ source: cfg.platform, keyword: q, page, limit: pageSize });
    const res = await fetch(cfg.baseUrl + "/search?" + qs, {
      method: "GET",
      headers: buildHeaders(cfg.apiKey),
      signal
    });
    if (!res.ok) return { tracks: [], total: 0, more: false };
    const data = await res.json();
    const rawList = Array.isArray(data && data.list)
      ? data.list
      : (data && data.data && Array.isArray(data.data.list) ? data.data.list : []);
    const tracks = [];
    for (let i = 0; i < rawList.length; i++) {
      const item = rawList[i];
      if (!item) continue;
      const tid = item.songmid || item.hash || item.id;
      if (!tid) continue;
      const singerStr = String(item.singer || item.artist || "").trim();
      const artists = singerStr
        ? singerStr.split(/[、/,&]/).map((s) => s.trim()).filter(Boolean).map((name) => ({ name }))
        : [];
      const dur = Number(item.interval || item.duration || 0);
      tracks.push({
        id: String(tid),
        name: String(item.name || item.title || "未知曲目"),
        artists,
        album: {
          name: String(item.albumName || item.album || ""),
          imageUrl: String(item.img || item.pic || "")
        },
        duration: dur > 1000 ? dur : dur * 1000
      });
    }
    const total = Number((data && data.total) || (data && data.data && data.data.total) || tracks.length);
    return {
      tracks,
      total,
      more: off + tracks.length < total
    };
  } catch (_) {
    return { tracks: [], total: 0, more: false };
  }
}

export async function stream({ id, quality, signal }) {
  const cfg = await getConfig();
  if (!cfg.baseUrl) throw new Error("请先在音源管理中配置洛雪接口地址 (BaseURL)");
  const songId = String(id || "").trim();
  if (!songId) throw new Error("缺少歌曲 ID");

  const reqQ = quality || cfg.defaultQuality || "high";
  const lxQ = qualityToLX(reqQ);
  const endpoint = cfg.baseUrl + "/url/" + encodeURIComponent(cfg.platform) + "/" + encodeURIComponent(songId) + "/" + encodeURIComponent(lxQ);
  const res = await fetch(endpoint, {
    method: "GET",
    headers: buildHeaders(cfg.apiKey),
    signal
  });
  if (!res.ok) throw new Error("洛雪接口 HTTP " + res.status);
  const data = await res.json();
  const playUrl = typeof data === "string"
    ? data
    : (data && (data.url || (data.data && typeof data.data === "string" ? data.data : data.data && data.data.url)));
  if (!playUrl || !String(playUrl).startsWith("http")) {
    throw new Error((data && (data.msg || data.message)) || "洛雪接口未返回有效音频 URL");
  }
  const urlStr = String(playUrl);
  const isFlac = lxQ === "flac" || urlStr.indexOf(".flac") >= 0;
  return {
    url: urlStr,
    type: isFlac ? "flac" : "mp3",
    quality: isFlac ? "lossless" : lxQ === "128k" ? "standard" : "high"
  };
}
