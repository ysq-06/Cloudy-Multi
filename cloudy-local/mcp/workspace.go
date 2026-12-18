package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	cloudyModule = "github.com/nya-owo/cloudy"
	mygoModule   = "github.com/egoist/mygo"
)

type gitState struct {
	Branch string `json:"branch"`
	Commit string `json:"commit"`
	Dirty  bool   `json:"dirty"`
}

type moduleInfo struct {
	Path    string    `json:"path"`
	Version string    `json:"version,omitempty"`
	Dir     string    `json:"dir,omitempty"`
	Git     *gitState `json:"git,omitempty"`
}

type workspace struct {
	Root      string     `json:"root"`
	Cloudy    gitState   `json:"cloudy"`
	GoVersion string     `json:"go_version"`
	GoWork    string     `json:"go_work,omitempty"`
	MyGo      moduleInfo `json:"mygo"`
}

func (cfg settings) workspaceInfo(ctx context.Context) (workspace, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	w := workspace{Root: cfg.root}
	var err error
	if w.Cloudy, err = cfg.gitState(ctx, cfg.root); err != nil {
		return w, err
	}
	env, err := cfg.goEnv(cfg.state)
	if err != nil {
		return w, err
	}
	cmd := quiet(exec.CommandContext(ctx, cfg.goBinary, "env", "-json", "GOVERSION", "GOWORK"))
	cmd.Dir, cmd.Env = cfg.root, env
	b, err := output(cmd)
	if err != nil {
		return w, err
	}
	var goInfo struct{ GOVERSION, GOWORK string }
	if err := json.Unmarshal(b, &goInfo); err != nil {
		return w, fmt.Errorf("read go env: %w", err)
	}
	w.GoVersion, w.GoWork = goInfo.GOVERSION, goInfo.GOWORK
	cmd = quiet(exec.CommandContext(ctx, cfg.goBinary, "list", "-mod=readonly", "-m", "-json", cloudyModule, mygoModule))
	cmd.Dir, cmd.Env = cfg.root, env
	b, err = output(cmd)
	if err != nil {
		return w, fmt.Errorf("resolve Cloudy and MyGo modules in %s: %w", cfg.root, err)
	}
	type goModule struct {
		Path, Version, Dir string
		Main               bool
		Replace            *goModule
	}
	modules := json.NewDecoder(strings.NewReader(string(b)))
	var cloud, framework goModule
	if err := modules.Decode(&cloud); err != nil {
		return w, fmt.Errorf("read Cloudy module: %w", err)
	}
	if err := modules.Decode(&framework); err != nil {
		return w, fmt.Errorf("read MyGo module: %w", err)
	}
	if cloud.Path != cloudyModule || !cloud.Main || !sameDir(cloud.Dir, cfg.root) {
		return w, fmt.Errorf("Go resolves Cloudy to %q. Select a Go workspace that uses %q", cloud.Dir, cfg.root)
	}
	if framework.Path != mygoModule {
		return w, fmt.Errorf("unexpected MyGo module %q", framework.Path)
	}
	if framework.Replace != nil {
		framework = *framework.Replace
	}
	w.MyGo = moduleInfo{Path: framework.Path, Version: framework.Version, Dir: framework.Dir}
	if framework.Version == "" && framework.Dir != "" {
		git, err := cfg.gitState(ctx, framework.Dir)
		if err != nil {
			return w, fmt.Errorf("read local MyGo checkout: %w", err)
		}
		w.MyGo.Git = &git
	}
	return w, nil
}

func (cfg settings) gitState(ctx context.Context, dir string) (gitState, error) {
	w := gitState{}
	git := func(args ...string) (string, error) {
		cmd := quiet(exec.CommandContext(ctx, cfg.gitBinary, append([]string{"-c", "core.fsmonitor=false", "--no-optional-locks"}, args...)...))
		cmd.Dir = dir
		cmd.Env = systemEnv()
		b, err := output(cmd)
		return strings.TrimSpace(string(b)), err
	}
	top, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		return w, err
	}
	if !sameDir(top, dir) {
		return w, fmt.Errorf("expected a Git worktree root at %q, found %q", dir, top)
	}
	if w.Branch, err = git("rev-parse", "--abbrev-ref", "HEAD"); err != nil {
		return w, err
	}
	if w.Commit, err = git("rev-parse", "HEAD"); err != nil {
		return w, err
	}
	status, err := git("status", "--porcelain", "--untracked-files=normal")
	w.Dirty = status != ""
	return w, err
}

func sameDir(first, second string) bool {
	if first == "" || second == "" {
		return false
	}
	a, errA := filepath.EvalSymlinks(first)
	b, errB := filepath.EvalSymlinks(second)
	if errA != nil || errB != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func output(cmd *exec.Cmd) ([]byte, error) {
	b, err := cmd.Output()
	if err == nil {
		return b, nil
	}
	exit := new(exec.ExitError)
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return nil, fmt.Errorf("%s in %s: %s", filepath.Base(cmd.Path), cmd.Dir, strings.TrimSpace(string(exit.Stderr)))
	}
	return nil, fmt.Errorf("%s in %s: %w", filepath.Base(cmd.Path), cmd.Dir, err)
}

func systemEnv() []string {
	var env []string
	for _, key := range []string{"PATH", "SystemRoot", "SystemDrive", "WINDIR", "COMSPEC", "PATHEXT", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return env
}

func (cfg settings) goEnv(data string) ([]string, error) {
	paths := map[string]string{
		"APPDATA":      filepath.Join(data, "roaming"),
		"LOCALAPPDATA": filepath.Join(data, "local"),
		"USERPROFILE":  filepath.Join(data, "home"),
		"HOME":         filepath.Join(data, "home"),
		"TEMP":         filepath.Join(data, "temp"),
		"TMP":          filepath.Join(data, "temp"),
		"GOCACHE":      filepath.Join(cfg.state, "go-cache"),
		"GOPATH":       filepath.Join(cfg.state, "gopath"),
	}
	env := systemEnv()
	for key, path := range paths {
		if err := os.MkdirAll(path, 0o700); err != nil {
			return nil, err
		}
		env = append(env, key+"="+path)
	}
	return append(env, "GOENV=off", "GOTELEMETRY=off", "GOTOOLCHAIN=local", "GOWORK="+cfg.goWork, "GIT_TERMINAL_PROMPT=0"), nil
}
