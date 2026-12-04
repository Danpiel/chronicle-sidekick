<div align="center">
  <a href="https://chronicleclassic.com">
    <img src="branding/SidekickLogo.png" alt="Chronicle Sidekick logo" width="160">
  </a>
  <h1>Chronicle Sidekick</h1>
  <p>A small tray app that sends Classic World of Warcraft combat logs to the right Chronicle community.</p>
  <p>
    <a href="https://chronicleclassic.com">Chronicle</a> ·
    <a href="https://github.com/Danpiel/chronicle-sidekick/releases/latest">Download</a> ·
    <a href="https://github.com/Emyrk/chronicle-sidekick">Upstream</a> ·
    <a href="https://github.com/Emyrk/chronicle">Chronicle source</a>
  </p>
</div>

> **This is the Chain Reaction fork** of [Emyrk/chronicle-sidekick](https://github.com/Emyrk/chronicle-sidekick).
> Combat logs still go to Chronicle; on top of that the fork carries raid loot between the guild site
> [cr.danpiel.net](https://cr.danpiel.net) and the WoW Forever addon
> [Danpiel/ChronicleCompanionForever](https://github.com/Danpiel/ChronicleCompanionForever) (see
> [Chain Reaction loot](#chain-reaction-loot)). Releases are Windows and Linux only, signed with the fork's own
> update key: the fork updates itself from its own releases, never from upstream's.

Sidekick runs on macOS, Windows, and Linux. It starts at login by default and automatically uploads supported combat logs after WoW exits. You can disable start-at-login from the tray menu and manage automatic uploads through **View Settings…**. Each folder's `realmlist.wtf` routes its logs to the correct Chronicle site, using one Chronicle sign-in across all supported communities.

| WoW client | Combat logs | Communities |
| --- | --- | --- |
| WoW Forever | `Logs/WoWCombatLog.txt` and unique logs | Configured Blizzard client |
| Vanilla 1.12a | `CustomData/Chronicle_<character>.txt` | OctoWoW, CapyCraft, VanillaPlus, Kronos |
| Classic 1.14.2 through HermesProxy | `Logs/WoWCombatLog.txt` | Configured proxy server |
| TBC 2.4.3 | `Logs/WoWCombatLog.txt` | Moonwell, Crusader Storm |
| Wrath 3.3.5a | `Logs/WoWCombatLog.txt` | ChromieCraft, Warmane |

Legacy `realmlist.wtf` locations beside `Wow.exe` and under `Data/<locale>/` are supported.

## Downloads

GitHub Releases provides both installed and portable options:

- **Windows:** per-user setup executables for x64 and ARM64, plus standalone executables.
- **macOS:** a drag-to-Applications DMG, plus the zipped universal app used by automatic updates.
- **Linux:** portable tarballs for x64 and ARM64.

## Linux with Wine or Proton

Run the native Linux Sidekick build. If automatic detection misses a launcher-managed
installation, use **Add WoW folder…** and select the directory containing `WoW.exe`.
Sidekick resolves Wine and Proton game paths using the running process's
`WINEPREFIX` and `dosdevices` drive mappings, so each running client stays associated
with its own configured installation. Sidekick needs permission to read the game's
process information and read and write files in the game directory.

## ChronicleCompanion RPC

Vanilla 1.12a ChronicleCompanion can request an immutable combat-log upload
through Sidekick's versioned local file RPC. The initial RPC surface exposes only
`combat_log.upload`. See [the addon-facing RPC v1 contract](docs/chronicle-companion-rpc-v1.md)
for exact filenames, TSV records, retry behavior, processing states, and instance
links.

## Chain Reaction loot

For the guild Chain Reaction, Sidekick also carries raid loot between the guild site
[cr.danpiel.net](https://cr.danpiel.net) and the WoW Forever addon ChronicleCompanionForever.
While connected it fetches the site's soft and hard reserves every minute and writes them to
`Interface/AddOns/ChronicleCompanionForever/LootSync.lua` in every configured Forever folder that has
the addon, and uploads the awards the addon saves in `WTF/Account/*/SavedVariables/ChronicleCompanionForever.lua`.
The guild master and officers connect from the tray's **Лут Chain Reaction** submenu; this sign-in is
separate from Chronicle's. `-loot-server` or `CR_LOOT_URL` points it at another site for development.
See [the loot sync contract](docs/cr-loot-sync.md) for the endpoints and file formats.

## Development

```sh
go test ./...
go build ./...
```

macOS requires the Xcode command-line tools and the pinned Sparkle framework:

```sh
sparkle_dir="$(scripts/setup-sparkle.sh)"
SPARKLE_DIR="$sparkle_dir" \
  CGO_CFLAGS="-F$sparkle_dir" \
  CGO_LDFLAGS="-F$sparkle_dir -Wl,-rpath,@executable_path/../Frameworks" \
  go build .
```

Windows and Linux builds use `CGO_ENABLED=0`.

## Releases

Push a semantic version tag such as `v0.1.0`. GitHub Actions tests and publishes the macOS ZIP and DMG, Windows portable and setup executables, Linux tarballs, signed checksums, and the Sparkle appcast.

Production releases require `UPDATE_SIGNING_KEY` and `SPARKLE_PRIVATE_ED_KEY` in GitHub Actions. Keep encrypted offline backups. Losing either private key prevents normal update-key rotation.

The macOS app is ad-hoc signed, not notarized, so Gatekeeper may warn on the first manual installation.
