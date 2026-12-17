'use strict';

var kugou = require('./adapters/kugou.js');
var bodian = require('./adapters/bodian.js');
var bilibili = require('./adapters/bilibili.js');

var SOURCE_SPECS = [
  {
    id: 'kugou',
    cfgKey: 'enableKugou',
    mod: kugou,
    desc: {
      id: 'kugou',
      name: '酷狗音乐',
      label: 'KUGOU',
      detail: '搜索 · KRC 逐字歌词 · Hi-Res/无损',
      qualities: ['standard', 'high', 'lossless', 'hires'],
    },
  },
  {
    id: 'bodian',
    cfgKey: 'enableBodian',
    mod: bodian,
    desc: {
      id: 'bodian',
      name: '波点音乐',
      label: 'BODIAN',
      detail: '搜索 · 播放 · 试听标记 · LRC 歌词',
      qualities: ['standard', 'high', 'lossless'],
    },
  },
  {
    id: 'bilibili',
    cfgKey: 'enableBilibili',
    mod: bilibili,
    desc: {
      id: 'bilibili',
      name: '哔哩哔哩音乐',
      label: 'BILIBILI',
      detail: 'B 站音乐 · 视频音轨 · Hi-Res/无损 · CC 字幕',
      qualities: ['standard', 'high', 'lossless', 'hires'],
    },
  },
];

var activeCtx = null;
var commonSubs = [];
var sourceSubs = {};
var authHandlers = {};
var mountedKeys = {};

function disposeSource(id) {
  if (sourceSubs[id]) {
    try { sourceSubs[id].dispose(); } catch (e) {}
    delete sourceSubs[id];
  }
  delete mountedKeys[id];
}

function disposeAll() {
  var ids = Object.keys(sourceSubs);
  for (var i = 0; i < ids.length; i++) {
    disposeSource(ids[i]);
  }
  for (var j = 0; j < commonSubs.length; j++) {
    try { commonSubs[j].dispose(); } catch (e) {}
  }
  commonSubs = [];
  authHandlers = {};
}

function syncSources() {
  var cfg = cloudy.config.all();
  var requireLogin = cfg.requireLoginToEnable === true;
  var quality = String(cfg.preferredQuality || 'lossless');

  for (var i = 0; i < SOURCE_SPECS.length; i++) {
    var spec = SOURCE_SPECS[i];
    var enabled = cfg[spec.cfgKey] !== false;
    var loggedIn = true;
    if (requireLogin) {
      var auth = authHandlers[spec.id];
      try {
        loggedIn = Boolean(auth && typeof auth.getStatus === 'function' && auth.getStatus().loggedIn);
      } catch (e) {
        loggedIn = false;
      }
    }
    if (!enabled || !loggedIn) {
      disposeSource(spec.id);
      continue;
    }
    var mountSig = quality + '|' + String(requireLogin);
    if (sourceSubs[spec.id] && mountedKeys[spec.id] === mountSig) {
      continue;
    }
    disposeSource(spec.id);
    var adapter = spec.mod.createAdapter(cfg);
    var reg = cloudy.sources.register(spec.desc, adapter);
    sourceSubs[spec.id] = reg;
    mountedKeys[spec.id] = mountSig;
    if (activeCtx && activeCtx.subscriptions && reg) {
      activeCtx.subscriptions.push(reg);
    }
  }
}

function mountCommon(ctx) {
  disposeAll();
  var cfg = cloudy.config.all();
  var pushCommon = function (d) {
    if (!d) return;
    commonSubs.push(d);
    if (ctx && ctx.subscriptions) ctx.subscriptions.push(d);
  };

  for (var i = 0; i < SOURCE_SPECS.length; i++) {
    var spec = SOURCE_SPECS[i];
    var auth = spec.mod.createAuth(cfg, function () {
      syncSources();
    });
    authHandlers[spec.id] = auth;
    if (cloudy.auth && cloudy.auth.register) {
      pushCommon(cloudy.auth.register(spec.id, auth));
    }
  }

  if (cloudy.importers && cloudy.importers.register) {
    pushCommon(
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
            var curCfg = cloudy.config.all();
            var biliAdapter = bilibili.createAdapter(curCfg);
            if (!biliAdapter || typeof biliAdapter.resolveLink !== 'function') {
              return { matched: false, tracks: [] };
            }
            return await biliAdapter.resolveLink(rawInput);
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
  mountCommon(ctx);
  syncSources();
  var cfgDisp = cloudy.config.onChange(function () {
    syncSources();
  });
  if (ctx && ctx.subscriptions) {
    ctx.subscriptions.push(cfgDisp);
  }
};

exports.onDisable = function () {
  disposeAll();
  activeCtx = null;
};

exports.onUnload = function () {
  exports.onDisable();
};
