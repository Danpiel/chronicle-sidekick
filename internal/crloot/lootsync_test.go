package crloot

import (
	"encoding/json"
	"os"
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

func TestRenderLootSyncMatchesContract(t *testing.T) {
	t.Parallel()
	sync, want := contractSamples(t)
	got, sum := RenderLootSync("https://cr.danpiel.net", sync)
	require.Regexp(t, "^[0-9a-f]{64}$", sum)
	want = strings.Replace(want, "-- sha256:<hex of the canonical raids JSON>", "-- sha256:"+sum, 1)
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

func TestRenderLootSyncEmptyAndEscaped(t *testing.T) {
	t.Parallel()
	got, sum := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Site: "https://cr.danpiel.net", Guild: "Chain Reaction", Generated: 5})
	require.Contains(t, string(got), "\traids = {},\n")
	require.Equal(t, sum, RaidsSHA256([]Raid{}), "absent and empty raids are the same answer")

	raid := Raid{
		ID: 1, Title: "q\"b\\s\nr\r\tz\x7f", ZoneName: "Наксрамас",
		Reserves: []Reserve{{Item: 1, Name: "А"}, {Item: 2, Name: "Б", Slug: "б"}},
		Items:    map[string]Item{"20": {Name: "b"}, "3": {Name: "a"}, "x]": {Name: "odd"}},
	}
	got, _ = RenderLootSync("https://cr.danpiel.net\n", &SyncResponse{Version: 1, Raids: []Raid{raid}})
	text := string(got)
	require.Contains(t, text, `title = "q\"b\\s\nr\r\009z\127"`)
	require.Contains(t, text, `reserves = { { item = 1, name = "А", slug = "" }, { item = 2, name = "Б", slug = "б" } },`)
	require.Contains(t, text, "\t\t\thard = {},\n\t\t\tawards = {},\n")
	require.Contains(t, text, `items = { [3] = { name = "a", quality = 0 }, [20] = { name = "b", quality = 0 }, ["x]"] = { name = "odd", quality = 0 } },`)
	require.True(t, strings.HasPrefix(text, "-- Chronicle Sidekick: Chain Reaction loot from https://cr.danpiel.net. Do not edit"))

	globals, err := DecodeSavedVariables(got)
	require.NoError(t, err)
	decoded := globals["ChronicleLootSync"].(*Table).Get("raids").(*Table).Get(1).(*Table)
	require.Equal(t, raid.Title, decoded.Get("title"), "escapes round-trip")
}

func TestRaidsSHA256(t *testing.T) {
	t.Parallel()
	a := []Raid{{ID: 1, Items: map[string]Item{"1": {Name: "x"}, "2": {Name: "y"}}}}
	b := []Raid{{ID: 1, Items: map[string]Item{"2": {Name: "y"}, "1": {Name: "x"}}, Reserves: []Reserve{}}}
	require.Equal(t, RaidsSHA256(a), RaidsSHA256(b), "map order and nil lists do not matter")
	c := []Raid{{ID: 1, Items: map[string]Item{"1": {Name: "x"}, "2": {Name: "z"}}}}
	require.NotEqual(t, RaidsSHA256(a), RaidsSHA256(c))
	// The header is not part of the hash: a new "generated" alone does not rewrite the file.
	_, s1 := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Generated: 1, Raids: a})
	_, s2 := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Generated: 2, Raids: a})
	require.Equal(t, s1, s2)
}

func TestWriteLootSync(t *testing.T) {
	t.Parallel()
	install := t.TempDir()
	content, sum := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Raids: []Raid{{ID: 1}}})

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
	next, nextSum := RenderLootSync("https://cr.danpiel.net", &SyncResponse{Version: 1, Raids: []Raid{{ID: 2}}})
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
