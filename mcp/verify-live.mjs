import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { readFile } from "node:fs/promises";
import { createInterface } from "node:readline";
import { setTimeout as wait } from "node:timers/promises";

// Runs the installed server on this worktree, with an isolated, signed-out
// Cloudy: node verify-live.mjs [path to cloudy-dev-mcp.exe]
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
const root = dirname(dirname(fileURLToPath(import.meta.url)));
const command = process.argv[2] ?? join(process.env.LOCALAPPDATA, "cloudy-dev-mcp", "cloudy-dev-mcp.exe");
const args = ["-root", root, "-go", process.env.CLOUDY_GO ?? "go", "-gowork", process.env.CLOUDY_GOWORK ?? "auto", "serve"];
const child = spawn(command, args, { stdio: ["pipe", "pipe", "inherit"] });
const lines = createInterface({ input: child.stdout })[Symbol.asyncIterator]();
const timeout = setTimeout(() => child.kill(), 600_000);
let sequence = 0;

function send(message) {
  child.stdin.write(JSON.stringify({ jsonrpc: "2.0", ...message }) + "\n");
}

async function call(method, params) {
  const id = ++sequence;
  send({ id, method, params });
  for (;;) {
    const line = await lines.next();
    assert.ok(!line.done, "MCP closed while awaiting " + method);
    const reply = JSON.parse(line.value);
    if (reply.id !== id) continue;
    assert.ok(!reply.error, JSON.stringify(reply.error));
    return reply.result;
  }
}

async function tool(name, args = {}) {
  const response = await call("tools/call", { name, arguments: args });
  assert.ok(!response.isError, name + " " + response.content?.[0]?.text);
  return response.structuredContent;
}

async function until(read, predicate, explanation, maxMs = 8000) {
  const deadline = Date.now() + maxMs;
  let result;
  do {
    result = await read();
    if (predicate(result)) return result;
    await wait(150);
  } while (Date.now() < deadline);
  assert.fail(explanation + ": " + JSON.stringify(result).slice(0, 3000));
}

const app = (action, args = {}) => tool("app_action", { action, ...args });
const input = (action, args = {}) => tool("ui_input", { action, ...args });
const state = () => tool("app_state");
const readNodes = (query = "") => tool("ui_inspect", { query, limit: 180 });

try {
  const init = await call("initialize", {
    protocolVersion: "2025-11-25", capabilities: {}, clientInfo: { name: "cloudy-live-test", version: "1" }
  });
  assert.equal(init.serverInfo.version, "0.3.0");
  send({ method: "notifications/initialized" });
  const { tools } = await call("tools/list", {});
  assert.deepEqual(tools.map(({ name }) => name).sort(), [
    "app_action", "app_session", "app_state", "capture_scene", "run_checks",
    "ui_capture", "ui_input", "ui_inspect", "workspace_info"
  ]);

  const session = await tool("app_session", { action: "start", profile: "isolated" });
  assert.ok(session.connected && session.app.isolated && session.app.pid);
  console.log("Isolated Cloudy process:", session.app.pid, session.app.version, session.directory);
  const first = await state();
  assert.equal(first.signed_in, false);
  // Silent and out of sight unless asked: hidden in the tray, muted.
  assert.ok(first.windows.some(w => w.name === "main" && !w.visible), "isolated Cloudy should start hidden");
  assert.equal(first.volume, 0);
  const bad = await call("tools/call", { name: "ui_input", arguments: { action: "click", point: { x: -5, y: 0 } } });
  assert.ok(bad.isError);
  const gear = r => r.nodes.find(n => n.label === "设置" && n.role === "button" && !n.offscreen);
  const home = await until(() => readNodes("设置"), gear, "settings button was not visible");
  await input("click", { element: gear(home).id });
  const settings = await until(state, s => s.settings, "pointer click did not open Settings");
  assert.equal(settings.page, "home");
  const field = r => r.nodes.find(n => n.role === "text_field" && n.label === "搜索设置" && !n.offscreen);
  const before = await until(() => readNodes("搜索设置"), field, "settings search field did not appear");
  await input("click", { element: field(before).id });
  await input("type", { text: "高刷新率" });
  await until(() => readNodes("搜索设置"), r => field(r)?.value === "高刷新率", "Unicode input did not reach Settings search");
  await input("key", { key: "a", mods: ["ctrl"] });
  await input("key", { key: "Backspace" });
  await until(() => readNodes("搜索设置"), r => field(r) && !field(r).value, "keyboard did not clear settings search");
  console.log("Live control tree, element click, Unicode text and keyboard verified");

  const appearance = r => r.nodes.find(n => n.label === "设置分类：外观" && !n.offscreen);
  const categories = await until(() => readNodes("设置分类：外观"), appearance, "appearance category not found");
  await input("activate", { element: appearance(categories).id });
  const scroller = r => r.nodes.find(n => n.role === "scroll" && n.label === "外观设置项" && !n.offscreen);
  const tree = await until(readNodes, scroller, "no visible large Settings scroll area");
  const scroll = scroller(tree);
  const [x, y, w, h] = scroll.bounds;
  const visibleInside = nodes => nodes.filter(n => !n.offscreen && n.label && n.bounds[0] >= x &&
    n.bounds[0] < x+w && n.bounds[1] > y+15 && n.bounds[1] < y+h-15);
  const beforeScroll = new Map(visibleInside(tree.nodes).map(n => [n.id, n.bounds[1]]));
  await input("scroll", { point: { x: x+w*0.55, y: y+h*0.55 }, dy: 650 });
  await until(readNodes, r => {
    const visible = visibleInside(r.nodes);
    return visible.some(n => beforeScroll.has(n.id) && Math.abs(beforeScroll.get(n.id)-n.bounds[1]) > 25) ||
      [...beforeScroll.keys()].some(id => !visible.some(n => n.id === id));
  }, "scrolling did not move Settings content");
  console.log("Settings scroll verified");

  await app("navigate", { page: "downloads" });
  assert.equal((await state()).page, "downloads");
  await app("play_sample");
  const playing = await until(state, s => s.ready && s.playing && s.position_ms > 150, "sample audio did not start");
  assert.equal(playing.queue_count, 2);
  assert.equal(playing.track.local, true);
  await app("open_now_playing");
  await until(state, s => s.now_playing, "Now Playing did not open");
  await app("pause");
  await until(state, s => s.ready && !s.playing, "player did not pause");
  await app("seek", { position_ms: 10000 });
  await until(state, s => Math.abs(s.position_ms-10000) < 900 && !s.playing, "paused seek did not land");
  const progress = r => r.nodes.find(n => n.label === "播放进度" && n.role === "slider" && !n.offscreen);
  // Now Playing calms after the pointer stands still for 3 s: its controls
  // fold away and the first press only wakes it (np_calm.go). Move over it
  // as a hand would, then wait for the bar to hold still before aiming.
  const awake = async () => {
    await input("move", { point: { x: 300, y: 300 } });
    await input("move", { point: { x: 320, y: 320 } });
    let lastBounds = "";
    return until(async () => ({ s: await state(), r: await readNodes("播放进度") }), ({ s, r }) => {
      // The player bar's own progress bar goes as Now Playing grows open.
      const bars = r.nodes.filter(n => n.label === "播放进度" && n.role === "slider" && !n.offscreen);
      const bounds = bars.length === 1 ? JSON.stringify(bars[0].bounds) : "";
      const settled = !s.now_playing_calm && bounds && bounds === lastBounds;
      lastBounds = bounds;
      return settled;
    }, "Now Playing did not wake with a still progress bar");
  };
  const nowPlaying = (await awake()).r;
  const [barX, barY, barW, barH] = progress(nowPlaying).bounds;
  await input("drag", { path: [0.23, 0.35, 0.5, 0.65].map(r => ({ x: barX+barW*r, y: barY+barH/2 })) });
  await until(state, s => s.position_ms > 24000 && s.position_ms < 34000, "drag did not seek on the live progress bar");
  await app("set_volume", { volume: 0.04 });
  assert.equal((await state()).volume, 0.04);
  await app("set_volume", { volume: 0 });
  await app("open_queue");
  assert.equal((await state()).queue_open, true);
  const nextSong = r => r.nodes.find(n => n.role === "button" && n.label === playing.queue[1].name && !n.offscreen);
  const queueView = await until(() => readNodes(playing.queue[1].name), nextSong, "second song was not visible");
  await input("right_click", { element: nextSong(queueView).id });
  const menuItem = r => r.nodes.some(n => n.label === "复制文件路径" && !n.offscreen);
  await until(() => readNodes("复制文件路径"), menuItem, "queue right click did not open the context menu");
  await input("key", { key: "Escape" });
  await until(() => readNodes("复制文件路径"), r => !menuItem(r), "Escape did not close the context menu");
  console.log("Live playback, pause, direct seek, pointer drag, volume and queue right-click verified");

  const screenshot = await call("tools/call", { name: "ui_capture", arguments: { preview: true } });
  assert.ok(!screenshot.isError, screenshot.content?.[0]?.text);
  const { path, width, height } = screenshot.structuredContent;
  assert.ok(width >= 880 && height >= 580);
  assert.ok(screenshot.content.some(c => c.type === "image" && c.mimeType === "image/png"));
  assert.equal((await readFile(path)).subarray(0, 8).toString("hex"), "89504e470d0a1a0a");
  console.log("Live PNG:", width, height, path);
  await app("next");
  await until(state, s => s.ready && s.track?.id !== playing.track.id, "next did not switch to another track");
  await app("previous");
  await until(state, s => s.ready && s.track?.id === playing.track.id, "previous did not return to first track");
  await app("play_queue_item", { index: 1 });
  await until(state, s => s.ready && s.track?.id === playing.queue[1].id, "queue index did not select second track");
  await app("pause");
  await app("set_desktop_lyrics", { enabled: true });
  const inWindow = (name, visible = true) => s => s.windows.some(w => w.name === name && w.visible === visible);
  await until(state, inWindow("lyrics"), "desktop lyrics window did not open");
  const lyricWindow = await tool("ui_capture", { window: "lyrics" });
  assert.ok(lyricWindow.width > 100 && lyricWindow.height > 40);
  await app("set_desktop_lyrics", { enabled: false });
  await until(state, s => !inWindow("lyrics")(s), "desktop lyrics window did not close");
  await app("close_now_playing");
  await app("open_mini");
  await until(state, s => inWindow("mini")(s) && inWindow("main", false)(s), "mini window did not replace the main window");
  const mini = await tool("ui_inspect", { window: "mini", limit: 80 });
  assert.ok(mini.nodes.length > 0);
  await app("close_mini");
  await until(state, s => inWindow("main")(s) && !inWindow("mini")(s), "main window did not return from Mini mode");
  console.log("Mini and desktop lyrics windows verified");

  // Out of sight: hidden to the tray, then minimized, the window still
  // reads, takes input and draws.
  for (const how of ["hide", "minimize"]) {
    await app(how);
    await until(state, s => s.windows.some(w => w.name === "main" && (how === "hide" ? !w.visible : w.minimized)), how + " did not take");
    const gearOut = await until(() => readNodes("设置"), gear, "settings button not readable while " + how);
    await input("click", { element: gear(gearOut).id });
    await until(state, s => s.settings, "click did not open Settings while " + how);
    const shot = await tool("ui_capture", {});
    assert.ok(shot.width >= 880 && shot.height >= 580, how + " capture is " + shot.width + "x" + shot.height);
    await app("close_settings");
    await app("restore");
    await until(state, s => s.windows.some(w => w.name === "main" && w.visible && !w.minimized), "restore after " + how);
    console.log("Background (" + how + "): inspect, click and capture verified", shot.path);
  }
  assert.equal((await tool("app_session", { action: "stop" })).connected, false);
  assert.equal((await tool("app_session", { action: "status" })).connected, false);
  console.log("Next, previous, queue selection, and process shutdown verified");
} finally {
  clearTimeout(timeout);
  child.stdin.end();
}
