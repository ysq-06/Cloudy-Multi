package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type testPreset struct {
	pkg   string
	tests []string
}

var checks = map[string]testPreset{
	"lyrics":      {cloudyModule + "/internal/lyrics", []string{"TestParseLRC", "TestParseYRC", "TestSpreadWords"}},
	"now_playing": {cloudyModule + "/internal/app", []string{"TestNowPlayingFrameBudget", "TestBarDiscFrames"}},
}

var scenes = map[string]testPreset{
	"downloads": {cloudyModule + "/internal/app", []string{"TestDownloadFrames"}},
	"settings":  {cloudyModule + "/internal/app", []string{"TestSettingsCategoryFrames"}},
}

type checkReport struct {
	Name        string            `json:"name"`
	Workspace   workspace         `json:"workspace"`
	Status      string            `json:"status"`
	Message     string            `json:"message,omitempty"`
	DurationMS  int64             `json:"duration_ms"`
	Tests       map[string]string `json:"tests"`
	Log         string            `json:"log"`
	FailureTail string            `json:"failure_tail,omitempty"`
	Frames      []string          `json:"frames,omitempty"`
}

func (cfg settings) run(ctx context.Context, presets map[string]testPreset, name string, capture bool) (checkReport, error) {
	preset, ok := presets[name]
	if !ok {
		return checkReport{}, fmt.Errorf("unknown preset or scene %q; use one of the names in the tool description", name)
	}
	info, err := cfg.workspaceInfo(ctx)
	if err != nil {
		return checkReport{}, err
	}
	dir := filepath.Join(cfg.state, "runs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return checkReport{}, err
	}
	dir, err = os.MkdirTemp(dir, name+"-")
	if err != nil {
		return checkReport{}, err
	}
	env, err := cfg.goEnv(filepath.Join(dir, "profile"))
	if err != nil {
		return checkReport{}, err
	}
	frameDir := filepath.Join(dir, "frames")
	if capture {
		if err := os.Mkdir(frameDir, 0o700); err != nil {
			return checkReport{}, err
		}
		env = append(env, "NM_FRAMES="+frameDir)
	}
	report := checkReport{
		Name: name, Workspace: info, Status: "passed",
		Log: filepath.Join(dir, "go-test.jsonl"),
	}
	logFile, err := os.Create(report.Log)
	if err != nil {
		return report, err
	}
	defer logFile.Close()
	runCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	pattern := "^(" + strings.Join(preset.tests, "|") + ")$"
	cmd := quiet(exec.CommandContext(runCtx, cfg.goBinary, "test", "-mod=readonly", "-json", "-count=1", "-timeout=2m", "-run", pattern, preset.pkg))
	cmd.Dir, cmd.Env = cfg.root, env
	cmd.Stdout, cmd.Stderr = logFile, logFile
	start := time.Now()
	runErr := cmd.Run()
	report.DurationMS = time.Since(start).Milliseconds()
	report.Tests, err = testResults(logFile, preset.tests)
	if err != nil {
		return report, err
	}
	switch {
	case runCtx.Err() != nil:
		report.Status, report.Message = "interrupted", runCtx.Err().Error()
	case runErr != nil:
		report.Status, report.Message = "failed", runErr.Error()
	default:
		for _, name := range preset.tests {
			if status := report.Tests[name]; status != "pass" {
				report.Status, report.Message = "incomplete", fmt.Sprintf("%s: %s", name, status)
				break
			}
		}
	}
	if capture {
		report.Frames, err = filepath.Glob(filepath.Join(frameDir, "*.png"))
		if err != nil {
			return report, err
		}
		if report.Status == "passed" && len(report.Frames) == 0 {
			report.Status, report.Message = "incomplete", "the capture test did not produce PNG files"
		}
	}
	if report.Status != "passed" {
		report.FailureTail = logTail(logFile)
	}
	return report, nil
}

func testResults(logFile *os.File, expected []string) (map[string]string, error) {
	if _, err := logFile.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	results := make(map[string]string, len(expected))
	for _, name := range expected {
		results[name] = "missing"
	}
	scanner := bufio.NewScanner(logFile)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		var event struct{ Action, Test string }
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			continue // Go can also write plain compiler or startup messages.
		}
		if _, wanted := results[event.Test]; !wanted {
			continue
		}
		switch event.Action {
		case "pass", "fail", "skip":
			results[event.Test] = event.Action
		}
	}
	return results, scanner.Err()
}

func logTail(file *os.File) string {
	info, err := file.Stat()
	if err != nil {
		return ""
	}
	const limit = 8 * 1024
	start := max(info.Size()-limit, 0)
	b, err := io.ReadAll(io.NewSectionReader(file, start, info.Size()-start))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(b), "�"))
}

func preview(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const limit = 1024 * 1024
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if len(data) > limit {
		return nil, errors.New("preview is over 1 MiB; open the PNG from frames")
	}
	return data, err
}
