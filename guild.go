package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Emyrk/chronicle-sidekick/internal/addon"
	"github.com/Emyrk/chronicle-sidekick/internal/crloot"
	"github.com/Emyrk/chronicle-sidekick/internal/i18n"
	"github.com/Emyrk/chronicle-sidekick/internal/logformat"
	"github.com/Emyrk/chronicle-sidekick/internal/store"
	"github.com/Emyrk/chronicle-sidekick/internal/ui"
)

// The guild sync: Sidekick is the bridge between the guild site and the guild addon (crloot), and installs the
// addon into WoW Forever folders.

// addonCheckEvery is how often Sidekick looks for a new addon release.
const addonCheckEvery = 6 * time.Hour

// lootInstallDirs lists the configured WoW Forever folders, where the guild
// sync writes LootSync.lua and reads the addon's SavedVariables.
func (a *app) lootInstallDirs() []string {
	overrides := a.store.Get().WoWLogFormats
	var dirs []string
	for _, install := range a.installs() {
		if logFormatForInstall(install, overrides) == logformat.LogFormatV22Cleu {
			dirs = append(dirs, install.Dir)
		}
	}
	return dirs
}

// lootFeatures are the guild sync's switches as this computer has them.
func (a *app) lootFeatures() crloot.Features {
	off := a.store.Get().CRFeaturesOff
	return crloot.Features{
		Loot:     !slices.Contains(off, crloot.FeatureLoot),
		Roster:   !slices.Contains(off, crloot.FeatureRoster),
		Bank:     !slices.Contains(off, crloot.FeatureBank),
		Calendar: !slices.Contains(off, crloot.FeatureCalendar),
		Events:   !slices.Contains(off, crloot.FeatureEvents),
	}
}

// onLootStatus is crloot's status callback.
func (a *app) onLootStatus(crloot.Status) { a.refreshUI() }

// lootNotice shows one of crloot's notifications in the interface language.
func (a *app) lootNotice(n crloot.Notice) {
	l := a.language()
	var msg string
	switch n.Kind {
	case crloot.NoticeConnected:
		msg = i18n.T(l, "notice.connected.anon")
		if n.Detail != "" {
			msg = i18n.T(l, "notice.connected", n.Detail)
		}
	case crloot.NoticeAwardsUploaded:
		msg = capitalize(i18n.N(l, n.Count, "note.awards_uploaded")) + "."
	case crloot.NoticeAwardsRejected:
		msg = i18n.T(l, "notice.awards_rejected", n.Count)
		if n.Detail != "" {
			msg += " " + n.Detail
		}
	default:
		msg = i18n.T(l, "notice."+n.Kind)
		if strings.Contains(msg, "%s") {
			msg = fmt.Sprintf(msg, n.Detail)
		}
	}
	notify(i18n.T(l, "notice.title"), msg)
	a.refreshUI()
}

func capitalize(s string) string {
	for i, r := range s {
		return strings.ToUpper(string(r)) + s[i+len(string(r)):]
	}
	return s
}

func (a *app) guildState(st store.State) ui.Guild {
	g := ui.Guild{Server: hostOf(crloot.DefaultServer)}
	a.addonMu.Lock()
	g.AddonLatest = a.addonRelease.Version
	g.AddonChecking = a.addonChecking
	a.addonMu.Unlock()
	if a.loot == nil {
		return g
	}
	ls := a.loot.Status()
	g.Server = a.loot.Host()
	g.Name = ls.Name
	if ls.Guild != "" && ls.Name != "" {
		g.Name = ls.Name + " · " + ls.Guild
	}
	g.Code = ls.Code
	g.LastSync = ls.LastSync
	g.Err = ls.Message
	switch ls.State {
	case crloot.StatePairing:
		g.Conn = ui.GuildPairing
	case crloot.StateConnected:
		g.Conn = ui.GuildConnected
	case crloot.StateNotOfficer:
		g.Conn = ui.GuildNotOfficer
	case crloot.StateError:
		g.Conn = ui.GuildError
	default:
		g.Conn = ui.GuildDisconnected
	}
	for _, name := range crloot.FeatureNames {
		fs := ls.Feature[name]
		g.Features = append(g.Features, ui.Feature{
			Key: name, On: !slices.Contains(st.CRFeaturesOff, name),
			At: fs.At, Count: fs.Count, Note: fs.Note, Err: fs.Err,
		})
	}
	return g
}

func (a *app) ConnectGuild() {
	if a.loot != nil {
		a.loot.Connect(a.ctx, openURL)
	}
}

func (a *app) CancelGuild() {
	if a.loot != nil {
		a.loot.CancelConnect()
	}
}

func (a *app) DisconnectGuild() {
	if a.loot != nil {
		a.loot.Disconnect(a.ctx)
	}
}

func (a *app) SyncGuild() {
	if a.loot != nil {
		a.loot.SyncNow()
	}
}

func (a *app) SetFeature(key string, on bool) {
	if !slices.Contains(crloot.FeatureNames, key) {
		return
	}
	err := a.store.Update(func(s *store.State) {
		s.CRFeaturesOff = slices.DeleteFunc(s.CRFeaturesOff, func(k string) bool { return k == key })
		if !on {
			s.CRFeaturesOff = append(s.CRFeaturesOff, key)
		}
	})
	if err != nil {
		a.logger.Error("save guild sync feature", "feature", key, "err", err)
	}
	a.logger.Info("guild sync feature", "feature", key, "on", on)
	a.refreshUI()
	// The next pass writes the switches into LootSync.lua, so the addon stops (or starts) collecting.
	a.SyncGuild()
}

// ---- The guild addon ---------------------------------------------------------------------------------------------

var addonHTTP = &http.Client{Timeout: 5 * time.Minute}

// checkAddon looks for the newest addon release at launch and then every few hours.
func (a *app) checkAddon(ctx context.Context) {
	t := time.NewTicker(addonCheckEvery)
	defer t.Stop()
	for {
		a.checkAddonOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *app) checkAddonOnce(ctx context.Context) {
	a.addonMu.Lock()
	a.addonChecking = true
	a.addonMu.Unlock()
	a.refreshUI()
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	rel, err := addon.Latest(cctx, addonHTTP)
	cancel()
	a.addonMu.Lock()
	a.addonChecking = false
	if err == nil {
		a.addonRelease = rel
	}
	a.addonMu.Unlock()
	if err != nil {
		a.logger.Warn("guild addon release check", "err", err)
	} else {
		a.logger.Info("guild addon release", "version", rel.Version)
	}
	a.refreshUI()
}

// addonState is the guild addon in one WoW Forever folder, for the window.
func (a *app) addonState(installDir string) ui.Addon {
	var s ui.Addon
	if found, ok := addon.Find(installDir); ok {
		s.Installed, s.Version, s.Dev = true, found.Version, found.Dev
	}
	a.addonMu.Lock()
	s.Busy = a.addonBusy[installDir]
	if key := a.addonErr[installDir]; key != "" {
		s.Err = a.t(key)
	}
	a.addonMu.Unlock()
	return s
}

// InstallAddon installs or updates the guild addon in a WoW Forever folder, keeping the replaced version as a
// backup in Interface/ChronicleSidekick-Backup.
func (a *app) InstallAddon(installDir string) {
	a.addonMu.Lock()
	if a.addonBusy == nil {
		a.addonBusy, a.addonErr = map[string]bool{}, map[string]string{}
	}
	if a.addonBusy[installDir] {
		a.addonMu.Unlock()
		return
	}
	a.addonBusy[installDir] = true
	delete(a.addonErr, installDir)
	rel := a.addonRelease
	a.addonMu.Unlock()
	a.refreshUI()

	var err error
	if rel.ZipURL == "" {
		cctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		rel, err = addon.Latest(cctx, addonHTTP)
		cancel()
	}
	if err == nil {
		err = addon.Install(a.ctx, addonHTTP, installDir, rel)
	}

	a.addonMu.Lock()
	delete(a.addonBusy, installDir)
	if err != nil {
		a.addonErr[installDir] = addonErrKey(err)
	} else {
		a.addonRelease = rel
	}
	a.addonMu.Unlock()
	if err != nil {
		a.logger.Error("install guild addon", "dir", installDir, "err", err)
		a.notify("Chronicle Sidekick", a.t("dialog.addonFailed", a.t(addonErrKey(err))))
	} else {
		a.logger.Info("installed guild addon", "dir", installDir, "version", rel.Version)
		a.notify("Chronicle Sidekick", a.t("dialog.addonDone", rel.Version, installDir))
		// The install replaced the addon folder; write LootSync.lua into the new one.
		a.SyncGuild()
	}
	a.refreshUI()
}

func addonErrKey(err error) string {
	switch {
	case errors.Is(err, addon.ErrDevFolder):
		return "addon.errDev"
	case errors.Is(err, addon.ErrNoZip):
		return "addon.errNoZip"
	case errors.Is(err, addon.ErrBadZip):
		return "addon.errBadZip"
	case errors.Is(err, addon.ErrTooLarge):
		return "addon.errTooLarge"
	}
	return "addon.errOther"
}
