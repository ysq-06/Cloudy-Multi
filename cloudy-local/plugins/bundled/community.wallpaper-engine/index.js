const ID = 'workshop';
const image = /\.(png|jpe?g|jfif|gif|webp|bmp|tiff?)$/i;
const video = /\.(mp4|m4v|mov|webm|mkv|avi|wmv)$/i;
let rootKey = '', library = null, workshopCount = 0, localCount = 0, skippedCount = 0, current = '', lastQuery = '', cleared = false;
const get = key => String(cloudy.config.get(key) || '').trim();
const notify = text => cloudy.ui.toast(text);
function number(key, fallback, min, max) {
  const value = cloudy.config.get(key);
  return value == null || value === '' || !Number.isFinite(+value) ? fallback : Math.min(max, Math.max(min, +value));
}
function remember() {
  try { cloudy.storage.set('selection', {id: current, cleared}); }
  catch (_) { notify('本次选择未能保存'); }
}
function mediaKindOf(item) {
  if (!item || item.hasScenePkg) return '';
  const type = String(item.type || '').trim().toLowerCase();
  if (type && !/^(video|image|gif)$/.test(type)) return '';
  const file = String(item.filePath || '').trim();
  if (!file) return '';
  if (/\.gif$/i.test(file)) return 'image';
  if (video.test(file)) return 'video';
  if (image.test(file)) return 'image';
  return '';
}
function candidate(item, filter) {
  const kind = mediaKindOf(item);
  if (!kind) return null;
  const file = String(item.filePath || '').trim();
  const preview = image.test(item.previewPath || '') ? item.previewPath : '';
  if (filter === 'preview') {
    const path = preview || (kind === 'image' ? file : '');
    if (!path) return null;
    return {item, kind:'image', path, previewPath:preview, label:'预览图'};
  }
  if (kind === 'video') {
    if (filter === 'gif') {
      if (preview && /\.gif$/i.test(preview)) {
        return {item, kind:'image', path:preview, previewPath:preview, label:'动图预览'};
      }
      return null;
    }
    return {item, kind:'video', path:file, previewPath:preview, label:'动态视频'};
  }
  // kind === 'image' (includes animated GIF files)
  if (filter === 'video') return null;
  if (filter === 'gif' && !/\.gif$/i.test(file)) return null;
  return {item, kind:'image', path:file, previewPath:preview, label:/\.gif$/i.test(file) ? '动态图' : '图片'};
}
function hasLocalScan() {
  return typeof cloudy.fs.scanLocalMedia === 'function';
}
function normPathKey(p) {
  return String(p || '').trim().replace(/\\/g, '/').toLowerCase();
}
function scanLibrary(wDir, mDir) {
  const seen = new Set();
  const valid = [];
  workshopCount = 0;
  localCount = 0;
  skippedCount = 0;

  const pushUnique = (it, sourceKind) => {
    if (!mediaKindOf(it)) return;
    const key = normPathKey(it.filePath);
    if (!key || seen.has(key)) return;
    seen.add(key);
    valid.push(it);
    if (sourceKind === 'local') localCount++;
    else workshopCount++;
  };

  if (wDir) {
    let wValid = 0;
    try {
      const raw = cloudy.fs.scanWorkshop(wDir);
      const all = Array.isArray(raw) ? raw : [];
      for (const it of all) {
        if (mediaKindOf(it)) {
          pushUnique(it, 'workshop');
          wValid++;
        } else {
          skippedCount++;
        }
      }
    } catch (_) {
      // Allow pasting a plain local media file or non-workshop folder into workshopDir too.
    }
    if (hasLocalScan()) {
      try {
        const localItems = cloudy.fs.scanLocalMedia(wDir);
        for (const it of (Array.isArray(localItems) ? localItems : [])) {
          pushUnique(it, 'local');
        }
      } catch (_) {
        if (wValid === 0 && !mDir) throw _;
      }
    }
  }

  if (mDir && hasLocalScan()) {
    const localItems = cloudy.fs.scanLocalMedia(mDir);
    for (const it of (Array.isArray(localItems) ? localItems : [])) {
      pushUnique(it, 'local');
    }
  }

  valid.sort((a, b) => a.id.length - b.id.length || a.id.localeCompare(b.id));
  return valid;
}
function refresh(action) {
  const wDir = get('workshopDir');
  const mDir = get('mediaDir');
  const nextKey = wDir + '\n' + mDir;
  if (nextKey !== rootKey) {
    if (rootKey) { cloudy.ui.clearBackdrop(ID); current = ''; cleared = false; remember(); }
    library = null;
    workshopCount = 0;
    localCount = 0;
    skippedCount = 0;
    rootKey = nextKey;
  }
  if (!wDir && !mDir) return notify('请先填写 Steam 工坊目录或本地壁纸目录/文件');
  if (action === 'scan') library = null;
  if (!library) library = scanLibrary(wDir, mDir);
  const query = get('selectedId').toLowerCase(), filter = get('filter') || 'all';
  const allFiltered = library.map(it => candidate(it, filter)).filter(Boolean);
  const exact = query && library.find(it => it.id.toLowerCase() === query);
  const matches = exact ? [exact] : library.filter(it => !query || String(it.title || '').toLowerCase().includes(query) || String(it.filePath || '').toLowerCase().includes(query));
  let list = matches.map(it => candidate(it, filter)).filter(Boolean);
  if (!list.length && exact && filter !== 'all') {
    list = [candidate(exact, 'all')].filter(Boolean);
  }
  if (!list.length) {
    if (!library.length) {
      cloudy.ui.clearBackdrop(ID);
      return notify(skippedCount > 0 ? '未发现图片或视频壁纸（已跳过 ' + skippedCount + ' 个场景/网页项目）' : '未发现支持的媒体文件（MP4/WebM/MOV/MKV/AVI/WMV/GIF/PNG/JPG/WebP/BMP）');
    }
    return notify('没有符合筛选条件的图片或视频壁纸，请检查类型筛选');
  }
  if (action === 'scan') {
    const parts = [];
    if (workshopCount > 0) parts.push('工坊 ' + workshopCount);
    if (localCount > 0) parts.push('本地 ' + localCount);
    const detail = parts.length ? '（' + parts.join(' / ') + '）' : '';
    const suffix = skippedCount > 0 ? '，已忽略 ' + skippedCount + ' 个场景/网页' : '';
    const avail = exact ? allFiltered.length : list.length;
    return notify('扫描到 ' + library.length + ' 项' + detail + '，当前可选 ' + avail + ' 项' + suffix);
  }
  let posID = current;
  if ((action === 'next' || action === 'prev' || action === 'random') && exact && allFiltered.length > 0) {
    list = allFiltered;
    posID = current || exact.id;
  }
  const n = list.length, pos = list.findIndex(c => c.item.id === posID);
  let i = Math.max(0, pos);
  if (action === 'prev') i = pos < 0 ? n-1 : (pos+n-1)%n;
  if (action === 'next') i = (pos+1)%n;
  if (action === 'random') i = pos < 0 ? Math.floor(Math.random()*n) : (pos+1+Math.floor(Math.random()*(n-1)))%n;
  const pick = list[i], scope = get('target');
  // The host replaces the same ID after synchronous validation. Disposing an old handle would clear the new entry.
  cloudy.ui.setBackdrop({id:ID, targets:scope === 'home' || scope === 'nowplaying' ? [scope] : ['home','nowplaying'],
    kind:pick.kind, path:pick.path, previewPath:pick.previewPath || '', fit:get('fit') || 'cover',
    fps:Math.round(number('fps',60,1,120)), opacity:number('opacity',0.88,0.05,1), dim:number('dim',0.25,0,0.9), pauseWhenAudioPaused:false});
  current = pick.item.id;
  cleared = false;
  remember();
  const title = String(pick.item.title || current).replace(/[\x00-\x1f]/g,' ').slice(0,40);
  if (action !== 'startup' || pick.label === '预览图' || pick.label === '动图预览') {
    notify((i+1)+'/'+n+' · '+title+' · '+pick.label);
  }
}
function run(action) {
  try {
    if (action === 'clear') {
      cloudy.ui.clearBackdrop(ID);
      cleared = true;
      remember();
      return notify('已恢复默认背景，选择「应用」可恢复壁纸');
    }
    refresh(action);
  } catch (e) { notify(/ffmpeg/i.test(String(e)) ? '动态视频需要 FFmpeg、Windows 原生解码或有效预览图' : '无法加载壁纸，请检查壁纸目录和媒体文件'); }
}
function enable(ctx) {
  const saved = cloudy.storage.get('selection') || {};
  current = saved.id || '';
  cleared = !!saved.cleared;
  const commands = {scan:'重新扫描壁纸',apply:'应用当前筛选',next:'下一张',prev:'上一张',random:'随机换一张',clear:'恢复默认背景'};
  Object.keys(commands).forEach(id => {
    ctx.subscriptions.push(cloudy.ui.registerCommand({id,title:'映幕 · '+commands[id]}, () => run(id)));
  });
  ctx.subscriptions.push(cloudy.config.onChange(() => {
    const q = get('selectedId');
    const qChanged = q !== lastQuery;
    lastQuery = q;
    const nextKey = get('workshopDir') + '\n' + get('mediaDir');
    if (!cleared || qChanged || nextKey !== rootKey) run('config');
  }));
  lastQuery = get('selectedId');
  const initKey = get('workshopDir') + '\n' + get('mediaDir');
  if (cleared) rootKey = initKey;
  else if (get('workshopDir') || get('mediaDir')) run('startup');
}
exports.activate = exports.onEnable = enable;
exports.deactivate = exports.onDisable = function () { cloudy.ui.clearBackdrop(ID); library = null; workshopCount = 0; localCount = 0; skippedCount = 0; };
