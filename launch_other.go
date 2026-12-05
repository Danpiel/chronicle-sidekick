//go:build !windows

package main

import "errors"

// launchAvailable: elsewhere the game runs under Wine or Proton, which Sidekick does not start.
const launchAvailable = false

func battleNetPath() (string, bool) { return "", false }

func startBattleNet(string, string) error { return errors.New("Battle.net runs on Windows only") }
