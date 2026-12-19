// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package desktop

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// workerCmd is the shipped Python running the engine (Resources/engine, a
// relocatable python-build-standalone), or NARA_WORKER_CMD split on spaces in
// development, e.g. "uv run --project ../engine naraclipper".
func (l *Launcher) workerCmd() []string {
	if c := strings.Fields(os.Getenv("NARA_WORKER_CMD")); len(c) > 0 {
		return c
	}
	py := filepath.Join(l.Resources, "engine", "bin", "python3")
	if runtime.GOOS == "windows" {
		py = filepath.Join(l.Resources, "engine", "python.exe")
	}
	return []string{py, "-m", "naraclipper"}
}

// RunWorker keeps one worker running against server until ctx ends, and
// restarts it (with backoff) when it exits. On ctx end it stops the worker
// and returns once it is gone.
func (l *Launcher) RunWorker(ctx context.Context, server string, status func(string)) {
	log := l.Path("logs", "worker.log")
	TrimLog(log)
	env := append(os.Environ(),
		"NARACLIPPER_SERVER="+server,
		"NARACLIPPER_WORKER_TOKEN="+l.Secrets["DESKTOP_WORKER_TOKEN"],
		"NARACLIPPER_CACHE="+l.Path("cache"),
		"NARACLIPPER_MODELS="+l.Path("models"),
		"NARACLIPPER_LIFELINE=stdin", // the worker stops when this launcher is gone
		"PATH="+l.ToolPath(),
	)
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		out, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			status("Worker cannot write its log: " + err.Error())
			return
		}
		argv := append(l.workerCmd(), "worker", "--grace", "10")
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Env, cmd.Stdout, cmd.Stderr, cmd.Dir = env, out, out, l.Path("cache")
		ownGroup(cmd)
		lifeline, err := cmd.StdinPipe() // never written; closed on stop or by our death
		if err != nil {
			out.Close()
			status("Worker did not start; see the logs")
			return
		}
		started := time.Now()
		if err := cmd.Start(); err != nil {
			out.Close()
			slog.Error("worker did not start", "cmd", argv[0], "err", err)
			status("Worker did not start; see the logs")
		} else {
			status("Ready")
			done := make(chan struct{})
			go func() { _ = cmd.Wait(); close(done) }()
			select {
			case <-done:
				slog.Warn("worker exited", "code", cmd.ProcessState.ExitCode())
				status("Worker stopped; restarting…")
			case <-ctx.Done():
				lifeline.Close() // ask it to stop: release the job, exit
				stopTree(cmd, done, 15*time.Second)
				out.Close()
				return
			}
			out.Close()
			if time.Since(started) > time.Minute {
				backoff = 5 * time.Second // it ran fine for a while
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, time.Minute)
	}
}

// ToolPath is PATH with the shipped FFmpeg and Postgres tools first, so the
// worker finds ffmpeg/ffprobe and the API finds pg_dump for backups.
func (l *Launcher) ToolPath() string {
	dirs := []string{filepath.Join(l.Resources, "ffmpeg"), filepath.Join(l.Resources, "pgsql", "bin")}
	if d := os.Getenv("NARA_PG_BIN"); d != "" {
		dirs = append(dirs, d)
	}
	return strings.Join(append(dirs, os.Getenv("PATH")), string(os.PathListSeparator))
}
