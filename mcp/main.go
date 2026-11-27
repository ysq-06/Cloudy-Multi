package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
)

const version = "0.3.0"

type settings struct {
	root, goBinary, gitBinary, goWork, state string
}

func main() {
	log.SetFlags(0)
	if err := execute(context.Background(), os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func execute(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("cloudy-dev-mcp", flag.ContinueOnError)
	cfg := settings{}
	flags.StringVar(&cfg.root, "root", "", "Cloudy Git worktree root (required)")
	flags.StringVar(&cfg.goBinary, "go", "go", "Go executable path")
	flags.StringVar(&cfg.goWork, "gowork", "auto", "Go workspace file, or auto for discovery")
	flags.StringVar(&cfg.state, "state", "", "Cache and report directory (default: state beside the executable)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: cloudy-dev-mcp [flags] serve | workspace_info | run_checks PRESET | capture_scene SCENE")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	command := flags.Args()
	if len(command) == 0 {
		flags.Usage()
		return errors.New("missing command")
	}
	if err := cfg.resolve(); err != nil {
		return err
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	switch command[0] {
	case "serve", "workspace_info":
		if len(command) != 1 {
			return fmt.Errorf("%s takes no arguments", command[0])
		}
		if command[0] == "serve" {
			return serve(ctx, cfg)
		}
		info, err := cfg.workspaceInfo(ctx)
		if err != nil {
			return err
		}
		return encoder.Encode(info)
	case "run_checks", "capture_scene":
		if len(command) != 2 {
			return fmt.Errorf("%s takes exactly one preset or scene", command[0])
		}
		presets, outputFrames := checks, command[0] == "capture_scene"
		if outputFrames {
			presets = scenes
		}
		report, err := cfg.run(ctx, presets, command[1], outputFrames)
		if err != nil {
			return err
		}
		if err := encoder.Encode(report); err != nil {
			return err
		}
		if report.Status != "passed" {
			return fmt.Errorf("%s: %s (%s)", report.Name, report.Status, report.Message)
		}
		return nil
	default:
		return fmt.Errorf("unknown command %q", command[0])
	}
}

func (cfg *settings) resolve() error {
	if cfg.root == "" {
		return errors.New("set -root to the Cloudy Git worktree you want to use")
	}
	var err error
	if cfg.root, err = filepath.Abs(cfg.root); err != nil {
		return err
	}
	if cfg.root, err = filepath.EvalSymlinks(cfg.root); err != nil {
		return fmt.Errorf("Cloudy root: %w", err)
	}
	if cfg.goBinary, err = exec.LookPath(cfg.goBinary); err != nil {
		return fmt.Errorf("Go executable: %w", err)
	}
	if cfg.goBinary, err = filepath.Abs(cfg.goBinary); err != nil {
		return err
	}
	if cfg.gitBinary, err = exec.LookPath("git"); err != nil {
		return fmt.Errorf("Git executable: %w", err)
	}
	if cfg.goWork != "auto" {
		if cfg.goWork, err = filepath.Abs(cfg.goWork); err != nil {
			return err
		}
		if info, err := os.Stat(cfg.goWork); err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("Go workspace file not readable: %s", cfg.goWork)
		}
	}
	if cfg.state == "" {
		executable, err := os.Executable()
		if err != nil {
			return err
		}
		cfg.state = filepath.Join(filepath.Dir(executable), "state")
	}
	cfg.state, err = filepath.Abs(cfg.state)
	return err
}
