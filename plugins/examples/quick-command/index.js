'use strict';

exports.onEnable = function (ctx) {
  if (!cloudy.capabilities.has('ui:commands')) {
    cloudy.log.warn('当前宿主环境暂不支持 ui:commands');
    return;
  }

  ctx.subscriptions.push(
    cloudy.ui.registerCommand(
      {
        id: 'recent-summary',
        title: '统计最近播放曲目',
        description: '读取最近听过的曲目数并提示当前播放模式',
      },
      function () {
        var recent = cloudy.capabilities.has('library:read')
          ? cloudy.library.getRecentTracks(20)
          : [];
        var mode = cloudy.capabilities.has('player:read')
          ? cloudy.player.getPlayMode()
          : 'order';
        var msg = '最近播放 ' + recent.length + ' 首（模式：' + mode + '）';
        if (cloudy.capabilities.has('ui:notify')) {
          cloudy.ui.toast(msg);
        }
        return msg;
      }
    ),
    cloudy.ui.registerTrackAction(
      {
        id: 'inspect-source',
        label: '查看曲目来源（示例）',
      },
      function (track) {
        var src = track && track.source ? track.source : 'unknown';
        var liked = cloudy.capabilities.has('library:read')
          ? cloudy.library.isLiked(track.idStr || track.id)
          : false;
        if (cloudy.capabilities.has('ui:notify')) {
          cloudy.ui.toast(track.name + ' · 来源：' + src + (liked ? ' · 已喜欢' : ''));
        }
      }
    )
  );
};

exports.onDisable = function () {
  // Registered commands and track actions in ctx.subscriptions are cleaned automatically.
};
