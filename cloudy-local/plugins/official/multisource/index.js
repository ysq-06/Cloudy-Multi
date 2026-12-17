'use strict';

var kugou = require('./adapters/kugou.js');
var bodian = require('./adapters/bodian.js');
var bilibili = require('./adapters/bilibili.js');

var subs = [];
var activeCtx = null;

function createCookieAuth(sourceId, label) {
  var secretKey = sourceId + '_cookie';
  return {
    getStatus: function () {
      var raw = (cloudy.secrets && cloudy.secrets.get(secretKey)) || '';
      var has = Boolean(String(raw).trim());
      return {
        loggedIn: has,
        accountName: has ? label + ' Cookie 已配置' : '',
        supportsCookie: true,
        supportsQr: false,
      };
    },
    setCookie: function (rawCookie) {
      var cleaned = String(rawCookie || '').trim();
      if (!cleaned) {
        throw { code: 'INVALID_ARGUMENT', message: label + ' Cookie 不能为空' };
      }
      cloudy.secrets.set(secretKey, cleaned);
    },
    logout: function () {
      cloudy.secrets.delete(secretKey);
    },
  };
}

function registerAll(ctx) {
  for (var i = 0; i < subs.length; i++) {
    try { subs[i].dispose(); } catch (e) {}
  }
  subs = [];

  var pushSub = function (d) {
    if (!d) return;
    subs.push(d);
    if (ctx && ctx.subscriptions) ctx.subscriptions.push(d);
  };

  var cfg = cloudy.config.all();
  var kgAdapter = null;
  var bdAdapter = null;
  var biliAdapter = null;

  if (cfg.enableKugou !== false) {
    kgAdapter = kugou.createAdapter(cfg);
    pushSub(
      cloudy.sources.register(
        {
          id: 'kugou',
          name: '酷狗音乐',
          label: 'KUGOU',
          detail: '搜索 · KRC 逐字歌词 · Hi-Res/无损',
          qualities: ['standard', 'high', 'lossless', 'hires'],
        },
        kgAdapter
      )
    );
    if (cloudy.auth && cloudy.auth.register) {
      pushSub(cloudy.auth.register('kugou', createCookieAuth('kugou', '酷狗音乐')));
    }
  }

  if (cfg.enableBodian !== false) {
    bdAdapter = bodian.createAdapter(cfg);
    pushSub(
      cloudy.sources.register(
        {
          id: 'bodian',
          name: '波点音乐',
          label: 'BODIAN',
          detail: '搜索 · 播放 · 试听标记 · LRC 歌词',
          qualities: ['standard', 'high', 'lossless'],
        },
        bdAdapter
      )
    );
    if (cloudy.auth && cloudy.auth.register) {
      pushSub(cloudy.auth.register('bodian', createCookieAuth('bodian', '波点音乐')));
    }
  }

  if (cfg.enableBilibili !== false) {
    biliAdapter = bilibili.createAdapter(cfg);
    pushSub(
      cloudy.sources.register(
        {
          id: 'bilibili',
          name: '哔哩哔哩音乐',
          label: 'BILIBILI',
          detail: 'B 站音乐 · 视频音轨 · Hi-Res/无损 · CC 字幕',
          qualities: ['standard', 'high', 'lossless', 'hires'],
        },
        biliAdapter
      )
    );
    if (cloudy.auth && cloudy.auth.register) {
      pushSub(cloudy.auth.register('bilibili', createCookieAuth('bilibili', '哔哩哔哩')));
    }
  }

  if (cloudy.importers && cloudy.importers.register) {
    pushSub(
      cloudy.importers.register(
        {
          id: 'multisource-link',
          name: 'B站视频与扩展音源链接导入',
        },
        {
          canHandle: function (rawInput) {
            var s = String(rawInput || '');
            return /(?:bilibili\.com\/video\/|b23\.tv\/|BV[0-9A-Za-z]{8,})/i.test(s);
          },
          resolve: async function (rawInput) {
            var activeBili = biliAdapter || bilibili.createAdapter(cfg);
            if (!activeBili || typeof activeBili.resolveLink !== 'function') {
              return { matched: false, tracks: [] };
            }
            return await activeBili.resolveLink(rawInput);
          },
        }
      )
    );
  }
}

exports.onLoad = function () {
  cloudy.log.info('Official Multi-Source plugin loaded (API v' + cloudy.apiVersion + ')');
};

exports.onEnable = function (ctx) {
  activeCtx = ctx;
  registerAll(ctx);
  var cfgDisp = cloudy.config.onChange(function () {
    registerAll(activeCtx);
  });
  if (ctx && ctx.subscriptions) {
    ctx.subscriptions.push(cfgDisp);
  }
};

exports.onDisable = function () {
  for (var i = 0; i < subs.length; i++) {
    try { subs[i].dispose(); } catch (e) {}
  }
  subs = [];
  activeCtx = null;
};

exports.onUnload = function () {
  exports.onDisable();
};
