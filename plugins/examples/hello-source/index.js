'use strict';

exports.onLoad = function () {
  cloudy.storage.set('loadedCount', (cloudy.storage.get('loadedCount') || 0) + 1);
};

exports.onEnable = function (ctx) {
  var disp = cloudy.sources.register(
    {
      id: 'hello',
      name: '示例音源',
      label: 'HELLO',
      qualities: ['standard'],
    },
    {
      search: function (query, kind, limit) {
        if (kind !== 'song' || !query) return [];
        return [
          {
            id: 'demo-1',
            name: query + ' (Demo Track)',
            artists: ['Example Artist'],
            album: 'SDK Sample',
            durationMs: 180000,
          },
        ].slice(0, limit);
      },
      getStream: function () {
        throw { code: 'NOT_SUPPORTED', message: '示例音源仅供演示，无实际音频流' };
      },
      getLyrics: function () {
        return { lrc: '[00:00.00]Hello from Cloudy Plugin SDK' };
      },
    }
  );
  ctx.subscriptions.push(disp);
};

exports.onDisable = function () {
  // All registered Disposables in ctx.subscriptions are cleaned automatically.
};
