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

function extractMeta(scriptText, tag) {
  const re = new RegExp("@" + tag + "\\s+([^\\r\\n*]+)", "i");
  const m = String(scriptText || "").match(re);
  return m && m[1] ? String(m[1]).trim() : "";
}

function extractFirstMatch(text, regexes) {
  for (let i = 0; i < regexes.length; i++) {
    const m = String(text || "").match(regexes[i]);
    if (m && m[1]) return String(m[1]).trim();
  }
  return "";
}

function parseImportedScriptFile(rawSetting) {
  const raw = String(rawSetting || "").trim();
  if (!raw) return null;
  let fileName = "";
  let content = raw;
  if (raw.startsWith("{")) {
    try {
      const wrapper = JSON.parse(raw);
      if (wrapper && typeof wrapper.content === "string") {
        fileName = String(wrapper.name || "").trim();
        content = wrapper.content;
      }
    } catch (_) {}
  }

  const trimmed = String(content || "").trim();
  if (!trimmed) return null;

  // JSON 订阅/配置包解析
  if (trimmed.startsWith("{") || trimmed.startsWith("[")) {
    try {
      const parsed = JSON.parse(trimmed);
      const list = Array.isArray(parsed)
        ? parsed
        : (Array.isArray(parsed.lxSources) ? parsed.lxSources : [parsed]);
      const entries = [];
      for (let i = 0; i < list.length; i++) {
        const item = list[i];
        if (!item || typeof item !== "object") continue;
        if (item.enabled === false) continue;
        const baseUrl = String(item.baseUrl || item.url || "").trim().replace(/\/+$/, "");
        const apiKey = String(item.apiKey || item.key || "").trim();
        const name = String(item.name || fileName || "洛雪 JSON 音源").trim();
        if (baseUrl) {
          entries.push({ name, baseUrl, apiKey });
        } else if (typeof item.script === "string" && item.script.trim()) {
          const fromJs = parseImportedScriptFile(JSON.stringify({ name, content: item.script }));
          if (fromJs && fromJs.entries.length > 0) {
            for (let j = 0; j < fromJs.entries.length; j++) entries.push(fromJs.entries[j]);
          }
        }
      }
      if (entries.length > 0) {
        return {
          fileName: fileName || entries[0].name,
          entries
        };
      }
    } catch (_) {}
  }

  // .js 洛雪脚本解析
  const scriptName = extractMeta(trimmed, "name") || fileName.replace(/\.(js|json)$/i, "") || "洛雪 JS 音源";
  const baseUrl = extractFirstMatch(trimmed, [
    /(?:API_URL|BASE_URL|baseUrl|apiUrl)\s*[:=]\s*['"`](https?:\/\/[^'"`\s]+)['"`]/i,
    /(https?:\/\/[A-Za-z0-9.-]+(?::\d+)?(?:\/[A-Za-z0-9._~:/?#[\]@!$&'()*+,;=-]*)?)/i
  ]).replace(/\/+(?:url|music\/url)?$/i, "").replace(/\/+$/, "");
  const apiKey = extractFirstMatch(trimmed, [
    /(?:API_KEY|apiKey|REQUEST_KEY)\s*[:=]\s*['"`]([^'"`\r\n]+)['"`]/i,
    /['"`]X-Request-Key['"`]\s*:\s*['"`]([^'"`\r\n]+)['"`]/i
  ]);

  if (!baseUrl) {
    return {
      fileName: scriptName,
      entries: []
    };
  }
  return {
    fileName: scriptName,
    entries: [{ name: scriptName, baseUrl, apiKey }]
  };
}

const GITHUB_MIRRORS = [
  "https://gh.llkk.cc/",
  "https://github.moeyy.xyz/",
  "https://ghproxy.cn/"
];

function candidateUrls(rawUrl) {
  const u = String(rawUrl || "").trim();
  if (!u) return [];
  const out = [u];
  if (
    u.startsWith("https://raw.githubusercontent.com/") ||
    u.startsWith("https://github.com/") ||
    u.startsWith("https://gist.githubusercontent.com/")
  ) {
    for (let i = 0; i < GITHUB_MIRRORS.length; i++) {
      out.push(GITHUB_MIRRORS[i] + u);
    }
  }
  return out;
}

async function fetchSourceUrl(rawUrl) {
  const urls = candidateUrls(rawUrl);
  if (urls.length === 0) {
    throw new Error("请输入有效的 .js / .json 链接");
  }
  let lastErr = "无法拉取在线音源配置";
  for (let i = 0; i < urls.length; i++) {
    try {
      const res = await fetch(urls[i], {
        method: "GET",
        headers: { "User-Agent": "lx-music-request/2.0" }
      });
      if (!res.ok) {
        lastErr = "HTTP " + res.status;
        continue;
      }
      const text = await res.text();
      const parsed = parseImportedScriptFile(text);
      if (!parsed || !parsed.entries || parsed.entries.length === 0) {
        throw new Error("已拉取内容但未识别到有效接口地址 (BaseURL)");
      }
      if (host.storage && typeof host.storage.set === "function") {
        await host.storage.set("lx_imported", parsed);
        try { await host.storage.remove("lx_signed_out"); } catch (_) {}
      }
      return parsed;
    } catch (e) {
      if (e && e.message) lastErr = String(e.message);
    }
  }
  throw new Error("导入失败：" + lastErr);
}

async function getConfig() {
  let scriptFileRaw = "";
  let baseUrl = "";
  let apiKey = "";
  let platform = "tx";
  let defaultQuality = "high";
  try { scriptFileRaw = String((await host.setting("scriptFile")) || "").trim(); } catch (_) {}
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

  let storedImported = null;
  if (host.storage && typeof host.storage.get === "function") {
    try {
      const s = await host.storage.get("lx_imported");
      if (s && typeof s === "object" && Array.isArray(s.entries)) storedImported = s;
    } catch (_) {}
  }
  const settingImported = parseImportedScriptFile(scriptFileRaw);

  const endpoints = [];
  const seenUrl = {};
  const addEndpoint = (name, u, k) => {
    const clean = String(u || "").trim().replace(/\/+$/, "");
    if (!clean || seenUrl[clean]) return;
    seenUrl[clean] = true;
    endpoints.push({ name: name || "LX 音源", baseUrl: clean, apiKey: k || apiKey });
  };

  if (baseUrl) {
    addEndpoint("手动接口", baseUrl, apiKey);
  }
  const sources = [settingImported, storedImported];
  let importedName = "";
  for (let sIdx = 0; sIdx < sources.length; sIdx++) {
    const imp = sources[sIdx];
    if (!imp) continue;
    if (!importedName && imp.fileName) importedName = imp.fileName;
    if (Array.isArray(imp.entries)) {
      for (let i = 0; i < imp.entries.length; i++) {
        const e = imp.entries[i];
        addEndpoint(e.name, e.baseUrl, e.apiKey);
      }
    }
  }

  const primary = endpoints[0] || { baseUrl: "", apiKey: "", name: "" };
  const displayName = importedName
    ? importedName + " (" + platform + ")"
    : (primary.baseUrl ? "LX (" + platform + ")" : "未配置音源");

  return {
    baseUrl: primary.baseUrl,
    apiKey: primary.apiKey,
    platform,
    defaultQuality,
    endpoints,
    importedFileName: importedName,
    hasImportedFile: Boolean(scriptFileRaw || (storedImported && storedImported.entries && storedImported.entries.length > 0)),
    displayName
  };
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
  if (!cfg.baseUrl && !cfg.hasImportedFile) return null;
  let active = true;
  if (host.storage && typeof host.storage.get === "function") {
    try {
      const st = await host.storage.get("lx_signed_out");
      if (st === true) active = false;
    } catch (_) {}
  }
  if (!active) return null;
  return {
    id: "lx-" + cfg.platform,
    name: cfg.displayName
  };
}

export async function signIn() {
  const cfg = await getConfig();
  if (cfg.endpoints.length === 0) {
    throw new Error("请先在「插件设置」或「音源管理」导入洛雪 .js / .json 文件，或填写 BaseURL");
  }
  if (host.storage && typeof host.storage.remove === "function") {
    try { await host.storage.remove("lx_signed_out"); } catch (_) {}
  }
  return {
    id: "lx-" + cfg.platform,
    name: cfg.displayName
  };
}

export async function signOut() {
  if (host.secrets && typeof host.secrets.remove === "function") {
    try { await host.secrets.remove("apiKey"); } catch (_) {}
  }
  if (host.storage && typeof host.storage.set === "function") {
    try { await host.storage.set("lx_signed_out", true); } catch (_) {}
  }
}

export async function setSetting({ key, value }) {
  const val = String(value || "").trim();
  if (key === "sourceUrl") {
    if (!val) {
      if (host.storage && typeof host.storage.remove === "function") {
        try { await host.storage.remove("lx_imported"); } catch (_) {}
      }
      return;
    }
    await fetchSourceUrl(val);
    return;
  }
  if (key === "scriptFile") {
    if (!val) {
      if (host.storage && typeof host.storage.remove === "function") {
        try { await host.storage.remove("lx_imported"); } catch (_) {}
      }
      return;
    }
    if (val.startsWith("http://") || val.startsWith("https://")) {
      await fetchSourceUrl(val);
      return;
    }
    const parsed = parseImportedScriptFile(val);
    if (!parsed || !parsed.entries || parsed.entries.length === 0) {
      throw new Error("未能从导入内容识别出有效接口地址 (BaseURL)，请检查脚本或直接填写 BaseURL");
    }
    if (host.storage && typeof host.storage.set === "function") {
      await host.storage.set("lx_imported", parsed);
      try { await host.storage.remove("lx_signed_out"); } catch (_) {}
    }
  }
}

export async function search({ query, kind, limit, offset, signal }) {
  const k = String(kind || "").toLowerCase();
  if (k && k !== "tracks" && k !== "song") {
    return { tracks: [], artists: [], albums: [], playlists: [], total: 0, more: false };
  }
  const cfg = await getConfig();
  const q = String(query || "").trim();
  if (cfg.endpoints.length === 0 || !q) return { tracks: [], total: 0, more: false };
  const pageSize = Math.max(1, Math.min(Number(limit) || 20, 40));
  const off = Math.max(0, Number(offset) || 0);
  const page = Math.floor(off / pageSize) + 1;

  for (let idx = 0; idx < cfg.endpoints.length; idx++) {
    const ep = cfg.endpoints[idx];
    try {
      const qs = toQuery({ source: cfg.platform, keyword: q, page, limit: pageSize });
      const res = await fetch(ep.baseUrl + "/search?" + qs, {
        method: "GET",
        headers: buildHeaders(ep.apiKey),
        signal
      });
      if (!res.ok) continue;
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
    } catch (_) {}
  }
  return { tracks: [], total: 0, more: false };
}

export async function stream({ id, quality, signal }) {
  const cfg = await getConfig();
  if (cfg.endpoints.length === 0) {
    throw new Error("请先在音源管理导入洛雪 .js / .json 文件或配置接口地址 (BaseURL)");
  }
  const songId = String(id || "").trim();
  if (!songId) throw new Error("缺少歌曲 ID");

  const reqQ = quality || cfg.defaultQuality || "high";
  const lxQ = qualityToLX(reqQ);
  let lastErr = "洛雪接口未返回有效音频 URL";

  for (let i = 0; i < cfg.endpoints.length; i++) {
    const ep = cfg.endpoints[i];
    try {
      const pathEndpoint = ep.baseUrl + "/url/" + encodeURIComponent(cfg.platform) + "/" + encodeURIComponent(songId) + "/" + encodeURIComponent(lxQ);
      let res = await fetch(pathEndpoint, {
        method: "GET",
        headers: buildHeaders(ep.apiKey),
        signal
      });
      if (!res.ok) {
        const queryEndpoint = ep.baseUrl + "/url?" + toQuery({ source: cfg.platform, songId, quality: lxQ });
        const fallbackRes = await fetch(queryEndpoint, {
          method: "GET",
          headers: buildHeaders(ep.apiKey),
          signal
        });
        if (!fallbackRes.ok) {
          lastErr = "洛雪接口 HTTP " + res.status;
          continue;
        }
        res = fallbackRes;
      }
      const data = await res.json();
      const playUrl = typeof data === "string"
        ? data
        : (data && (data.url || (data.data && typeof data.data === "string" ? data.data : data.data && data.data.url)));
      if (playUrl && String(playUrl).startsWith("http")) {
        const urlStr = String(playUrl);
        const isFlac = lxQ === "flac" || urlStr.indexOf(".flac") >= 0;
        return {
          url: urlStr,
          type: isFlac ? "flac" : "mp3",
          quality: isFlac ? "lossless" : lxQ === "128k" ? "standard" : "high"
        };
      }
      if (data && (data.msg || data.message)) {
        lastErr = String(data.msg || data.message);
      }
    } catch (e) {
      if (e && e.message) lastErr = String(e.message);
    }
  }
  throw new Error(lastErr);
}
