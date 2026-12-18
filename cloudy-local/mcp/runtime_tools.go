package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func addRuntimeTools(server *mcp.Server, r *liveRuntime) {
	type object = map[string]any
	mcp.AddTool(server, &mcp.Tool{Name: "app_session", Description: "Connect to Cloudy. start connects to your own Cloudy, with its existing accounts, launching it if it is not running (installed, or built from the worktree; hidden in the tray with background), or with profile isolated runs a fresh signed-out copy built from the worktree, hidden in the tray and muted unless visible or audible is set. Other tools connect to your Cloudy by themselves when no session was started. stop disconnects (and quits an isolated copy); status refreshes the automation protocol, app.sources, actions and pages."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in sessionInput) (*mcp.CallToolResult, object, error) {
			report, err := r.session(ctx, in)
			return nil, report, err
		})
	mcp.AddTool(server, &mcp.Tool{Name: "app_state", Description: "Read the running Cloudy's actual page, windows, Now Playing, current track, queue, playback position and status."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			return runtimeState(ctx, r, runtimeCommand("state"))
		})
	mcp.AddTool(server, &mcp.Tool{Name: "app_action", Description: "Run one of the connected Cloudy’s own commands. Which there are, with what each takes and does outside the window (sound, windows on the desktop, recording, the user’s listening history), comes from Cloudy itself: app_session(status) lists them as app.actions, and an unknown one is refused with the list. Use an allowed source from the action’s sources or a source listing the page. Copy source and id as strings unchanged. Commands can also change accounts or write the clipboard; what they take beyond the fields below goes in args. play_sample, of this server, plays a short generated tone (sound). show and restore show a window without focus unless focus is true. Returns live app state. After playing or seeking, poll app_state for the asynchronous result."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in appAction) (*mcp.CallToolResult, any, error) {
			switch in.Action {
			case "", "hello", "state", "shutdown", "quit", "ui", "capture":
				return nil, nil, errors.New("use a documented app_action")
			}
			return runtimeState(ctx, r, runtimeRequest{appAction: in})
		})
	mcp.AddTool(server, &mcp.Tool{Name: "ui_inspect", Description: "Read Cloudy's live accessibility controls and their DIPs, IDs and supported actions. The index and parent refer to the full unfiltered tree. Page through results with next_offset."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in struct {
			Window string `json:"window,omitempty" jsonschema:"main (default), mini, or lyrics"`
			Query  string `json:"query,omitempty" jsonschema:"Optional substring filter over role, label, value and description"`
			Offset int    `json:"offset,omitempty" jsonschema:"Zero-based offset in the filtered result"`
			Limit  int    `json:"limit,omitempty" jsonschema:"Up to 180 controls; default 80"`
		}) (*mcp.CallToolResult, object, error) {
			if in.Offset < 0 || in.Limit < 0 || in.Limit > 180 {
				return nil, nil, errors.New("use a nonnegative offset and a limit from 1 to 180")
			}
			if in.Limit == 0 {
				in.Limit = 80
			}
			ask := runtimeCommand("ui")
			ask.Window, ask.UI = in.Window, &uiInput{Action: "inspect"}
			reply, err := r.invoke(ctx, ask)
			if err != nil {
				return nil, nil, err
			}
			out, err := decodeObject(reply.UI)
			if err != nil {
				return nil, nil, err
			}
			nodes, _ := out["nodes"].([]any)
			matches := make([]object, 0, len(nodes))
			query := strings.ToLower(strings.TrimSpace(in.Query))
			for i, raw := range nodes {
				node, ok := raw.(object)
				if !ok {
					continue
				}
				searchable := ""
				for _, field := range []string{"role", "label", "value", "description"} {
					value, _ := node[field].(string)
					searchable += " " + value
				}
				if strings.Contains(strings.ToLower(searchable), query) {
					node["index"] = i
					matches = append(matches, node)
				}
			}
			start := min(in.Offset, len(matches))
			end := min(start+in.Limit, len(matches))
			out["nodes"], out["total"], out["matched"] = matches[start:end], len(nodes), len(matches)
			if end < len(matches) {
				out["next_offset"] = end
			}
			return nil, out, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "ui_input", Description: "Send pointer, keyboard, text, or accessibility actions to a Cloudy window, as the mouse and keyboard would, without moving yours; it works while the window is hidden or minimized. Controls do what they do for a person: play buttons make sound, 复制 menu items write the clipboard, 打开文件夹 opens Explorer, and on your own Cloudy likes, playlists, comments and messages change the account. tap, long_press and swipe are a finger on a touchscreen, through the window's touch gesture: a swipe scrolls what is under it, but drags a slider or a title bar as the mouse does; a tap clicks and a long press right-clicks. Use ui_inspect to get element IDs and points."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in uiInput) (*mcp.CallToolResult, any, error) {
			if in.Action == "inspect" {
				return nil, nil, errors.New("use ui_inspect")
			}
			ask := runtimeCommand("ui")
			ask.Window, ask.UI = in.Window, &in
			return runtimeState(ctx, r, ask)
		})
	mcp.AddTool(server, &mcp.Tool{Name: "ui_capture", Description: "Capture a Cloudy window's content as PNG at its current size, hidden or minimized too. Returns the saved path and optionally an inline image."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in struct {
			Window  string `json:"window,omitempty" jsonschema:"main (default), mini, or lyrics"`
			Preview bool   `json:"preview,omitempty" jsonschema:"Include the PNG inline when it fits in 1 MiB"`
		}) (*mcp.CallToolResult, object, error) {
			ask := runtimeCommand("capture")
			ask.Window = in.Window
			reply, err := r.invoke(ctx, ask)
			if err != nil {
				return nil, nil, err
			}
			size, err := png.DecodeConfig(bytes.NewReader(reply.PNG))
			if err != nil {
				return nil, nil, err
			}
			dir := filepath.Join(r.cfg.state, "captures")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, nil, err
			}
			file, err := os.CreateTemp(dir, "window-*.png")
			if err != nil {
				return nil, nil, err
			}
			_, writeErr := file.Write(reply.PNG)
			if err := errors.Join(writeErr, file.Close()); err != nil {
				return nil, nil, err
			}
			out := object{"path": file.Name(), "width": size.Width, "height": size.Height}
			if !in.Preview {
				return nil, out, nil
			}
			if len(reply.PNG) > 1024*1024 {
				out["preview_skipped"] = "image exceeds 1 MiB"
				return nil, out, nil
			}
			summary, err := json.Marshal(out)
			if err != nil {
				return nil, nil, err
			}
			content := []mcp.Content{
				&mcp.TextContent{Text: string(summary)},
				&mcp.ImageContent{MIMEType: "image/png", Data: reply.PNG},
			}
			return &mcp.CallToolResult{Content: content}, out, nil
		})
}

// Use any so the SDK passes the raw state through without rounding large numbers
// when it validates an inferred output schema.
func runtimeState(ctx context.Context, r *liveRuntime, req runtimeRequest) (*mcp.CallToolResult, any, error) {
	reply, err := r.invoke(ctx, req)
	return nil, reply.State, err
}

func decodeObject(data json.RawMessage) (map[string]any, error) {
	var out map[string]any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	err := dec.Decode(&out)
	return out, err
}
