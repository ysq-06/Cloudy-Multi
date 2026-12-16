'use strict';

var kugou = require('./adapters/kugou.js');
var bodian = require('./adapters/bodian.js');
var bilibili = require('./adapters/bilibili.js');

var subs = [];
var activeCtx = null;

function registerAll(ctx) {
  // Clear prior subscriptions cleanly if config toggles changed while enabled.
  for (var i = 0; i < subs.length; i++) {
    try { subs[i].dispose(); } catch (e) {}
  }
  subs = [];

  var cfg = cloudy.config.all();
  if (cfg.enableKugou !== false) {
    var dKg = cloudy.sources.register(
      {
        id: 'kugou',
        name: '酷狗音乐',
        label: 'KUGOU',
        detail: '标准版 · 搜索 · KRC 逐字歌词 · 播放',
        qualities: ['standard', 'high', 'lossless'],
      },
      kugou.createAdapter(cfg)
    );
    subs.push(dKg);
    if (ctx && ctx.subscriptions) ctx.subscriptions.push(dKg);
  }

  if (cfg.enableBodian !== false) {
    var dBd = cloudy.sources.register(
      {
        id: 'bodian',
        name: '波点音乐',
        label: 'BODIAN',
        detail: '搜索 · 播放 · 歌词 · 试听回退',
        qualities: ['standard', 'high', 'lossless'],
      },
      bodian.createAdapter(cfg)
    );
    subs.push(dBd);
    if (ctx && ctx.subscriptions) ctx.subscriptions.push(dBd);
  }

  if (cfg.enableBilibili !== false) {
    var dBili = cloudy.sources.register(
      {
        id: 'bilibili',
        name: '哔哩哔哩音乐',
        label: 'BILIBILI',
        detail: 'B 站音乐 · 视频音轨 · 无损 / CC 字幕',
        qualities: ['standard', 'high', 'lossless'],
      },
      bilibili.createAdapter(cfg)
    );
    subs.push(dBili);
    if (ctx && ctx.subscriptions) ctx.subscriptions.push(dBili);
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
