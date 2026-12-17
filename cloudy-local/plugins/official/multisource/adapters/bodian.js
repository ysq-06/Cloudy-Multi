'use strict';

var matcher = require('../lib/matcher.js');

var API_ORIGIN = 'https://bd-api.kuwo.cn/api/';
var LYRIC_ORIGIN = 'https://mlyric.kuwo.cn/mobi.s';
var QR_CONTENT_PREFIX = 'https://bodian-oia.kuwo.cn/bodian/download.html?pageName=login_pc&pt=3';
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

function readBodianSession() {
  try {
    if (!cloudy.secrets) return { uid: '', token: '' };
    var raw = cloudy.secrets.get('bodian_session');
    if (raw) {
      var s = JSON.parse(raw);
      if (s && s.uid && s.token) return s;
    }
    var ck = cloudy.secrets.get('bodian_cookie') || '';
    if (ck) {
      var mUid = ck.match(/(?:^|;\s*)bodian_uid=([^;]+)/);
      var mTok = ck.match(/(?:^|;\s*)bodian_token=([^;]+)/);
      if (mUid && mTok) {
        return { uid: mUid[1].trim(), token: mTok[1].trim(), nickname: '波点用户 ' + mUid[1].trim(), avatar: '' };
      }
    }
  } catch (e) {}
  return { uid: '', token: '' };
}

function saveBodianSession(sess) {
  if (!cloudy.secrets) return;
  if (!sess || !sess.uid || !sess.token) {
    cloudy.secrets.delete('bodian_session');
    cloudy.secrets.delete('bodian_cookie');
    return;
  }
  cloudy.secrets.set('bodian_session', JSON.stringify(sess));
  cloudy.secrets.set('bodian_cookie', 'bodian_uid=' + sess.uid + '; bodian_token=' + sess.token);
}

function signQuery(apiPath, paramsObj, bodyText) {
  var sp = new URLSearchParams(paramsObj);
  var qStr = sp.toString();
  var chars = [];
  for (var i = 0; i < qStr.length; i++) {
    var ch = qStr.charAt(i);
    if (/[a-z0-9]/i.test(ch)) chars.push(ch);
  }
  chars.sort();
  var bodyDigest = bodyText ? cloudy.crypto.md5(bodyText + SIGN_SEED) : '';
  var seed = SIGN_SEED + chars.join('') + bodyDigest;
  var signedPath = '/api/' + String(apiPath || '').replace(/^\/+/, '');
  return cloudy.crypto.md5(seed + signedPath);
}

function bodianHeaders(devid, nativeMode, sess) {
  var s = sess || readBodianSession();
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
      uid: s.uid || '',
      token: s.token || '',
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
  var h = {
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
  if (s.uid && s.token) {
    h.uid = String(s.uid);
    h.token = String(s.token);
  }
  return h;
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

function createBodianTransport(config) {
  var apiOrigin = (config && config.bodianApiOrigin) || API_ORIGIN;

  return async function apiRequest(path, query, options) {
    var devid = ensureDeviceID();
    var sess = readBodianSession();
    var params = Object.assign({
      uid: sess.uid && sess.token ? String(sess.uid) : '-1',
      token: sess.uid && sess.token ? String(sess.token) : '',
    }, query || {});
    var bodyText = '';
    if (options && options.body !== undefined) {
      bodyText = JSON.stringify(options.body);
    }
    if (options && options.signed) {
      params.timestamp = String(Date.now());
      params.sign = signQuery(path, params, bodyText);
    }
    var headers = bodianHeaders(devid, options && options.native, sess);
    var cookie = readBodianCookie();
    if (cookie) headers.Cookie = cookie;
    var method = (options && options.method) || (bodyText ? 'POST' : 'GET');
    if (bodyText) {
      headers['Content-Type'] = 'application/json';
    }
    var resp = await cloudy.http.request({
      url: apiOrigin + String(path || '').replace(/^\/+/, ''),
      method: method,
      query: params,
      headers: headers,
      body: bodyText || undefined,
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
  };
}

exports.createAdapter = function (config) {
  var lyricOrigin = (config && config.bodianLyricOrigin) || LYRIC_ORIGIN;
  var apiGet = createBodianTransport(config);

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

exports.createAuth = function (config, onAuthChanged) {
  var apiRequest = createBodianTransport(config);
  var notifyAuthChanged = function () {
    if (typeof onAuthChanged === 'function') onAuthChanged();
  };

  return {
    getStatus: function () {
      var sess = readBodianSession();
      if (sess.uid && sess.token) {
        return {
          loggedIn: true,
          accountName: sess.nickname || ('波点用户 ' + sess.uid),
          avatarUrl: sess.avatar || '',
          supportsCookie: true,
          supportsQr: true,
        };
      }
      var raw = readBodianCookie();
      var has = Boolean(String(raw).trim());
      return {
        loggedIn: has,
        accountName: has ? '波点 Cookie 已配置' : '',
        supportsCookie: true,
        supportsQr: true,
      };
    },
    startQrLogin: async function () {
      var data = await apiRequest('ucenter/login/qrCode', {});
      var qrCode = String((data && data.qrCode) || '').trim();
      if (!qrCode) {
        throw { code: 'UPSTREAM_ERROR', message: '波点音乐没有返回登录二维码' };
      }
      return {
        url: QR_CONTENT_PREFIX + '&id=' + encodeURIComponent(qrCode),
        ticket: qrCode,
        pollIntervalMs: 1500,
      };
    },
    pollQrLogin: async function (ticket) {
      var qrCode = String(ticket || '').trim();
      if (!qrCode) {
        return { done: true, status: 'expired', message: '登录二维码已失效，请重新生成' };
      }
      var data = await apiRequest('ucenter/login/qrCodeStatus', { qrCode: qrCode });
      var status = Number(data && data.status);
      if (status === 2) {
        return { done: true, status: 'expired', message: '二维码已失效，请刷新' };
      }
      if (status === 3) {
        var loginData = await apiRequest('ucenter/users/login', {}, {
          method: 'POST',
          body: { authType: 10, qrCode: qrCode },
        });
        var user = (loginData && loginData.userInfo) || {};
        var uid = String((loginData && loginData.id) || user.id || '');
        var token = String((loginData && loginData.token) || '');
        if (!uid || !token) {
          throw { code: 'UPSTREAM_ERROR', message: '波点音乐登录失败，未返回会话凭据' };
        }
        var sess = {
          uid: uid,
          token: token,
          nickname: String(user.nickname || user.name || ('波点用户 ' + uid)),
          avatar: normalizeCover(user.headImg || user.avatar || ''),
        };
        saveBodianSession(sess);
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
        throw { code: 'INVALID_ARGUMENT', message: '波点 Cookie 不能为空' };
      }
      cloudy.secrets.set('bodian_cookie', cleaned);
      var mUid = cleaned.match(/(?:^|;\s*)bodian_uid=([^;]+)/);
      var mTok = cleaned.match(/(?:^|;\s*)bodian_token=([^;]+)/);
      if (mUid && mTok) {
        saveBodianSession({
          uid: mUid[1].trim(),
          token: mTok[1].trim(),
          nickname: '波点用户 ' + mUid[1].trim(),
          avatar: '',
        });
      }
      notifyAuthChanged();
    },
    logout: function () {
      saveBodianSession(null);
      notifyAuthChanged();
    },
  };
};
