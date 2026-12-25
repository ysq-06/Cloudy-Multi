const BACKDROP_ID = "workshop";
const STORAGE_INDEX_KEY = "we_index";
const STORAGE_CURSOR_KEY = "we_cursor";

const VIDEO_EXT_RE = /\.(mp4|webm|mkv|mov)$/i;
const IMAGE_EXT_RE = /\.(jpg|jpeg|png|webp|gif)$/i;

let activeHandle = null;
let cachedDir = "";
let cachedItems = [];

function toast(msg) {
  if (cloudy.ui && typeof cloudy.ui.toast === "function") {
    try {
      cloudy.ui.toast(String(msg || ""));
    } catch (_) {}
  }
}

function getWorkshopDir() {
  return String(cloudy.config.get("workshopDir") || "").trim();
}

function getTargets() {
  const targetCfg = String(cloudy.config.get("target") || "nowplaying").trim();
  if (targetCfg === "both") return ["home", "nowplaying"];
  if (targetCfg === "home") return ["home"];
  return ["nowplaying"];
}

function getRenderOptions() {
  const rawFit = String(cloudy.config.get("fit") || "cover").trim();
  const fit = rawFit === "contain" ? "contain" : "cover";

  const rawFps = Number(cloudy.config.get("fps"));
  const fps = Number.isFinite(rawFps) ? Math.min(120, Math.max(1, Math.round(rawFps))) : 24;

  const rawOpacity = Number(cloudy.config.get("opacity"));
  const opacity = Number.isFinite(rawOpacity) ? Math.min(1, Math.max(0.05, rawOpacity)) : 0.88;

  const rawDim = Number(cloudy.config.get("dim"));
  const dim = Number.isFinite(rawDim) ? Math.min(0.9, Math.max(0, rawDim)) : 0.25;

  const rawPause = cloudy.config.get("pauseWhenAudioPaused");
  const pauseWhenAudioPaused = rawPause === undefined ? true : Boolean(rawPause);

  return { targets: getTargets(), fit, fps, opacity, dim, pauseWhenAudioPaused };
}

function saveIndex(items, cursor) {
  if (!cloudy.storage || typeof cloudy.storage.set !== "function") return;
  try {
    cloudy.storage.set(STORAGE_INDEX_KEY, items);
    if (typeof cursor === "number") {
      cloudy.storage.set(STORAGE_CURSOR_KEY, cursor);
    }
  } catch (_) {}
}

function loadSavedIndex() {
  if (!cloudy.storage || typeof cloudy.storage.get !== "function") return [];
  try {
    const val = cloudy.storage.get(STORAGE_INDEX_KEY);
    return Array.isArray(val) ? val : [];
  } catch (_) {
    return [];
  }
}

function loadCursor() {
  if (!cloudy.storage || typeof cloudy.storage.get !== "function") return 0;
  try {
    const n = Number(cloudy.storage.get(STORAGE_CURSOR_KEY));
    return Number.isFinite(n) && n >= 0 ? Math.floor(n) : 0;
  } catch (_) {
    return 0;
  }
}

function saveCursor(cursor) {
  if (!cloudy.storage || typeof cloudy.storage.set !== "function") return;
  try {
    cloudy.storage.set(STORAGE_CURSOR_KEY, cursor);
  } catch (_) {}
}

function isUsableItem(it) {
  if (!it || typeof it !== "object") return false;
  return Boolean(it.filePath || it.previewPath);
}

function sortItems(items) {
  return items.slice().sort(function (a, b) {
    return String(a.id || "").localeCompare(String(b.id || ""));
  });
}

function scanWorkshop() {
  const dir = getWorkshopDir();
  if (!dir) {
    cachedDir = "";
    cachedItems = [];
    return [];
  }
  if (!cloudy.capabilities.has("fs:media.read") || !cloudy.fs || typeof cloudy.fs.scanWorkshop !== "function") {
    throw new Error("宿主未启用 fs:media.read 能力");
  }
  const raw = cloudy.fs.scanWorkshop(dir);
  const list = Array.isArray(raw) ? raw.filter(isUsableItem) : [];
  cachedDir = dir;
  cachedItems = sortItems(list);
  const cursor = cachedItems.length > 0 ? loadCursor() % cachedItems.length : 0;
  saveIndex(cachedItems, cursor);
  return cachedItems;
}

function ensureItems() {
  const dir = getWorkshopDir();
  if (!dir) return [];
  if (cachedDir === dir && cachedItems.length > 0) {
    return cachedItems;
  }
  try {
    return scanWorkshop();
  } catch (err) {
    const saved = loadSavedIndex();
    if (saved.length > 0) {
      cachedItems = saved;
      return cachedItems;
    }
    throw err;
  }
}

function findItemBySelector(items, selector) {
  const q = String(selector || "").trim();
  if (!q || items.length === 0) return -1;
  for (let i = 0; i < items.length; i++) {
    if (String(items[i].id || "") === q) return i;
  }
  const lower = q.toLowerCase();
  for (let i = 0; i < items.length; i++) {
    if (String(items[i].title || "").toLowerCase().indexOf(lower) >= 0) {
      return i;
    }
  }
  return -1;
}

function clearActive() {
  if (activeHandle && typeof activeHandle.dispose === "function") {
    activeHandle.dispose();
    activeHandle = null;
    return;
  }
  if (cloudy.ui && typeof cloudy.ui.clearBackdrop === "function") {
    try {
      cloudy.ui.clearBackdrop(BACKDROP_ID);
    } catch (_) {}
  }
}

function applyItem(item) {
  if (!item) return;
  if (!cloudy.capabilities.has("ui:backdrop")) {
    throw new Error("宿主未启用 ui:backdrop 能力");
  }
  const opts = getRenderOptions();
  const filePath = String(item.filePath || "");
  const previewPath = String(item.previewPath || "");
  const itemType = String(item.type || "").toLowerCase();

  let spec = null;
  let notice = "";

  if ((itemType === "video" || VIDEO_EXT_RE.test(filePath)) && filePath) {
    spec = {
      id: BACKDROP_ID,
      targets: opts.targets,
      kind: "video",
      path: filePath,
      previewPath: previewPath || undefined,
      fps: opts.fps,
      opacity: opts.opacity,
      dim: opts.dim,
      fit: opts.fit,
      pauseWhenAudioPaused: opts.pauseWhenAudioPaused,
    };
  } else if (IMAGE_EXT_RE.test(filePath)) {
    spec = {
      id: BACKDROP_ID,
      targets: opts.targets,
      kind: "image",
      path: filePath,
      fps: opts.fps,
      opacity: opts.opacity,
      dim: opts.dim,
      fit: opts.fit,
      pauseWhenAudioPaused: opts.pauseWhenAudioPaused,
    };
  } else if (previewPath && IMAGE_EXT_RE.test(previewPath)) {
    spec = {
      id: BACKDROP_ID,
      targets: opts.targets,
      kind: "image",
      path: previewPath,
      fps: opts.fps,
      opacity: opts.opacity,
      dim: opts.dim,
      fit: opts.fit,
      pauseWhenAudioPaused: opts.pauseWhenAudioPaused,
    };
    if (itemType === "scene" || item.hasScenePkg) {
      notice = "Scene/PKGV 壁纸暂使用预览图回退（原生引擎实时渲染待宿主支持）：" + (item.title || item.id);
    } else {
      notice = "该壁纸类型为 " + (itemType || "unknown") + "，已回退显示预览图：" + (item.title || item.id);
    }
  } else {
    throw new Error("壁纸「" + (item.title || item.id) + "」缺少受支持的视频/图片/预览图文件");
  }

  clearActive();
  activeHandle = cloudy.ui.setBackdrop(spec);
  if (notice) {
    toast(notice);
  }
}

function applySelectedOrCurrent(forceCursor) {
  const items = ensureItems();
  if (items.length === 0) {
    return;
  }
  let idx = loadCursor() % items.length;
  if (!forceCursor) {
    const sel = String(cloudy.config.get("selectedId") || "").trim();
    const matched = findItemBySelector(items, sel);
    if (matched >= 0) {
      idx = matched;
      saveCursor(idx);
    }
  }
  applyItem(items[idx]);
}

function stepItem(delta) {
  const items = ensureItems();
  if (items.length === 0) {
    toast("请先在插件设置中填写 Wallpaper Engine 工坊目录");
    return;
  }
  const cur = loadCursor() % items.length;
  const next = (cur + delta + items.length) % items.length;
  saveCursor(next);
  applyItem(items[next]);
  toast("已切换工坊壁纸：" + (items[next].title || items[next].id));
}

function pushSub(ctx, sub) {
  if (ctx && ctx.subscriptions && typeof ctx.subscriptions.push === "function" && sub) {
    ctx.subscriptions.push(sub);
  }
}

function enablePlugin(ctx) {
  if (cloudy.capabilities.has("ui:commands") && cloudy.ui && typeof cloudy.ui.registerCommand === "function") {
    pushSub(ctx, cloudy.ui.registerCommand({
      id: "scan",
      title: "扫描工坊目录并建立本地索引",
      description: "只读取 project.json 与 PKGV 头部特征，不复制大型项目",
    }, function () {
      const items = scanWorkshop();
      toast("已索引 " + items.length + " 个工坊壁纸");
      if (items.length > 0) {
        applySelectedOrCurrent(false);
      }
      return { count: items.length };
    }));

    pushSub(ctx, cloudy.ui.registerCommand({
      id: "apply",
      title: "应用当前/指定工坊壁纸",
      description: "将选中的 Wallpaper Engine 壁纸应用为首页或播放页背景",
    }, function () {
      applySelectedOrCurrent(false);
    }));

    pushSub(ctx, cloudy.ui.registerCommand({
      id: "next",
      title: "切换到下一张工坊壁纸",
      description: "按本地索引顺序切换到下一张壁纸",
    }, function () {
      stepItem(1);
    }));

    pushSub(ctx, cloudy.ui.registerCommand({
      id: "prev",
      title: "切换到上一张工坊壁纸",
      description: "按本地索引顺序切换到上一张壁纸",
    }, function () {
      stepItem(-1);
    }));

    pushSub(ctx, cloudy.ui.registerCommand({
      id: "clear",
      title: "清除工坊动态背景",
      description: "恢复 Cloudy 默认首页/播放页背景",
    }, function () {
      clearActive();
      toast("已清除工坊动态背景");
    }));
  }

  if (getWorkshopDir()) {
    try {
      applySelectedOrCurrent(false);
    } catch (err) {
      toast("Wallpaper Engine 插件加载失败：" + (err && err.message ? err.message : err));
    }
  }

  if (cloudy.config && typeof cloudy.config.onChange === "function") {
    pushSub(ctx, cloudy.config.onChange(function (key) {
      try {
        if (key === "workshopDir") {
          const items = scanWorkshop();
          if (items.length === 0) {
            clearActive();
            return;
          }
        }
        if (getWorkshopDir()) {
          applySelectedOrCurrent(false);
        } else {
          clearActive();
        }
      } catch (err) {
        toast("更新工坊壁纸失败：" + (err && err.message ? err.message : err));
      }
    }));
  }
}

function disablePlugin() {
  clearActive();
}

exports.onEnable = enablePlugin;
exports.onDisable = disablePlugin;
exports.activate = enablePlugin;
exports.deactivate = disablePlugin;
