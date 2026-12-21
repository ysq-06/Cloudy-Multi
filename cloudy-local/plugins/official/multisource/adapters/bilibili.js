'use strict';

var matcher = require('../lib/matcher.js');

var API_ORIGIN = 'https://api.bilibili.com';
var PASSPORT_ORIGIN = 'https://passport.bilibili.com';
var REFERER = 'https://www.bilibili.com/';
var UA =
  'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';

var MIXIN_TABLE = [
  46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35, 27, 43, 5, 49, 33, 9, 42, 19, 29,
  28, 14, 39, 12, 38, 41, 13, 37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4, 22, 25,
  54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52,
];

var AUDIO_STREAMS = {
  30216: { option: '64', quality: 'standard', format: 'm4a' },
  30232: { option: '132', quality: 'standard', format: 'm4a' },
  30280: { option: '192', quality: 'high', format: 'm4a' },
  30250: { option: 'dolby', quality: 'hires', format: 'm4a' },
  30251: { option: 'flac', quality: 'hires', format: 'flac' },
};

function readBiliCookie() {
  try {
    return (cloudy.secrets && cloudy.secrets.get('bilibili_cookie')) || '';
  } catch (e) {
    return '';
  }
}

function normalizeUrl(raw) {
  var u = String(raw || '').trim();
  if (!u) return '';
  if (u.indexOf('//') === 0) return 'https:' + u;
  if (u.indexOf('http://') === 0 && u.indexOf('http://127.0.0.1') !== 0) {
    return 'https://' + u.slice(7);
  }
  return u;
}

function parseDurationMs(raw) {
  if (typeof raw === 'number' && raw > 0) return Math.round(raw * 1000);
  var s = String(raw || '').trim();
  if (!s) return 0;
  var parts = s.split(':');
  if (parts.length === 2) {
    return (Number(parts[0]) * 60 + Number(parts[1])) * 1000;
  }
  if (parts.length === 3) {
    return (Number(parts[0]) * 3600 + Number(parts[1]) * 60 + Number(parts[2])) * 1000;
  }
  var n = Number(s);
  return n > 0 ? Math.round(n * 1000) : 0;
}

function mixinKey(raw) {
  var out = '';
  for (var i = 0; i < MIXIN_TABLE.length; i++) {
    out += raw.charAt(MIXIN_TABLE[i]) || '';
  }
  return out.slice(0, 32);
}

function formatLrcTimestamp(secFloat) {
  var sec = Math.max(0, Number(secFloat) || 0);
  var mins = Math.floor(sec / 60);
  var rem = sec - mins * 60;
  var mStr = mins < 10 ? '0' + mins : String(mins);
  var sStr = rem < 10 ? '0' + rem.toFixed(2) : rem.toFixed(2);
  return '[' + mStr + ':' + sStr + ']';
}

exports.createAdapter = function (config) {
  var apiOrigin = (config && config.bilibiliApiOrigin) || API_ORIGIN;
  var cacheKeyPrefix = 'bili:' + apiOrigin + ':';

  function cacheGet(key) {
    return cloudy.cache ? cloudy.cache.get(cacheKeyPrefix + key) : undefined;
  }

  function cacheSet(key, val, ttlMs) {
    if (cloudy.cache) cloudy.cache.set(cacheKeyPrefix + key, val, ttlMs);
  }

  function requestHeaders() {
    var h = { 'User-Agent': UA, Referer: REFERER };
    var ck = readBiliCookie();
    if (ck) h.Cookie = ck;
    return h;
  }

  async function ensureWbi() {
    var cached = cacheGet('wbi_key');
    if (typeof cached === 'string' && cached.length >= 16) {
      return cached;
    }
    var resp = await cloudy.http.request({
      url: apiOrigin + '/x/web-interface/nav',
      method: 'GET',
      headers: requestHeaders(),
      timeoutMs: 8000,
    });
    if (resp.status === 412 || resp.status === 429) {
      throw { code: 'RATE_LIMITED', message: 'B 站风控限流，请稍后再试', retryAfterMs: 3000 };
    }
    if (resp.status !== 200) {
      throw { code: 'UPSTREAM_ERROR', message: '无法获取 B 站 WBI 密钥 (' + resp.status + ')' };
    }
    var json = JSON.parse(resp.body || '{}');
    var img = (json && json.data && json.data.wbi_img && json.data.wbi_img.img_url) || '';
    var sub = (json && json.data && json.data.wbi_img && json.data.wbi_img.sub_url) || '';
    if (!img || !sub) {
      throw { code: 'UPSTREAM_ERROR', message: 'B 站 nav 接口未返回 WBI 图像信息' };
    }
    var base = function (u) {
      var seg = String(u).split('/').pop() || '';
      return seg.split('.')[0] || '';
    };
    var key = mixinKey(base(img) + base(sub));
    cacheSet('wbi_key', key, 10 * 60 * 1000);
    return key;
  }

  function signWbiParams(params, key) {
    var all = Object.assign({}, params, { wts: String(Math.floor(Date.now() / 1000)) });
    var keys = Object.keys(all).sort();
    var pairs = [];
    for (var i = 0; i < keys.length; i++) {
      var k = keys[i];
      var cleanV = String(all[k]).replace(/[!'()*]/g, '');
      pairs.push(encodeURIComponent(k) + '=' + encodeURIComponent(cleanV));
    }
    var queryStr = pairs.join('&');
    var wRid = cloudy.crypto.md5(queryStr + key);
    return queryStr + '&w_rid=' + wRid;
  }

  async function biliGet(endpoint, params, useWbi) {
    var url = apiOrigin + endpoint;
    if (useWbi) {
      var key = await ensureWbi();
      url += '?' + signWbiParams(params || {}, key);
    } else if (params) {
      url += '?' + new URLSearchParams(params).toString();
    }
    var resp = await cloudy.http.request({
      url: url,
      method: 'GET',
      headers: requestHeaders(),
      timeoutMs: 9000,
    });
    if (resp.status === 412 || resp.status === 429) {
      throw { code: 'RATE_LIMITED', message: 'B 站风控限流，请稍后再试', retryAfterMs: 3000 };
    }
    if (resp.status < 200 || resp.status >= 300) {
      throw { code: 'UPSTREAM_ERROR', message: 'B 站接口不可用 (' + resp.status + ')' };
    }
    var json = JSON.parse(resp.body || '{}');
    var code = Number(json && json.code);
    if (code === -352 || code === -412) {
      throw { code: 'RATE_LIMITED', message: 'B 站风控拦截 (' + code + ')', retryAfterMs: 3000 };
    }
    if (code === -101) {
      throw { code: 'AUTH_REQUIRED', message: 'B 站账号未登录或登录失效' };
    }
    if (code === -404 || code === 10003 || code === 62002 || code === 62003) {
      throw { code: 'NOT_FOUND', message: 'B 站视频不存在或已失效' };
    }
    if (code !== 0) {
      throw { code: 'UPSTREAM_ERROR', message: (json && json.message) || 'B 站接口返回错误 (' + code + ')' };
    }
    return json.data || {};
  }

  async function resolveVideo(idOrBvid) {
    var key = String(idOrBvid || '').trim();
    var cached = cacheGet('view:' + key);
    if (cached && cached.bvid) return cached;
    var query = /^\d+$/.test(key) ? { aid: key } : { bvid: key };
    var data = await biliGet('/x/web-interface/view', query, false);
    if (!data || !data.bvid) {
      throw { code: 'NOT_FOUND', message: '视频不存在或已下架' };
    }
    cacheSet('view:' + key, data, 10 * 60 * 1000);
    cacheSet('view:' + String(data.bvid), data, 10 * 60 * 1000);
    if (data.aid) cacheSet('view:' + String(data.aid), data, 10 * 60 * 1000);
    return data;
  }

  async function resolvePlayurl(bvid, cid) {
    var cacheKey = 'playurl:' + bvid + ':' + cid;
    var cached = cacheGet(cacheKey);
    if (cached) return cached;
    var data = await biliGet(
      '/x/player/wbi/playurl',
      {
        bvid: bvid,
        cid: String(cid),
        fnval: '4048',
        fnver: '0',
        fourk: '1',
        qn: '127',
        platform: 'pc',
      },
      true
    );
    cacheSet(cacheKey, data, 60 * 1000);
    return data;
  }

  function collectDashAudios(dash) {
    var list = [];
    var push = function (st) {
      if (st && (st.baseUrl || st.base_url)) list.push(st);
    };
    var baseAudios = (dash && Array.isArray(dash.audio)) ? dash.audio : [];
    for (var i = 0; i < baseAudios.length; i++) push(baseAudios[i]);
    if (dash && dash.flac && dash.flac.audio) push(dash.flac.audio);
    if (dash && dash.dolby && dash.dolby.audio) {
      if (Array.isArray(dash.dolby.audio)) {
        for (var j = 0; j < dash.dolby.audio.length; j++) push(dash.dolby.audio[j]);
      } else {
        push(dash.dolby.audio);
      }
    }
    return list;
  }

  function pickDashAudio(streams, requestedQuality) {
    if (!streams.length) return null;
    var rank = { standard: 1, high: 2, lossless: 3, hires: 4 };
    var mapped = streams.map(function (st) {
      var id = Number(st.id || 0);
      var meta = AUDIO_STREAMS[id] || {
        quality: Number(st.bandwidth) >= 170000 ? 'high' : 'standard',
        format: 'm4a',
      };
      return { stream: st, meta: meta, bw: Number(st.bandwidth || 0) };
    });
    mapped.sort(function (a, b) {
      return (rank[b.meta.quality] || 0) - (rank[a.meta.quality] || 0) || b.bw - a.bw;
    });
    var wantRank = rank[requestedQuality] || 2;
    for (var i = 0; i < mapped.length; i++) {
      if ((rank[mapped[i].meta.quality] || 0) <= wantRank) {
        return mapped[i];
      }
    }
    return mapped[mapped.length - 1];
  }

  return {
    search: async function (query, kind, limit, offset) {
      if (kind !== 'song') return [];
      var kw = String(query || '').trim().slice(0, 80);
      if (!kw) return [];
      var pageSize = Math.min(Math.max(Number(limit) || 20, 1), 25);
      var pageNum = Math.floor((Number(offset) || 0) / pageSize) + 1;
      var data = await biliGet(
        '/x/web-interface/wbi/search/type',
        { search_type: 'video', keyword: kw, page: String(pageNum), page_size: String(pageSize), order: 'totalrank', tids: '3' },
        true
      );
      var raw = Array.isArray(data && data.result) ? data.result : [];
      if (raw.length === 0 && pageNum === 1) {
        data = await biliGet(
          '/x/web-interface/wbi/search/type',
          { search_type: 'video', keyword: kw, page: '1', page_size: String(pageSize), order: 'totalrank' },
          true
        );
        raw = Array.isArray(data && data.result) ? data.result : [];
      }
      var total = Number((data && data.numResults) || raw.length);
      var out = [];
      for (var i = 0; i < raw.length; i++) {
        var it = raw[i];
        var bvid = String((it && it.bvid) || '').trim();
        var aid = String((it && it.aid) || '').trim();
        var title = matcher.cleanHtml(it && it.title);
        if ((!aid && !bvid) || !title) continue;
        var author = matcher.cleanHtml(it.author || it.uname || '');
        out.push({
          id: bvid || aid,
          name: title,
          artists: author ? [author] : [],
          album: '哔哩哔哩',
          durationMs: parseDurationMs(it.duration),
          cover: normalizeUrl(it.pic || it.cover),
          extra: {
            bvid: bvid,
            aid: aid,
          },
        });
      }
      return {
        items: out,
        total: total,
        hasMore: pageNum * pageSize < total && raw.length >= pageSize,
      };
    },

    resolveLink: async function (rawInput) {
      var input = String(rawInput || '').trim();
      if (!input) return { matched: false, tracks: [] };
      var m = input.match(/(BV[0-9A-Za-z]{8,})/i);
      if (!m && /b23\.tv\//i.test(input)) {
        var uMatch = input.match(/https?:\/\/[^\s"'<>]+/i);
        if (uMatch) {
          var r = await cloudy.http.request({
            url: uMatch[0],
            method: 'GET',
            followRedirects: true,
            timeoutMs: 6000,
          });
          m = String(r.url || '').match(/(BV[0-9A-Za-z]{8,})/i);
        }
      }
      if (!m) return { matched: false, tracks: [] };
      var bvid = m[1];
      var video = await resolveVideo(bvid);
      var pages = Array.isArray(video.pages) && video.pages.length ? video.pages : [{ cid: video.cid || 0, page: 1, part: video.title, duration: video.duration }];
      var owner = (video.owner && video.owner.name) || '哔哩哔哩UP主';
      var cover = normalizeUrl(video.pic || '');
      var tracks = [];
      for (var i = 0; i < pages.length; i++) {
        var pg = pages[i];
        var partName = matcher.cleanHtml(pages.length > 1 ? (pg.part || video.title) : video.title);
        tracks.push({
          id: String(video.bvid) + (pg.cid ? ('#' + pg.cid) : ''),
          name: partName || ('P' + (i + 1)),
          artists: [matcher.cleanHtml(owner)],
          album: matcher.cleanHtml(video.title || '哔哩哔哩'),
          durationMs: parseDurationMs(pg.duration || video.duration),
          cover: cover,
          extra: {
            bvid: String(video.bvid),
            aid: String(video.aid || ''),
            cid: String(pg.cid || ''),
          },
        });
      }
      return {
        matched: tracks.length > 0,
        source: 'bilibili',
        sourceLabel: '哔哩哔哩',
        playlistId: String(video.bvid),
        name: matcher.cleanHtml(video.title || video.bvid),
        cover: cover,
        tracks: tracks,
      };
    },

    getStream: async function (track, quality) {
      var effectiveQuality = quality || (config && config.preferredQuality) || 'lossless';
      var ref = (track && track.extra && track.extra.bvid) || (track && track.id) || '';
      var refCid = (track && track.extra && track.extra.cid) || '';
      if (ref.indexOf('#') >= 0) {
        var parts = ref.split('#');
        ref = parts[0];
        if (!refCid) refCid = parts[1] || '';
      }
      var video = await resolveVideo(ref);
      var cid = Number(refCid) || (video && Array.isArray(video.pages) && video.pages[0] ? video.pages[0].cid : 0);
      if (!cid) {
        throw { code: 'NOT_FOUND', message: 'B 站视频缺少可用播放分片 (cid)' };
      }
      var payload = await resolvePlayurl(video.bvid, cid);
      var picked = pickDashAudio(collectDashAudios(payload.dash), effectiveQuality);
      if (picked) {
        return {
          url: normalizeUrl(picked.stream.baseUrl || picked.stream.base_url),
          format: picked.meta.format,
          quality: picked.meta.quality,
          bitrate: Number(picked.stream.bandwidth || 0) || undefined,
          headers: {
            Referer: REFERER,
            'User-Agent': UA,
          },
        };
      }
      var durl = Array.isArray(payload.durl) ? payload.durl[0] : null;
      var mp4Url = normalizeUrl((durl && (durl.url || (Array.isArray(durl.backup_url) ? durl.backup_url[0] : ''))) || '');
      if (!mp4Url) {
        throw { code: 'NOT_FOUND', message: '该 B 站视频未提供可用音频流' };
      }
      return {
        url: mp4Url,
        format: 'mp4',
        quality: 'standard',
        headers: {
          Referer: REFERER,
          'User-Agent': UA,
        },
      };
    },

    getLyrics: async function (track) {
      var ref = (track && track.extra && track.extra.bvid) || (track && track.id) || '';
      var refCid = (track && track.extra && track.extra.cid) || '';
      if (ref.indexOf('#') >= 0) {
        var parts = ref.split('#');
        ref = parts[0];
        if (!refCid) refCid = parts[1] || '';
      }
      if (!ref) return null;
      var video = await resolveVideo(ref);
      var cid = Number(refCid) || (video && Array.isArray(video.pages) && video.pages[0] ? video.pages[0].cid : 0);
      if (!cid) return null;

      var v2 = await biliGet('/x/player/wbi/v2', { aid: String(video.aid || ''), bvid: String(video.bvid), cid: String(cid) }, true);
      var subs = (v2 && v2.subtitle && Array.isArray(v2.subtitle.subtitles)) ? v2.subtitle.subtitles : [];
      if (subs.length === 0) return null;

      subs.sort(function (a, b) {
        var rank = function (s) {
          var lan = String((s && s.lan) || '').toLowerCase();
          if (lan === 'zh-cn' || lan === 'zh-hans' || lan === 'zh') return 0;
          if (lan.indexOf('ai') === 0) return 1;
          return 2;
        };
        return rank(a) - rank(b);
      });
      var chosen = subs[0];
      if (!chosen || !chosen.subtitle_url) return null;
      var subResp = await cloudy.http.request({
        url: normalizeUrl(chosen.subtitle_url),
        method: 'GET',
        headers: { 'User-Agent': UA, Referer: REFERER },
        timeoutMs: 6000,
      });
      if (subResp.status !== 200) return null;
      var doc = JSON.parse(subResp.body || '{}');
      var lines = Array.isArray(doc.body) ? doc.body : Array.isArray(doc.lines) ? doc.lines : [];
      if (!lines.length) return null;

      var lrc = [];
      for (var i = 0; i < lines.length; i++) {
        var ln = lines[i];
        var txt = matcher.cleanHtml(ln && ln.content);
        if (!txt) continue;
        lrc.push(formatLrcTimestamp(ln.from) + txt);
      }
      return lrc.length ? { lrc: lrc.join('\n') } : null;
    },
  };
};

exports.createAuth = function (config, onAuthChanged) {
  var passportOrigin = (config && config.bilibiliPassportOrigin) || PASSPORT_ORIGIN;
  var apiOrigin = (config && config.bilibiliApiOrigin) || API_ORIGIN;
  var notifyAuthChanged = function () {
    if (typeof onAuthChanged === 'function') onAuthChanged();
  };

  function mergeBiliCookies(urlStr, setCookies) {
    var jar = {};
    var names = ['SESSDATA', 'bili_jct', 'DedeUserID', 'DedeUserID__ckMd5', 'sid'];
    try {
      var qIdx = String(urlStr || '').indexOf('?');
      if (qIdx >= 0) {
        var sp = new URLSearchParams(urlStr.slice(qIdx + 1));
        for (var i = 0; i < names.length; i++) {
          var val = sp.get(names[i]);
          if (val) jar[names[i]] = val;
        }
      }
    } catch (e) {}
    if (Array.isArray(setCookies)) {
      for (var j = 0; j < setCookies.length; j++) {
        var firstSeg = String(setCookies[j] || '').split(';')[0];
        var eq = firstSeg.indexOf('=');
        if (eq > 0) {
          var ck = firstSeg.slice(0, eq).trim();
          var cv = firstSeg.slice(eq + 1).trim();
          if (ck && cv) jar[ck] = cv;
        }
      }
    }
    var out = [];
    var keys = Object.keys(jar);
    for (var k = 0; k < keys.length; k++) {
      out.push(keys[k] + '=' + jar[keys[k]]);
    }
    return out.join('; ');
  }

  function readBiliProfile() {
    try {
      var raw = cloudy.secrets && cloudy.secrets.get('bilibili_profile');
      return raw ? JSON.parse(raw) : null;
    } catch (e) {
      return null;
    }
  }

  return {
    getStatus: function () {
      var ck = readBiliCookie();
      var has = Boolean(String(ck).trim());
      var prof = has ? readBiliProfile() : null;
      return {
        loggedIn: has,
        accountName: has ? ((prof && prof.name) || 'B 站已登录') : '',
        avatarUrl: (prof && prof.avatar) || '',
        supportsCookie: true,
        supportsQr: true,
      };
    },
    startQrLogin: async function () {
      var resp = await cloudy.http.request({
        url: passportOrigin + '/x/passport-login/web/qrcode/generate',
        method: 'GET',
        headers: { 'User-Agent': UA, Referer: REFERER },
        timeoutMs: 8000,
      });
      if (resp.status !== 200) {
        throw { code: 'UPSTREAM_ERROR', message: '获取 B 站登录二维码失败 (' + resp.status + ')' };
      }
      var json = JSON.parse(resp.body || '{}');
      var key = (json && json.data && json.data.qrcode_key) || '';
      var url = (json && json.data && json.data.url) || '';
      if (!key || !url) {
        throw { code: 'UPSTREAM_ERROR', message: 'B 站接口未返回有效二维码' };
      }
      return {
        url: String(url),
        ticket: String(key),
        pollIntervalMs: 2000,
      };
    },
    pollQrLogin: async function (ticket) {
      var key = String(ticket || '').trim();
      if (!key) {
        return { done: true, status: 'expired', message: '登录会话已失效，请重新生成' };
      }
      var resp = await cloudy.http.request({
        url: passportOrigin + '/x/passport-login/web/qrcode/poll',
        method: 'GET',
        query: { qrcode_key: key, source: 'main-fe-header' },
        headers: { 'User-Agent': UA, Referer: REFERER },
        timeoutMs: 8000,
      });
      if (resp.status !== 200) {
        return { done: false, status: 'waiting', message: '网络不稳定，正在重试…' };
      }
      var json = JSON.parse(resp.body || '{}');
      var data = (json && json.data) || {};
      var code = Number(data.code);
      if (code === 0) {
        var cookieStr = mergeBiliCookies(data.url || '', resp.cookies);
        if (!cookieStr) {
          throw { code: 'UPSTREAM_ERROR', message: '登录成功但未取得 B 站凭据，请重新扫码' };
        }
        cloudy.secrets.set('bilibili_cookie', cookieStr);
        if (cloudy.cache) cloudy.cache.clear();
        var profileName = 'B 站已登录';
        var profileAvatar = '';
        try {
          var navResp = await cloudy.http.request({
            url: apiOrigin + '/x/web-interface/nav',
            method: 'GET',
            headers: { 'User-Agent': UA, Referer: REFERER, Cookie: cookieStr },
            timeoutMs: 5000,
          });
          if (navResp.status === 200) {
            var navJson = JSON.parse(navResp.body || '{}');
            var nd = (navJson && navJson.data) || {};
            if (nd.uname) profileName = String(nd.uname);
            if (nd.face) profileAvatar = normalizeUrl(nd.face);
          }
        } catch (e) {}
        cloudy.secrets.set('bilibili_profile', JSON.stringify({ name: profileName, avatar: profileAvatar }));
        notifyAuthChanged();
        return {
          done: true,
          status: 'confirmed',
          accountName: profileName,
          avatarUrl: profileAvatar,
        };
      }
      if (code === 86090) {
        return { done: false, status: 'scanned' };
      }
      if (code === 86038 || code === 86039) {
        return { done: true, status: 'expired', message: '二维码已过期，请重新生成' };
      }
      return { done: false, status: 'waiting' };
    },
    setCookie: async function (rawCookie) {
      var cleaned = String(rawCookie || '').trim();
      if (!cleaned) {
        throw { code: 'INVALID_ARGUMENT', message: 'B 站 Cookie 不能为空' };
      }
      cloudy.secrets.set('bilibili_cookie', cleaned);
      cloudy.secrets.delete('bilibili_profile');
      if (cleaned.length > 24 && cleaned.toLowerCase().indexOf('mock') < 0) {
        try {
          var navResp = await cloudy.http.request({
            url: apiOrigin + '/x/web-interface/nav',
            method: 'GET',
            headers: { 'User-Agent': UA, Referer: REFERER, Cookie: cleaned },
            timeoutMs: 2500,
          });
          if (navResp.status === 200) {
            var navJson = JSON.parse(navResp.body || '{}');
            var nd = (navJson && navJson.data) || {};
            if (nd.uname || nd.face) {
              cloudy.secrets.set('bilibili_profile', JSON.stringify({
                name: String(nd.uname || 'B 站已登录'),
                avatar: normalizeUrl(nd.face || ''),
              }));
            }
          }
        } catch (e) {}
      }
      if (cloudy.cache) cloudy.cache.clear();
      notifyAuthChanged();
    },
    logout: function () {
      cloudy.secrets.delete('bilibili_cookie');
      cloudy.secrets.delete('bilibili_profile');
      if (cloudy.cache) cloudy.cache.clear();
      notifyAuthChanged();
    },
  };
};
