const AURORA_SHADER = `package main

var Time float
var Bass float
var Deep vec4
var Fog vec4

func Fragment(dst vec4, pos vec2) vec4 {
	size := rectSize()
	uv := pos / size
	t := Time * 0.45
	wave1 := sin(uv.x*4.2 + t*1.1 + sin(uv.y*2.4 - t*0.6))
	wave2 := cos(uv.x*2.8 - t*0.85 + uv.y*3.1)
	band := exp(-pow((uv.y - 0.42 - 0.12*wave1) * 3.8, 2.0))
	ribbon := exp(-pow((uv.y - 0.62 - 0.10*wave2) * 4.5, 2.0))
	glow := clamp(band*(0.65+0.35*Bass) + ribbon*0.55, 0.0, 1.0)
	base := mix(Deep.rgb*0.7, vec3(0.05, 0.08, 0.14), 0.45)
	c1 := vec3(0.14, 0.72, 0.62)
	c2 := mix(Fog.rgb, vec3(0.38, 0.45, 0.95), 0.55)
	col := base + c1*band*(0.45+0.25*Bass) + c2*ribbon*0.42
	col = mix(col, Fog.rgb, glow*0.18)
	return vec4(clamp(col, 0.0, 1.0), 1.0)
}
`;

let activeHandle = null;

function applyBackdrop() {
  if (activeHandle && typeof activeHandle.dispose === "function") {
    activeHandle.dispose();
    activeHandle = null;
  }
  const targetCfg = String(cloudy.config.get("target") || "nowplaying");
  const targets =
    targetCfg === "both" ? ["home", "nowplaying"] :
    targetCfg === "home" ? ["home"] :
    ["nowplaying"];
  const rawOpacity = Number(cloudy.config.get("opacity"));
  const rawDim = Number(cloudy.config.get("dim"));
  const opacity = Number.isFinite(rawOpacity) ? Math.min(1, Math.max(0.05, rawOpacity)) : 0.9;
  const dim = Number.isFinite(rawDim) ? Math.min(0.9, Math.max(0, rawDim)) : 0.18;

  activeHandle = cloudy.ui.setBackdrop({
    id: "aurora",
    targets,
    kind: "shader",
    shaderSource: AURORA_SHADER,
    opacity,
    dim,
    pauseWhenAudioPaused: true,
  });
}

function enablePlugin(ctx) {
  if (!cloudy.capabilities.has("ui:backdrop")) {
    return;
  }
  applyBackdrop();
  if (cloudy.config && typeof cloudy.config.onChange === "function") {
    const sub = cloudy.config.onChange(function () {
      applyBackdrop();
    });
    if (ctx && ctx.subscriptions && typeof ctx.subscriptions.push === "function") {
      ctx.subscriptions.push(sub);
    }
  }
}

function disablePlugin() {
  if (activeHandle && typeof activeHandle.dispose === "function") {
    activeHandle.dispose();
    activeHandle = null;
  }
}

exports.onEnable = enablePlugin;
exports.onDisable = disablePlugin;
exports.activate = enablePlugin;
exports.deactivate = disablePlugin;
