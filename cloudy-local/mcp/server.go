package main

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func serve(ctx context.Context, cfg settings) error {
	live := newLiveRuntime(cfg)
	defer func() {
		_ = live.lock(context.Background())
		defer live.unlock()
		live.close()
	}()
	server := mcp.NewServer(&mcp.Implementation{Name: "cloudy-dev", Version: version}, &mcp.ServerOptions{
		Instructions: "These tools operate the listener's own Cloudy, with their existing accounts, through the socket every Cloudy listens on: app_state reads it, app_action runs its commands, ui_inspect / ui_input / ui_capture read and drive its windows as a hand would, also while they are hidden in the tray or minimized (nothing moves the real mouse). They connect by themselves; app_session(start) launches Cloudy when it is not running (background: true keeps it in the tray), and profile isolated runs a signed-out copy built from the worktree, for tests that must not touch the account. Work silently: keep the windows hidden or minimized, and show one (without focus) only when the user should see it. On the user's own Cloudy, play music or act on the account (likes, playlists, comments, messages) only when the user asked for it; use profile isolated for tests, which is muted and hidden by default. Mention it when an action will make sound, show a window, open Explorer or write the clipboard. Now Playing calms after the pointer stands still 3 s (app_state.now_playing_calm): move the pointer, wait for controls to settle, then press. Trust ui_inspect bounds over a capture. workspace_info, run_checks and capture_scene still cover the configured source checkout and fixture tests. The commands app_action runs and the pages navigate opens come from Cloudy: app_session(status) refreshes app.actions, app.pages and app.sources. Check each action’s sources and each source’s pages. Pass source and id back as strings unchanged.",
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "workspace_info", Description: "Report the configured Cloudy Git worktree, branch, commit, dirty state, Go version and the effective MyGo module or local checkout.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, workspace, error) {
		info, err := cfg.workspaceInfo(ctx)
		return nil, info, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "run_checks", Description: "Run a Cloudy regression preset: lyrics (LRC/YRC parsing), now_playing (Now Playing and player bar frame budgets). Returns individual test outcomes and a JSON log path.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in struct {
		Preset string `json:"preset" jsonschema:"lyrics or now_playing"`
	}) (*mcp.CallToolResult, checkReport, error) {
		report, err := cfg.run(ctx, checks, in.Preset, false)
		return &mcp.CallToolResult{IsError: report.Status != "passed"}, report, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "capture_scene", Description: "Render a Cloudy fixture scene to PNG using existing UI tests. Scenes: downloads, settings. Returns all image paths and optionally one preview.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in struct {
		Scene   string `json:"scene" jsonschema:"downloads or settings"`
		Preview bool   `json:"preview,omitempty" jsonschema:"Include the first PNG as an inline preview"`
	}) (*mcp.CallToolResult, checkReport, error) {
		report, err := cfg.run(ctx, scenes, in.Scene, true)
		if err != nil {
			return nil, report, err
		}
		result := &mcp.CallToolResult{IsError: report.Status != "passed"}
		if in.Preview && report.Status == "passed" {
			summary, err := json.Marshal(report)
			if err != nil {
				return nil, report, err
			}
			result.Content = []mcp.Content{&mcp.TextContent{Text: string(summary)}}
			data, err := preview(report.Frames[0])
			if err != nil {
				result.Content = append(result.Content, &mcp.TextContent{Text: err.Error()})
			} else {
				result.Content = append(result.Content, &mcp.ImageContent{MIMEType: "image/png", Data: data})
			}
		}
		return result, report, nil
	})
	addRuntimeTools(server, live)
	return server.Run(ctx, &mcp.StdioTransport{})
}
