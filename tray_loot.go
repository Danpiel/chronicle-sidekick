package main

import (
	"context"

	"fyne.io/systray"

	"github.com/Emyrk/chronicle-sidekick/internal/crloot"
	"github.com/Emyrk/chronicle-sidekick/internal/logformat"
)

// lootMenuItems is the "Лут Chain Reaction" submenu.
type lootMenuItems struct {
	root, status, connect, cancel, disconnect, sync *systray.MenuItem
}

// lootInstallDirs lists the configured WoW Forever folders, where the loot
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

// addLootMenu adds the submenu at the current end of the tray menu.
func (a *app) addLootMenu() *systray.MenuItem {
	if a.loot == nil {
		return nil
	}
	host := a.loot.Host()
	items := &lootMenuItems{root: systray.AddMenuItem("Лут Chain Reaction", "Резервы и награды рейдов Chain Reaction: "+host)}
	items.status = items.root.AddSubMenuItem("Не подключено", "")
	items.status.Disable()
	items.connect = items.root.AddSubMenuItem("Подключить "+host+"…", "Войти на сайт гильдии в браузере (только ГМ и офицеры)")
	items.cancel = items.root.AddSubMenuItem("Отменить подключение", "Прервать вход в браузере и начать заново")
	items.disconnect = items.root.AddSubMenuItem("Отключить "+host, "Забыть вход на сайт гильдии на этом компьютере")
	items.sync = items.root.AddSubMenuItem("Синхронизировать сейчас", "Забрать резервы с сайта и отправить награды")
	a.lootMu.Lock()
	a.lootItems = items
	a.lootMu.Unlock()
	a.renderLoot()
	return items.root
}

// runLoot starts the sync loop and the submenu's click handling.
func (a *app) runLoot(ctx context.Context) {
	a.lootMu.Lock()
	items := a.lootItems
	a.lootMu.Unlock()
	if a.loot == nil || items == nil {
		return
	}
	go a.loot.Run(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-items.connect.ClickedCh:
				go a.loot.Connect(ctx, openURL)
			case <-items.cancel.ClickedCh:
				a.loot.CancelConnect()
			case <-items.disconnect.ClickedCh:
				go a.loot.Disconnect(ctx)
			case <-items.sync.ClickedCh:
				a.loot.SyncNow()
			}
		}
	}()
}

// onLootStatus is crloot's status callback.
func (a *app) onLootStatus(crloot.Status) { a.renderLoot() }

// renderLoot shows the latest status. It reads the status itself, under the
// lock, so updates from different goroutines cannot land out of order.
func (a *app) renderLoot() {
	a.lootMu.Lock()
	defer a.lootMu.Unlock()
	items := a.lootItems
	if items == nil || a.loot == nil {
		return
	}
	st := a.loot.Status()
	items.status.SetTitle(st.Label())
	switch {
	case st.State == crloot.StatePairing:
		items.connect.Hide()
		items.cancel.Show()
		items.disconnect.Hide()
	case st.Connected():
		items.connect.Hide()
		items.cancel.Hide()
		items.disconnect.Show()
	default:
		items.connect.Show()
		items.cancel.Hide()
		items.disconnect.Hide()
	}
	if st.Connected() {
		items.sync.Enable()
	} else {
		items.sync.Disable()
	}
}
