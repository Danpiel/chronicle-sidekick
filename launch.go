package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Emyrk/chronicle-sidekick/internal/engine"
	"github.com/Emyrk/chronicle-sidekick/internal/logformat"
	"github.com/Emyrk/chronicle-sidekick/internal/watch"
	"github.com/Emyrk/chronicle-sidekick/internal/wowdir"
)

// The Launch game button. WoW Forever starts through Battle.net, which signs the player in: Battle.net.exe
// --exec="launch WoWF". Battle.net drops that request while it is still starting itself, so it is sent again until
// the game runs. Other clients start from their own executable.

// foreverLaunchCode is Battle.net's launch code for WoW Forever.
const foreverLaunchCode = "WoWF"

var (
	// launchRetries are the moments after the first request when it is sent again if the game is not up yet.
	launchRetries = []time.Duration{20 * time.Second, 45 * time.Second, 75 * time.Second}
	// launchGiveUp ends the Starting state of the button when the game never appears.
	launchGiveUp = 2 * time.Minute
	launchPoll   = 3 * time.Second
)

// clientExecutables are what a folder that does not start through Battle.net is started with, in that order.
var clientExecutables = []string{"Wow.exe", "Wow-64.exe", "WowClassic.exe"}

var errNoClient = errors.New("no Wow.exe in the folder")

// gameRunning tells from the uploader's state whether the game is running.
func gameRunning(s engine.State) bool {
	return s == engine.StateNoLog || s == engine.StateWaiting || s == engine.StateRecording
}

// launchTarget is the folder the Launch game button starts: the first WoW Forever folder, or else the first folder
// with a client executable.
func launchTarget(installs []wowdir.Install, overrides map[string]logformat.LogFormat) (wowdir.Install, bool) {
	for _, install := range installs {
		if logFormatForInstall(install, overrides) == logformat.LogFormatV22Cleu {
			return install, true
		}
	}
	for _, install := range installs {
		if _, ok := clientExecutable(install.Dir); ok {
			return install, true
		}
	}
	return wowdir.Install{}, false
}

func clientExecutable(dir string) (string, bool) {
	for _, name := range clientExecutables {
		path := filepath.Join(dir, name)
		if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() {
			return path, true
		}
	}
	return "", false
}

// battleNetCmdLine is the exact command line Battle.net expects; its parser wants the quotes after --exec=.
func battleNetCmdLine(exe, code string) string {
	return `"` + exe + `" --exec="launch ` + code + `"`
}

// commandExecutable is the program of a Windows command line, as a link handler in the registry gives it.
func commandExecutable(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if rest, ok := strings.CutPrefix(cmd, `"`); ok {
		exe, _, _ := strings.Cut(rest, `"`)
		return exe
	}
	exe, _, _ := strings.Cut(cmd, " ")
	return exe
}

func startProcess(exe, dir string) error {
	cmd := exec.Command(exe)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// LaunchGame starts the game from the window or the tray.
func (a *app) LaunchGame() {
	if !launchAvailable {
		return
	}
	install, ok := launchTarget(a.installs(), a.store.Get().WoWLogFormats)
	if !ok {
		a.notify("Chronicle Sidekick", a.t("launch.noFolder"))
		return
	}
	a.mu.Lock()
	if a.launching || gameRunning(a.status.State) {
		a.mu.Unlock()
		return
	}
	a.launching = true
	a.mu.Unlock()
	a.render()
	a.refreshUI()
	go a.launch(install)
}

func (a *app) launch(install wowdir.Install) {
	defer func() {
		a.mu.Lock()
		a.launching = false
		a.mu.Unlock()
		a.render()
		a.refreshUI()
	}()

	forever := logFormatForInstall(install, a.store.Get().WoWLogFormats) == logformat.LogFormatV22Cleu
	var send func() error
	bnet, viaBattleNet := "", false
	if forever {
		bnet, viaBattleNet = battleNetPath()
	}
	if viaBattleNet {
		send = func() error { return startBattleNet(bnet, foreverLaunchCode) }
	} else {
		exe, ok := clientExecutable(install.Dir)
		if !ok {
			a.launchFailed(install, errNoClient)
			return
		}
		send = func() error { return startProcess(exe, install.Dir) }
	}
	a.logger.Info("launching the game", "dir", install.Dir, "battle_net", bnet)
	if err := send(); err != nil {
		a.launchFailed(install, err)
		return
	}

	retries := launchRetries
	if !viaBattleNet {
		retries = nil
	}
	game := watch.NewGameForInstall(a.layout, nil)
	started := time.Now()
	tick := time.NewTicker(launchPoll)
	defer tick.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-tick.C:
		}
		if game.Running(a.ctx, []string{install.Dir}) {
			a.logger.Info("the game started", "after", time.Since(started).Round(time.Second))
			return
		}
		elapsed := time.Since(started)
		if len(retries) > 0 && elapsed >= retries[0] {
			retries = retries[1:]
			a.logger.Info("asking Battle.net again to start the game")
			if err := send(); err != nil {
				a.logger.Warn("asking Battle.net again", "err", err)
			}
		}
		if elapsed >= launchGiveUp {
			a.logger.Warn("the game did not start", "dir", install.Dir)
			return
		}
	}
}

func (a *app) launchFailed(install wowdir.Install, err error) {
	a.logger.Error("launch the game", "dir", install.Dir, "err", err)
	a.notify("Chronicle Sidekick", a.t("launch.failed", fmt.Sprint(err)))
}
