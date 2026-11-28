// Builds the cloudy-dev MCP server, installs it where Claude Code and Codex
// run it, and checks it against an isolated, signed-out Cloudy.
//
//   node mcp/install.mjs [--no-verify]
//
// Needed only when mcp/ itself changes: Cloudy's commands and pages reach
// the server from the app (hello), so an app change alone needs none of
// this. CLOUDY_GO names the go binary (default: go on PATH); CLOUDY_GOWORK
// the workspace the isolated Cloudy is built with (default: auto).
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, renameSync, rmSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const go = process.env.CLOUDY_GO ?? "go";
const dir = join(process.env.LOCALAPPDATA, "cloudy-dev-mcp");
const exe = join(dir, "cloudy-dev-mcp.exe");
const fresh = join(dir, "cloudy-dev-mcp.new.exe");
const old = join(dir, "cloudy-dev-mcp.old.exe");

function run(cmd, args, opts = {}) {
  const r = spawnSync(cmd, args, { stdio: "inherit", ...opts });
  if (r.status !== 0) {
    console.error(cmd, args.join(" "), "failed");
    process.exit(r.status ?? 1);
  }
}

mkdirSync(dir, { recursive: true });
run(go, ["build", "-trimpath", "-o", fresh, "."], { cwd: here, env: { ...process.env, GOWORK: "off" } });
// A running server keeps its exe open: Windows lets it be renamed, not
// replaced. The servers already running go on with the old one until their
// client restarts them.
try { rmSync(old, { force: true }); } catch { /* still running: keep it */ }
if (existsSync(exe)) {
  try {
    renameSync(exe, old);
  } catch {
    renameSync(exe, join(dir, `cloudy-dev-mcp.old-${Date.now()}.exe`));
  }
}
renameSync(fresh, exe);
console.log("Installed", exe);

if (!process.argv.includes("--no-verify")) {
  run(process.execPath, [join(here, "verify-live.mjs"), exe]);
}
console.log("Restart the cloudy-dev MCP in Claude Code (/mcp) and Codex for them to use the new server.");
