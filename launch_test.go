package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Emyrk/chronicle-sidekick/internal/engine"
	"github.com/Emyrk/chronicle-sidekick/internal/logformat"
	"github.com/Emyrk/chronicle-sidekick/internal/sidekick"
	"github.com/Emyrk/chronicle-sidekick/internal/wowdir"
)

func TestLaunchTargetPrefersWoWForever(t *testing.T) {
	t.Parallel()
	vanilla := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(vanilla, "Wow.exe"), []byte("exe"), 0o644))
	forever := t.TempDir()
	installs := []wowdir.Install{
		{Dir: vanilla, DetectedLogFormat: logformat.LogFormat("1.12a-cc-addon")},
		{Dir: forever, DetectedLogFormat: logformat.LogFormatV22Cleu},
	}

	got, ok := launchTarget(installs, nil)
	require.True(t, ok)
	require.Equal(t, forever, got.Dir, "WoW Forever starts through Battle.net, so it needs no executable here")

	// A folder switched away from Forever on the Game & app page is started by its executable instead.
	overrides := map[string]logformat.LogFormat{sidekick.DirectoryID(forever): "1.12a-cc-addon"}
	got, ok = launchTarget(installs, overrides)
	require.True(t, ok)
	require.Equal(t, vanilla, got.Dir)
}

func TestLaunchTargetNeedsAClient(t *testing.T) {
	t.Parallel()
	_, ok := launchTarget([]wowdir.Install{{Dir: t.TempDir(), DetectedLogFormat: "1.12a-cc-addon"}}, nil)
	require.False(t, ok, "a folder without Wow.exe has nothing to start")
	_, ok = launchTarget(nil, nil)
	require.False(t, ok)
}

func TestBattleNetCommandLine(t *testing.T) {
	t.Parallel()
	require.Equal(t, `"E:\Battle.net\Battle.net.exe" --exec="launch WoWF"`,
		battleNetCmdLine(`E:\Battle.net\Battle.net.exe`, foreverLaunchCode))
}

func TestCommandExecutable(t *testing.T) {
	t.Parallel()
	for cmd, want := range map[string]string{
		`"E:\Battle.net\Battle.net Launcher.exe" "%1"`: `E:\Battle.net\Battle.net Launcher.exe`,
		`C:\Bnet\Battle.net.exe --uri=%1`:              `C:\Bnet\Battle.net.exe`,
		`  "C:\x.exe"`:                                 `C:\x.exe`,
		``:                                             ``,
	} {
		require.Equal(t, want, commandExecutable(cmd), cmd)
	}
}

func TestGameRunningFollowsTheUploader(t *testing.T) {
	t.Parallel()
	for state, want := range map[engine.State]bool{
		engine.StateIdle:       false,
		engine.StateNoLog:      true,
		engine.StateWaiting:    true,
		engine.StateRecording:  true,
		engine.StateFinalizing: false,
		engine.StateUploading:  false,
		engine.StateUploaded:   false,
		engine.StateReconnect:  false,
	} {
		require.Equal(t, want, gameRunning(state), "state %d", state)
	}
}
