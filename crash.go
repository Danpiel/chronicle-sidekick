package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
)

// A tray app has no terminal: a panic in any goroutine ends it without a word, and the trace the Go runtime prints
// to stderr goes nowhere. crash.log keeps that trace, and the next start says in uploader.log that the run before
// it crashed.
const (
	crashLogName         = "crash.log"
	previousCrashLogName = "crash-previous.log"
)

// setupCrashLog reports a crash of the previous run, moving its trace to crash-previous.log, and sends this run's
// fatal panics and errors to an empty crash.log. Call it once the instance lock is held.
func setupCrashLog(dir string, logger *slog.Logger) {
	path := filepath.Join(dir, crashLogName)
	if body, err := os.ReadFile(path); err == nil && len(bytes.TrimSpace(body)) > 0 {
		prev := filepath.Join(dir, previousCrashLogName)
		_ = os.Remove(prev)
		if err := os.Rename(path, prev); err != nil {
			logger.Warn("keep the previous crash log", "err", err)
			prev = path
		}
		logger.Error("the previous run crashed", "cause", crashCause(body), "trace", prev)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		logger.Warn("open crash log", "err", err)
		return
	}
	defer func() { _ = f.Close() }() // SetCrashOutput keeps its own duplicate of the file
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		logger.Warn("set crash output", "err", err)
	}
}

// crashCause is the first line of a crash trace ("panic: …", "fatal error: …"), at most 300 bytes.
func crashCause(trace []byte) string {
	for _, line := range strings.Split(string(trace), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if len(line) > 300 {
				line = line[:300]
			}
			return line
		}
	}
	return ""
}
