'use strict';

var matcher = require('../lib/matcher.js');

var API_ORIGIN = 'https://bd-api.kuwo.cn/api/';
var LYRIC_ORIGIN = 'https://mlyric.kuwo.cn/mobi.s';
var USER_AGENT = 'Dart/3.3 (dart:io)';
var NATIVE_USER_AGENT = 'BoDianMusic/5.9.1 (Android; cn.wenyu.bodian)';
var NATIVE_KEY = 'bd2025@';
var SIGN_SEED = 'kuwotest';

function ensureDeviceID() {
  var saved = cloudy.storage.get('bodian_devid');
  if (typeof saved === 'string' && saved.length >= 16) return saved;
  var created = cloudy.crypto.randomHex(16);
  cloudy.storage.set('bodian_devid', created);
  return created;
}

function normalizeUrl(raw) {
  var u = String(raw || '').trim();
  if (u.indexOf('http://') === 0) return 'https://' + u.slice(7);
  if (/^https:\/\//i.test(u)) return u;
  return '';
}

function normalizeCover(raw) {
  return normalizeUrl(raw).replace(/\.webp(?=$|[?#])/i, '.jpg');
}

function signQuery(apiPath, paramsObj, kpkMode) {
  var sp = new URLSearchParams(paramsObj);
  var qStr = sp.toString();
  var chars = [];
  for (var i = 0; i < qStr.length; i++) {
    var ch = qStr.charAt(i);
    if (/[a-z0-9]/i.test(ch)) chars.push(ch);
  }
  chars.sort();
  var seed = SIGN_SEED + chars.join('');
  var signedPath = '/api/' + String(apiPath || '').replace(/^\/+/, '');
  return cloudy.crypto.md5(seed + signedPath);
}

function bodianHeaders(devid, nativeMode) {
  if (nativeMode) {
    var payload = JSON.stringify({
      devId: devid,
      ver: '5.9.1',
      plat: 'ar',
      net: 'wifi',
      channel: 'wenyu',
      qimei36: '',
      ultraHD: 0,
      h265supported: 0,
      svrVer: 50,
      currentOsVersion: 35,
      uid: '',
      token: '',
    });
    return {
      Accept: 'application/json',
      client: 'android',
      'X-Requested-With': 'cn.wenyu.bodian',
      'api-ver': '2',
      payload: cloudy.crypto.xorBase64(payload, NATIVE_KEY),
      'User-Agent': NATIVE_USER_AGENT,
    };
  }
  return {
    'User-Agent': USER_AGENT,
    plat: 'win',
    channel: 'W1',
    ver: '1.1.7',
    svrver: '13',
    'api-ver': 'application/json',
    brand: 'Windows',
    net: 'wifi',
    devid: devid,
    qimei36: devid,
  };
}

function mapTrack(wire) {
  if (!wire) return null;
  var id = String(wire.id || wire.rid || wire.musicRid || '').trim();
  var name = matcher.cleanHtml(wire.name || wire.songName || '');
  if (!id || !name) return null;

  var artists = [];
  if (Array.isArray(wire.artists) && wire.artists.length > 0) {
    for (var i = 0; i < wire.artists.length; i++) {
      var n = matcher.cleanHtml(wire.artists[i] && wire.artists[i].name);
      if (n) artists.push(n);
    }
  } else if (wire.artist) {
    artists = String(wire.artist).split(/[&/、]/).map(function (s) { return matcher.cleanHtml(s); }).filter(Boolean);
  }
  var sec = Number(wire.duration) || 0;
  return {
    id: id,
    name: name,
    artists: artists,
    album: matcher.cleanHtml(wire.album || ''),
    durationMs: sec > 0 ? Math.round(sec * 1000) : 0,
    cover: normalizeCover(wire.albumPic || wire.albumPic120 || wire.pic || wire.cover),
  };
}

function readBodianCookie() {
  try {
    return (cloudy.secrets && cloudy.secrets.get('bodian_cookie')) || '';
  } catch (e) {
    return '';
  }
}

function qualityCascade(requested) {
  if (requested === 'lossless' || requested === 'hires') {
    return [
      { quality: 'lossless', format: 'flac', br: '2000' },
      { quality: 'high', format: 'mp3', br: '320' },
      { quality: 'standard', format: 'mp3', br: '128' },
    ];
  }
  if (requested === 'high') {
    return [
      { quality: 'high', format: 'mp3', br: '320' },
      { quality: 'standard', format: 'mp3', br: '128' },
    ];
  }
  return [{ quality: 'standard', format: 'mp3', br: '128' }];
}

exports.createAdapter = function (config) {
  var apiOrigin = (config && config.bodianApiOrigin) || API_ORIGIN;
  var lyricOrigin = (config && config.bodianLyricOrigin) || LYRIC_ORIGIN;

  async function apiGet(path, query, options) {
    var devid = ensureDeviceID();
    var params = Object.assign({ uid: '-1', token: '' }, query || {});
    if (options && options.signed) {
      params.timestamp = String(Date.now());
      params.sign = signQuery(path, params, false);
    }
    var headers = bodianHeaders(devid, options && options.native);
    var cookie = readBodianCookie();
    if (cookie) headers.Cookie = cookie;
    var resp = await cloudy.http.request({
      url: apiOrigin + String(path || '').replace(/^\/+/, ''),
      method: 'GET',
      query: params,
      headers: headers,
      timeoutMs: 9000,
    });
    if (resp.status === 429) {
      throw { code: 'RATE_LIMITED', message: '波点音乐接口限流', retryAfterMs: 3000 };
    }
    if (resp.status < 200 || resp.status >= 300) {
      throw { code: 'UPSTREAM_ERROR', message: '波点音乐接口异常 (' + resp.status + ')' };
    }
    var envelope = JSON.parse(resp.body || '{}');
    var code = Number(envelope && envelope.code);
    if (code !== 200) {
      if (code === -101 || code === 11012) {
        throw { code: 'AUTH_REQUIRED', message: '波点音乐登录状态已失效' };
      }
      if (code === 20012 || code === 20018 || code === 20019) {
        throw { code: 'COPYRIGHT_RESTRICTED', message: '波点音乐暂不提供该曲目完整版播放权限' };
      }
      throw { code: 'UPSTREAM_ERROR', message: '波点音乐返回错误 (' + code + ')' };
    }
    return (envelope && envelope.data) || {};
  }

  return {
    search: async function (query, kind, limit, offset) {
      if (kind !== 'song') return [];
      var rn = Math.min(Math.max(Number(limit) || 20, 1), 30);
      var pn = Math.floor((Number(offset) || 0) / rn);
      var data = await apiGet('search/music/list', {
        keyword: String(query || '').trim(),
        pn: String(pn),
        rn: String(rn),
        correct: '1',
      });
      var raw = Array.isArray(data && data.resultList) ? data.resultList : [];
      var total = Number((data && data.total) || raw.length);
      var out = [];
      for (var i = 0; i < raw.length; i++) {
        var tr = mapTrack(raw[i]);
        if (tr) out.push(tr);
      }
      return {
        items: out,
        total: total,
        hasMore: (pn + 1) * rn < total && raw.length >= rn,
      };
    },

    getStream: async function (track, quality) {
      var effectiveQuality = quality || (config && config.preferredQuality) || 'lossless';
      var devid = ensureDeviceID();
      var songId = String((track && track.id) || '').trim();
      if (!/^\d+$/.test(songId)) {
        throw { code: 'NOT_FOUND', message: '波点音乐曲目 ID 无效' };
      }
      var cands = qualityCascade(effectiveQuality);
      for (var i = 0; i < cands.length; i++) {
        var cand = cands[i];
        try {
          var data = await apiGet('play/music/v2/audioUrl', {
            devId: devid,
            musicId: songId,
            format: cand.format,
            br: cand.br,
            freeSign: '',
          });
          var audioUrl = normalizeUrl((data && (data.audioHttpsUrl || data.audioUrl)) || '');
          var fmt = String((data && data.format) || cand.format || 'mp3').toLowerCase();
          if (audioUrl && (fmt === 'mp3' || fmt === 'flac')) {
            return {
              url: audioUrl,
              format: fmt,
              quality: fmt === 'flac' ? 'lossless' : Number(data.bitrate) >= 320 ? 'high' : 'standard',
              bitrate: Number(data.bitrate) || undefined,
              isPreview: false,
            };
          }
        } catch (err) {
          // Try lower quality or audition fallback.
        }
      }

      // Audition trial fallback via signed checkRight (explicitly marked as preview).
      var check = await apiGet(
        'play/music/v2/checkRight',
        { musicId: songId, freeSign: '' },
        { signed: true }
      );
      var audition = (check && check.audition) || {};
      var trialUrl = normalizeUrl(audition.https || audition.url || audition.car_url_https || '');
      if (!trialUrl) {
        throw { code: 'COPYRIGHT_RESTRICTED', message: '当前波点音乐曲目需要会员或无可用试听源' };
      }
      return {
        url: trialUrl,
        format: 'mp3',
        quality: 'standard',
        isPreview: true,
      };
    },

    getLyrics: async function (track) {
      var songId = String((track && track.id) || '').trim();
      if (!/^\d+$/.test(songId)) return null;
      var plain = [
        'type=lyric',
        'req=2',
        'lrcx=0',
        'rid=' + encodeURIComponent(songId),
        'songname=',
        'artist=',
        'corp=kuwo',
        'fromchannel=bodian',
      ].join('&');
      var q = cloudy.crypto.base64Encode(plain);
      var resp = await cloudy.http.request({
        url: lyricOrigin,
        method: 'GET',
        query: { f: 'bodian', q: q },
        headers: { 'User-Agent': USER_AGENT },
        timeoutMs: 8000,
      });
      if (resp.status !== 200) return null;
      var body = JSON.parse(resp.body || '{}');
      var payload = (body && body.data) || body || {};
      if (!payload || !payload.content) return null;
      var lrcText = cloudy.crypto.base64Decode(String(payload.content));
      if (!lrcText || !lrcText.trim()) return null;
      return { lrc: lrcText };
    },
  };
};
