package crloot

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// contractSamples returns the sync answer and the LootSync.lua of docs/cr-loot-sync.md.
func contractSamples(t *testing.T) (*SyncResponse, string) {
	t.Helper()
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "cr-loot-sync.md"))
	require.NoError(t, err)
	text := string(doc)
	jsonBlock := regexp.MustCompile("(?s)```json\n(\\{\n  \"version\": 1,.*?)```").FindStringSubmatch(text)
	require.Len(t, jsonBlock, 2, "sync answer sample")
	luaBlock := regexp.MustCompile("(?s)```lua\n(-- Chronicle Sidekick:.*?)```").FindStringSubmatch(text)
	require.Len(t, luaBlock, 2, "LootSync.lua sample")
	var sync SyncResponse
	require.NoError(t, json.Unmarshal([]byte(jsonBlock[1]), &sync))
	return &sync, luaBlock[1]
}

// guildEvents is the events sample of docs/cr-guild-sync.md.
func guildEvents() []Event {
	return []Event{{ID: "raid-12", Title: "Огненные Недра", Starts: 1796420700, Kind: "raid", ZoneName: "Огненные Недра",
		Signups: 18, URL: "https://cr.danpiel.net/loot/12", Calendar: false}}
}

// runLua runs script with lua5.1 when it is installed, so the game's Lua
// reads the file too. It reports whether it ran.
func runLua(t *testing.T, script string) bool {
	t.Helper()
	lua, err := exec.LookPath("lua5.1")
	if err != nil {
		t.Log("lua5.1 not installed; skipping the Lua check")
		return false
	}
	path := filepath.Join(t.TempDir(), "check.lua")
	require.NoError(t, os.WriteFile(path, []byte(script), 0o644))
	out, err := exec.Command(lua, path).CombinedOutput()
	require.NoError(t, err, string(out))
	require.Equal(t, "ok\n", string(out))
	return true
}

func TestRenderLootSyncMatchesContract(t *testing.T) {
	t.Parallel()
	sync, want := contractSamples(t)
	got, sum := RenderLootSync("https://cr.danpiel.net", sync, AllFeatures())
	require.Regexp(t, "^[0-9a-f]{64}$", sum)
	want = strings.Replace(want, "-- sha256:<hex of the canonical raids JSON>", "-- sha256:"+sum, 1)
	// cr-guild-sync.md adds the switches after generated and the events after the raids.
	want = strings.Replace(want, "\tgenerated = 1764850000,\n",
		"\tgenerated = 1764850000,\n\tfeatures = { loot = true, roster = true, bank = true, calendar = true, events = true },\n", 1)
	want = strings.TrimSuffix(want, "}\n") + "\tevents = {},\n}\n"
	require.Equal(t, want, string(got))
	require.NotContains(t, string(got), "\r")
	require.False(t, strings.HasPrefix(string(got), "\xef\xbb\xbf"))

	// The file is Lua data the decoder (and so the game) reads back.
	globals, err := DecodeSavedVariables(got)
	require.NoError(t, err)
	raid := globals["ChronicleLootSync"].(*Table).Get("raids").(*Table).Get(1).(*Table)
	require.Equal(t, "Огненные Недра", raid.Get("zoneName"))
	require.Equal(t, "Choker of the Fire Lord", raid.Get("items").(*Table).Get(18814).(*Table).Get("name"))
}

func TestRenderLootSyncEventsAndFeatures(t *testing.T) {
	t.Parallel()
	sync, _ := contractSamples(t)
	sync.Events = guildEvents()
	got, sum := RenderLootSync("https://cr.danpiel.net", sync, AllFeatures())
	text := string(got)
	require.Contains(t, text, "\tfeatures = { loot = true, roster = true, bank = true, calendar = true, events = true },\n\traids = {\n")
	require.True(t, strings.HasSuffix(text, "\t},\n"+
		"\tevents = {\n"+
		"\t\t{ id = \"raid-12\", title = \"Огненные Недра\", starts = 1796420700, kind = \"raid\", zoneName = \"Огненные Недра\",\n"+
		"\t\t  signups = 18, url = \"https://cr.danpiel.net/loot/12\", calendar = false },\n"+
		"\t},\n}\n"), text)
	require.Equal(t, sum, fileSHA(got))

	globals, err := DecodeSavedVariables(got)
	require.NoError(t, err)
	root := globals["ChronicleLootSync"].(*Table)
	event := root.Get("events").(*Table).Get(1).(*Table)
	require.Equal(t, "raid-12", event.Get("id"))
	require.Equal(t, false, event.Get("calendar"))
	require.Equal(t, 18.0, event.Get("signups"))
	require.Equal(t, true, root.Get("features").(*Table).Get("bank"))

	path := filepath.Join(t.TempDir(), LootSyncFile)
	require.NoError(t, os.WriteFile(path, got, 0o644))
	runLua(t, "dofile("+luaString(path)+")\n"+`local s = ChronicleLootSync
assert(s.version == 1 and s.guild == "Chain Reaction")
assert(s.features.loot == true and s.features.roster == true and s.features.bank == true)
assert(s.features.calendar == true and s.features.events == true)
assert(#s.raids == 1 and s.raids[1].items[18814].name == "Choker of the Fire Lord")
assert(s.raids[1].reserves[1].name == "Тошка" and s.raids[1].awards[1].uid == "site-17")
assert(#s.events == 1 and s.events[1].id == "raid-12" and s.events[1].title == "Огненные Недра")
assert(s.events[1].starts == 1796420700 and s.events[1].signups == 18 and s.events[1].calendar == false)
print("ok")
`)

	// Switched off: no raids, no events, the switches say so; Lua reads it.
	off := Features{Roster: true}
	got, offSum := RenderLootSync("https://cr.danpiel.net", sync, off)
	require.NotEqual(t, sum, offSum)
	require.Contains(t, string(got),
		"\tfeatures = { loot = false, roster = true, bank = false, calendar = false, events = false },\n\traids = {},\n\tevents = {},\n}\n")
	require.Equal(t, offSum, LootSyncSHA256(nil, nil, off))
	require.NoError(t, os.WriteFile(path, got, 0o644))
	runLua(t, "dofile("+luaString(path)+")\n"+`local s = ChronicleLootSync
assert(s.features.loot == false and s.features.roster == true and s.features.events == false)
assert(next(s.raids) == nil and next(s.events) == nil)
print("ok")
`)
}

func TestRenderLootSyncEmptyAndEscaped(t *testing.T) {
	t.Parallel()
	got, sum := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Site: "https://cr.danpiel.net", Guild: "Chain Reaction", Generated: 5}, AllFeatures())
	require.Contains(t, string(got), "\traids = {},\n\tevents = {},\n")
	require.Equal(t, sum, LootSyncSHA256([]Raid{}, []Event{}, AllFeatures()), "absent and empty lists are the same answer")

	raid := Raid{
		ID: 1, Title: "q\"b\\s\nr\r\tz\x7f", ZoneName: "Наксрамас",
		Reserves: []Reserve{{Item: 1, Name: "А"}, {Item: 2, Name: "Б", Slug: "б"}},
		Items:    map[string]Item{"20": {Name: "b"}, "3": {Name: "a"}, "x]": {Name: "odd"}},
	}
	event := Event{ID: "raid-1", Title: "a\"b\n", URL: "https://x/\\"}
	got, _ = RenderLootSync("https://cr.danpiel.net\n", &SyncResponse{Version: 1, Raids: []Raid{raid}, Events: []Event{event}}, AllFeatures())
	text := string(got)
	require.Contains(t, text, `title = "q\"b\\s\nr\r\009z\127"`)
	require.Contains(t, text, `reserves = { { item = 1, name = "А", slug = "" }, { item = 2, name = "Б", slug = "б" } },`)
	require.Contains(t, text, "\t\t\thard = {},\n\t\t\tawards = {},\n")
	require.Contains(t, text, `items = { [3] = { name = "a", quality = 0 }, [20] = { name = "b", quality = 0 }, ["x]"] = { name = "odd", quality = 0 } },`)
	require.True(t, strings.HasPrefix(text, "-- Chronicle Sidekick: Chain Reaction loot from https://cr.danpiel.net. Do not edit"))

	globals, err := DecodeSavedVariables(got)
	require.NoError(t, err)
	root := globals["ChronicleLootSync"].(*Table)
	decoded := root.Get("raids").(*Table).Get(1).(*Table)
	require.Equal(t, raid.Title, decoded.Get("title"), "escapes round-trip")
	decodedEvent := root.Get("events").(*Table).Get(1).(*Table)
	require.Equal(t, event.Title, decodedEvent.Get("title"))
	require.Equal(t, event.URL, decodedEvent.Get("url"))
}

func TestLootSyncSHA256(t *testing.T) {
	t.Parallel()
	all := AllFeatures()
	a := []Raid{{ID: 1, Items: map[string]Item{"1": {Name: "x"}, "2": {Name: "y"}}}}
	b := []Raid{{ID: 1, Items: map[string]Item{"2": {Name: "y"}, "1": {Name: "x"}}, Reserves: []Reserve{}}}
	require.Equal(t, LootSyncSHA256(a, nil, all), LootSyncSHA256(b, []Event{}, all), "map order and nil lists do not matter")
	c := []Raid{{ID: 1, Items: map[string]Item{"1": {Name: "x"}, "2": {Name: "z"}}}}
	require.NotEqual(t, LootSyncSHA256(a, nil, all), LootSyncSHA256(c, nil, all))
	require.NotEqual(t, LootSyncSHA256(a, nil, all), LootSyncSHA256(a, guildEvents(), all), "events are covered")
	noBank := all
	noBank.Bank = false
	require.NotEqual(t, LootSyncSHA256(a, nil, all), LootSyncSHA256(a, nil, noBank), "the switches are covered")

	// The header is not part of the hash: a new "generated" alone does not rewrite the file.
	_, s1 := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Generated: 1, Raids: a}, all)
	_, s2 := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Generated: 2, Raids: a}, all)
	require.Equal(t, s1, s2)
	// A switched-off part is not covered: its changes do not rewrite the file.
	off := Features{Events: true}
	_, s3 := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Raids: a}, off)
	_, s4 := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Raids: c}, off)
	require.Equal(t, s3, s4)
}

func TestWriteLootSync(t *testing.T) {
	t.Parallel()
	install := t.TempDir()
	content, sum := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Raids: []Raid{{ID: 1}}}, AllFeatures())

	written, err := WriteLootSync(install, content, sum)
	require.NoError(t, err)
	require.False(t, written, "no addon folder, no file")
	_, err = os.Stat(LootSyncPath(install))
	require.ErrorIs(t, err, os.ErrNotExist)

	addon := filepath.Join(install, "Interface", "AddOns", AddonFolder)
	require.NoError(t, os.MkdirAll(addon, 0o755))
	require.NoError(t, os.WriteFile(LootSyncPath(install), []byte("-- stub shipped with the addon\n"), 0o644))

	written, err = WriteLootSync(install, content, sum)
	require.NoError(t, err)
	require.True(t, written)
	got, err := os.ReadFile(LootSyncPath(install))
	require.NoError(t, err)
	require.Equal(t, content, got)

	// Unchanged: the file is not touched.
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	require.NoError(t, os.Chtimes(LootSyncPath(install), old, old))
	written, err = WriteLootSync(install, content, sum)
	require.NoError(t, err)
	require.False(t, written)
	info, err := os.Stat(LootSyncPath(install))
	require.NoError(t, err)
	require.True(t, info.ModTime().Equal(old))

	// Changed raids replace it; no temporary file is left behind.
	next, nextSum := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Raids: []Raid{{ID: 2}}}, AllFeatures())
	written, err = WriteLootSync(install, next, nextSum)
	require.NoError(t, err)
	require.True(t, written)
	got, err = os.ReadFile(LootSyncPath(install))
	require.NoError(t, err)
	require.Equal(t, next, got)
	entries, err := os.ReadDir(addon)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}
