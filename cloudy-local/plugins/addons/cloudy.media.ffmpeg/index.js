function enable(ctx) {
  ctx.subscriptions.push(
    cloudy.ui.registerCommand(
      { id: 'status', title: 'FFmpeg · 查看组件说明' },
      () => {
        cloudy.ui.toast(
          'FFmpeg 精简解码组件已启用：宿主会优先调用本插件 bin/ffmpeg.exe 解码背景视频（停用后自动回退到系统 PATH 或 Windows 原生解码）。'
        );
      }
    )
  );
}

exports.activate = exports.onEnable = enable;
exports.deactivate = exports.onDisable = function () {};
