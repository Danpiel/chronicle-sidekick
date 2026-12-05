//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

// launchAvailable: the Launch game button exists on Windows, where Battle.net runs.
const launchAvailable = true

// battleNetPath finds Battle.net.exe: from its uninstall entry, the battlenet:// link handler, or the usual folders.
func battleNetPath() (string, bool) {
	var candidates []string
	for _, k := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\Battle.net`},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Battle.net`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Battle.net`},
	} {
		if dir := regString(k.root, k.path, "InstallLocation"); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "Battle.net.exe"))
		}
	}
	if exe := commandExecutable(regString(registry.CLASSES_ROOT, `battlenet\shell\open\command`, "")); exe != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "Battle.net.exe"))
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if dir := os.Getenv(env); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "Battle.net", "Battle.net.exe"))
		}
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && fi.Mode().IsRegular() {
			return c, true
		}
	}
	return "", false
}

func regString(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return v
}

// startBattleNet asks Battle.net to start a game; a running Battle.net takes the request and this process exits.
func startBattleNet(exe, code string) error {
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: battleNetCmdLine(exe, code)}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
