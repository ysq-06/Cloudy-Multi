'use strict';

var matcher = require('../lib/matcher.js');

var GATEWAY = 'https://gateway.kugou.com';
var LOGIN_ORIGIN = 'https://login-user.kugou.com';
var LYRICS_ORIGIN = 'https://lyrics.kugou.com';
var UA = 'Android15-1070-11083-46-0-DiscoveryDRADProtocol-wifi';
var WEB_UA = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
var ANDROID_SALT = 'OIlwieks28dk2k092lksi2UIkp';
var WEB_SALT = 'NVPh5oo715z5DIWAeQlhMDsWXXQV4hwt';
var STREAM_KEY_SALT = '57ae12eb6890223e355ccfcb74edf70d';
var APP_ID = '1005';
var SRC_APP_ID = '2919';
var CLIENT_VER = '20489';
var STREAM_CLIENT_VER = '11430';

function ensureDeviceMid() {
  var saved = cloudy.storage.get('kugou_mid');
  if (typeof saved === 'string' && saved.length >= 16) {
    return saved;
  }
  var mid = cloudy.crypto.md5(cloudy.crypto.randomHex(16));
  cloudy.storage.set('kugou_mid', mid);
  return mid;
}

function signatureAndroid(params, body) {
  var keys = Object.keys(params).sort();
  var parts = [];
  for (var i = 0; i < keys.length; i++) {
    var k = keys[i];
    if (params[k] === undefined || params[k] === null || k === 'signature') continue;
    var val = typeof params[k] === 'object' ? JSON.stringify(params[k]) : String(params[k]);
    parts.push(k + '=' + val);
  }
  return cloudy.crypto.md5(ANDROID_SALT + parts.join('') + (body || '') + ANDROID_SALT);
}

function signatureWeb(params, body) {
  var keys = Object.keys(params).sort();
  var parts = [];
  for (var i = 0; i < keys.length; i++) {
    var k = keys[i];
    if (params[k] === undefined || params[k] === null || k === 'signature') continue;
    parts.push(k + '=' + String(params[k]));
  }
  return cloudy.crypto.md5(WEB_SALT + parts.join('') + (body || '') + WEB_SALT);
}

function parseKugouCookieString(raw) {
  var out = {};
  var pairs = String(raw || '').split(';');
  for (var i = 0; i < pairs.length; i++) {
    var idx = pairs[i].indexOf('=');
    if (idx <= 0) continue;
    var k = pairs[i].slice(0, idx).trim();
    var v = pairs[i].slice(idx + 1).trim();
    if (k) out[k] = v;
  }
  return out;
}

function readKugouSession() {
  try {
    if (!cloudy.secrets) return null;
    var rawSess = cloudy.secrets.get('kugou_session');
    if (rawSess) {
      var parsed = JSON.parse(rawSess);
      if (parsed && parsed.userid && parsed.token) return parsed;
    }
    var rawCookie = cloudy.secrets.get('kugou_cookie');
    if (rawCookie) {
      var kv = parseKugouCookieString(rawCookie);
      if (kv.userid && kv.token) {
        return { userid: kv.userid, token: kv.token, nickname: kv.nickname || ('酷狗用户 ' + kv.userid), avatar: '' };
      }
    }
  } catch (e) {}
  return null;
}

function saveKugouSession(sess) {
  if (!cloudy.secrets) return;
  if (!sess || !sess.userid || !sess.token) {
    cloudy.secrets.delete('kugou_session');
    cloudy.secrets.delete('kugou_cookie');
    return;
  }
  cloudy.secrets.set('kugou_session', JSON.stringify(sess));
  cloudy.secrets.set('kugou_cookie', 'token=' + sess.token + '; userid=' + sess.userid);
}

function signStreamKey(hash, mid, userid) {
  return cloudy.crypto.md5(String(hash || '') + STREAM_KEY_SALT + APP_ID + String(mid) + String(userid || '0'));
}

function buildGatewayParams(extra, mid, clientVer, session) {
  var clienttime = String(Math.floor(Date.now() / 1000));
  var params = {
    dfid: '-',
    mid: mid,
    uuid: '-',
    appid: APP_ID,
    clientver: clientVer || CLIENT_VER,
    clienttime: clienttime,
  };
  if (session && session.userid && session.token) {
    params.userid = String(session.userid);
    params.token = String(session.token);
  }
  var keys = Object.keys(extra || {});
  for (var i = 0; i < keys.length; i++) {
    var k = keys[i];
    if (extra[k] !== undefined && extra[k] !== null) {
      params[k] = String(extra[k]);
    }
  }
  params.signature = signatureAndroid(params, '');
  return { params: params, clienttime: clienttime };
}

function normalizeCover(raw) {
  var u = String(raw || '').trim();
  if (!u) return '';
  u = u.replace(/\{size\}/gi, '400');
  if (u.indexOf('http://') === 0) u = 'https://' + u.slice(7);
  return u;
}

function pickArtists(item) {
  var list = Array.isArray(item && item.Singers) ? item.Singers : [];
  var out = [];
  for (var i = 0; i < list.length; i++) {
    var n = matcher.cleanHtml(list[i] && list[i].name);
    if (n) out.push(n);
  }
  if (out.length === 0 && item && item.SingerName) {
    var raw = matcher.cleanHtml(item.SingerName);
    if (raw) out = raw.split(/[、/]/).map(function (s) { return s.trim(); }).filter(Boolean);
  }
  return out;
}

function mapSong(item) {
  if (!item) return null;
  var hash = String(item.FileHash || item.SQFileHash || item.HQFileHash || '').trim();
  var name = matcher.cleanHtml(item.SongName || item.OriSongName || '');
  if (!hash || !name) return null;

  var durSec = Number(item.Duration || 0);
  return {
    id: hash,
    name: name,
    artists: pickArtists(item),
    album: matcher.cleanHtml(item.AlbumName || ''),
    durationMs: durSec > 0 ? Math.round(durSec * 1000) : 0,
    cover: normalizeCover(item.Image || ''),
    extra: {
      hash: String(item.FileHash || ''),
      hqHash: String(item.HQFileHash || ''),
      sqHash: String(item.SQFileHash || ''),
      resHash: String(item.ResFileHash || ''),
      albumId: String(item.AlbumID || ''),
      albumAudioId: String(item.MixSongID || item.AlbumAudioID || ''),
    },
  };
}

function readKugouCookie() {
  try {
    return (cloudy.secrets && cloudy.secrets.get('kugou_cookie')) || '';
  } catch (e) {
    return '';
  }
}

function buildQualityCandidates(track, requested) {
  var ex = (track && track.extra) || {};
  var resHash = ex.resHash || '';
  var sqHash = ex.sqHash || ex.resHash || '';
  var hqHash = ex.hqHash || '';
  var stdHash = ex.hash || track.id || '';

  var list = [];
  if (requested === 'hires') {
    if (resHash) list.push({ hash: resHash, qParam: 'flac', tier: 'hires', format: 'flac' });
    if (sqHash) list.push({ hash: sqHash, qParam: 'flac', tier: 'lossless', format: 'flac' });
    if (hqHash) list.push({ hash: hqHash, qParam: '320', tier: 'high', format: 'mp3' });
    if (stdHash) list.push({ hash: stdHash, qParam: '128', tier: 'standard', format: 'mp3' });
  } else if (requested === 'lossless') {
    if (sqHash) list.push({ hash: sqHash, qParam: 'flac', tier: 'lossless', format: 'flac' });
    if (hqHash) list.push({ hash: hqHash, qParam: '320', tier: 'high', format: 'mp3' });
    if (stdHash) list.push({ hash: stdHash, qParam: '128', tier: 'standard', format: 'mp3' });
  } else if (requested === 'high') {
    if (hqHash) list.push({ hash: hqHash, qParam: '320', tier: 'high', format: 'mp3' });
    if (stdHash) list.push({ hash: stdHash, qParam: '128', tier: 'standard', format: 'mp3' });
  } else {
    if (stdHash) list.push({ hash: stdHash, qParam: '128', tier: 'standard', format: 'mp3' });
  }
  if (list.length === 0 && track && track.id) {
    list.push({ hash: track.id, qParam: '128', tier: 'standard', format: 'mp3' });
  }
  return list;
}

exports.createAdapter = function (config) {
  var gatewayBase = (config && config.kugouGatewayBase) || GATEWAY;
  var lyricsBase = (config && config.kugouLyricsBase) || LYRICS_ORIGIN;

  return {
    search: async function (query, kind, limit, offset) {
      if (kind !== 'song') return [];
      var pageSize = Math.min(Math.max(Number(limit) || 20, 1), 30);
      var pageNum = Math.floor((Number(offset) || 0) / pageSize) + 1;
      var mid = ensureDeviceMid();
      var built = buildGatewayParams(
        {
          keyword: String(query || '').trim(),
          page: String(pageNum),
          pagesize: String(pageSize),
          platform: 'AndroidFilter',
          iscorrection: '1',
          privilegefilter: '0',
          area_code: '1',
          dopicfull: '1',
        },
        mid,
        CLIENT_VER
      );
      var headers = {
        'User-Agent': UA,
        'x-router': 'complexsearch.kugou.com',
        dfid: '-',
        mid: mid,
        clienttime: built.clienttime,
        'kg-rc': '1',
        'kg-thash': '5d816a0',
        'kg-rec': '1',
        'kg-rf': 'B9EDA08A64250DEFFBCADDEE00F8F25F',
      };
      var cookie = readKugouCookie();
      if (cookie) headers.Cookie = cookie;
      var resp = await cloudy.http.request({
        url: gatewayBase + '/v2/search/song',
        method: 'GET',
        query: built.params,
        headers: headers,
        timeoutMs: 8000,
      });
      if (resp.status === 429) {
        throw { code: 'RATE_LIMITED', message: '酷狗搜索请求过于频繁', retryAfterMs: 3000 };
      }
      if (resp.status < 200 || resp.status >= 300) {
        throw { code: 'UPSTREAM_ERROR', message: '酷狗搜索接口异常 (' + resp.status + ')' };
      }
      var parsed = JSON.parse(resp.body || '{}');
      var rows = (parsed && parsed.data && parsed.data.lists) || [];
      var total = Number((parsed && parsed.data && parsed.data.total) || rows.length);
      var out = [];
      for (var i = 0; i < rows.length; i++) {
        var mapped = mapSong(rows[i]);
        if (mapped) out.push(mapped);
      }
      return {
        items: out,
        total: total,
        hasMore: (pageNum - 1) * pageSize + rows.length < total,
      };
    },

    getStream: async function (track, quality) {
      var effectiveQuality = quality || (config && config.preferredQuality) || 'lossless';
      var mid = ensureDeviceMid();
      var session = readKugouSession();
      var ex = (track && track.extra) || {};
      var cands = buildQualityCandidates(track, effectiveQuality);
      var lastErr = '';
      var cookie = readKugouCookie();

      for (var i = 0; i < cands.length; i++) {
        var c = cands[i];
        var hashLower = String(c.hash || '').toLowerCase();
        var key = signStreamKey(hashLower, mid, session && session.userid);
        var built = buildGatewayParams(
          {
            album_id: ex.albumId || '0',
            area_code: '1',
            hash: hashLower,
            ssa_flag: 'is_fromtrack',
            version: STREAM_CLIENT_VER,
            page_id: '151369488',
            quality: c.qParam,
            album_audio_id: ex.albumAudioId || '0',
            behavior: 'play',
            pid: '2',
            cmd: '26',
            pidversion: '3001',
            IsFreePart: '0',
            ppage_id: '463467626,350369493,788954147',
            cdnBackup: '1',
            key: key,
          },
          mid,
          STREAM_CLIENT_VER,
          session
        );
        var headers = {
          'User-Agent': UA,
          'x-router': 'trackercdn.kugou.com',
          dfid: '-',
          mid: mid,
          clienttime: built.clienttime,
        };
        if (cookie) headers.Cookie = cookie;
        var resp = await cloudy.http.request({
          url: gatewayBase + '/v5/url',
          method: 'GET',
          query: built.params,
          headers: headers,
          timeoutMs: 8000,
        });
        if (resp.status < 200 || resp.status >= 300) {
          lastErr = 'HTTP ' + resp.status;
          continue;
        }
        var data = JSON.parse(resp.body || '{}');
        var urls = Array.isArray(data && data.url) ? data.url : [];
        if (urls.length > 0 && urls[0]) {
          var ext = String(data.extName || c.format || 'mp3').toLowerCase();
          var qOut = c.tier;
          if (ext === 'flac' && qOut !== 'hires') qOut = 'lossless';
          return {
            url: String(urls[0]),
            format: ext,
            quality: qOut,
            size: Number(data.fileSize || 0),
          };
        }
        if (data && data.status === 0 && data.priv_status !== undefined) {
          lastErr = '需要酷狗付费或版权受限';
        }
      }
      throw { code: 'COPYRIGHT_RESTRICTED', message: lastErr || '酷狗音乐暂无该歌曲可用播放源' };
    },

    getLyrics: async function (track) {
      if (!track || (!track.id && !track.name)) return null;
      var ex = track.extra || {};
      var kw = (Array.isArray(track.artists) && track.artists.length ? track.artists[0] + ' - ' : '') + (track.name || '');
      var sResp = await cloudy.http.request({
        url: lyricsBase + '/v1/search',
        method: 'GET',
        query: {
          ver: '1',
          man: 'no',
          client: 'android',
          keyword: kw,
          duration: String(Number(track.durationMs) || 0),
          hash: String(ex.hash || track.id || ''),
          album_audio_id: String(ex.albumAudioId || '0'),
          appid: APP_ID,
          clientver: CLIENT_VER,
          lrctxt: '1',
        },
        headers: { 'User-Agent': UA },
        timeoutMs: 6000,
      });
      if (sResp.status !== 200) return null;
      var sJson = JSON.parse(sResp.body || '{}');
      var cands = Array.isArray(sJson.candidates) ? sJson.candidates : [];
      if (cands.length === 0) return null;
      var cand = cands[0];
      if (!cand || !cand.id || !cand.accesskey) return null;

      var dResp = await cloudy.http.request({
        url: lyricsBase + '/download',
        method: 'GET',
        query: {
          ver: '1',
          client: 'android',
          id: String(cand.id),
          accesskey: String(cand.accesskey),
          fmt: 'krc',
          charset: 'utf8',
        },
        headers: { 'User-Agent': UA },
        timeoutMs: 6000,
      });
      if (dResp.status !== 200) return null;
      var dJson = JSON.parse(dResp.body || '{}');
      if (!dJson || !dJson.content) return null;
      var decoded = cloudy.crypto.krcDecode(String(dJson.content));
      return { krc: decoded };
    },
  };
};

exports.createAuth = function (config, onAuthChanged) {
  var notifyAuthChanged = function () {
    if (typeof onAuthChanged === 'function') onAuthChanged();
  };
  var loginBase = (config && config.kugouLoginBase) || LOGIN_ORIGIN;

  function buildWebParams(extra) {
    var mid = ensureDeviceMid();
    var params = {
      appid: APP_ID,
      clientver: '20000',
      clienttime: String(Date.now()),
      mid: mid,
      uuid: mid,
      dfid: '-',
    };
    var keys = Object.keys(extra || {});
    for (var i = 0; i < keys.length; i++) {
      var k = keys[i];
      if (extra[k] !== undefined && extra[k] !== null) {
        params[k] = String(extra[k]);
      }
    }
    params.signature = signatureWeb(params, '');
    return params;
  }

  return {
    getStatus: function () {
      var sess = readKugouSession();
      var has = Boolean(sess && sess.userid && sess.token);
      if (!has) {
        var raw = readKugouCookie();
        has = Boolean(String(raw).trim());
        return {
          loggedIn: has,
          accountName: has ? '酷狗 Cookie 已配置' : '',
          supportsCookie: true,
          supportsQr: true,
        };
      }
      return {
        loggedIn: true,
        accountName: sess.nickname || ('酷狗用户 ' + sess.userid),
        avatarUrl: normalizeCover(sess.avatar || ''),
        supportsCookie: true,
        supportsQr: true,
      };
    },
    startQrLogin: async function () {
      var params = buildWebParams({
        type: '1',
        plat: '4',
        srcappid: SRC_APP_ID,
        qrcode_txt: 'https://h5.kugou.com/apps/loginQRCode/html/index.html?appid=' + APP_ID + '&',
      });
      var resp = await cloudy.http.request({
        url: loginBase + '/v2/qrcode',
        method: 'GET',
        query: params,
        headers: { 'User-Agent': WEB_UA },
        timeoutMs: 8000,
      });
      if (resp.status !== 200) {
        throw { code: 'UPSTREAM_ERROR', message: '获取酷狗登录二维码失败 (' + resp.status + ')' };
      }
      var body = JSON.parse(resp.body || '{}');
      var key = (body && body.data && (body.data.qrcode || body.data.unikey)) || '';
      if (!key) {
        throw { code: 'UPSTREAM_ERROR', message: '酷狗接口未返回登录二维码' };
      }
      return {
        url: 'https://h5.kugou.com/apps/loginQRCode/html/index.html?qrcode=' + encodeURIComponent(String(key)),
        ticket: String(key),
        pollIntervalMs: 1500,
      };
    },
    pollQrLogin: async function (ticket) {
      var key = String(ticket || '').trim();
      if (!key) {
        return { done: true, status: 'expired', message: '二维码会话无效，请重新生成' };
      }
      var params = buildWebParams({
        plat: '4',
        srcappid: SRC_APP_ID,
        qrcode: key,
      });
      var resp = await cloudy.http.request({
        url: loginBase + '/v2/get_userinfo_qrcode',
        method: 'GET',
        query: params,
        headers: { 'User-Agent': WEB_UA },
        timeoutMs: 8000,
      });
      if (resp.status !== 200) {
        return { done: false, status: 'waiting', message: '网络波动，等待重连…' };
      }
      var body = JSON.parse(resp.body || '{}');
      var data = (body && body.data) || {};
      var st = Number(data.status);
      if (st === 0) {
        return { done: true, status: 'expired', message: '二维码已过期，请刷新' };
      }
      if (st === 2) {
        return {
          done: false,
          status: 'scanned',
          accountName: String(data.nickname || ''),
          avatarUrl: normalizeCover(data.pic || ''),
        };
      }
      if (st === 4 && data.userid && data.token) {
        var sess = {
          userid: String(data.userid),
          token: String(data.token),
          nickname: String(data.nickname || ('酷狗用户 ' + data.userid)),
          avatar: normalizeCover(data.pic || ''),
        };
        saveKugouSession(sess);
        notifyAuthChanged();
        return {
          done: true,
          status: 'confirmed',
          accountName: sess.nickname,
          avatarUrl: sess.avatar,
        };
      }
      return { done: false, status: 'waiting' };
    },
    setCookie: function (rawCookie) {
      var cleaned = String(rawCookie || '').trim();
      if (!cleaned) {
        throw { code: 'INVALID_ARGUMENT', message: '酷狗 Cookie 不能为空' };
      }
      cloudy.secrets.set('kugou_cookie', cleaned);
      var kv = parseKugouCookieString(cleaned);
      if (kv.userid && kv.token) {
        cloudy.secrets.set('kugou_session', JSON.stringify({
          userid: kv.userid,
          token: kv.token,
          nickname: kv.nickname || ('酷狗用户 ' + kv.userid),
          avatar: '',
        }));
      }
      notifyAuthChanged();
    },
    logout: function () {
      saveKugouSession(null);
      notifyAuthChanged();
    },
  };
};
