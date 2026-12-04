package crloot

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAwardsFromRealisticSavedVariables(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("testdata/ChronicleCompanionForever.lua")
	require.NoError(t, err)

	globals, err := DecodeSavedVariables(src)
	require.NoError(t, err)
	require.Contains(t, globals, "ChronicleCompanionForeverDB")
	require.NotContains(t, globals, "ChronicleCompanionForeverCharDB", "nil assignments leave no global")
	db := globals["ChronicleCompanionForeverDB"].(*Table)
	players := db.Get("collections").(*Table).Get("scouting").(*Table).Get("Players").(*Table)
	player := players.Get("Player-6929-00633DAF").(*Table)
	require.Equal(t, "Сорокопут-Пламегор", player.Get("Name"))
	require.Equal(t, "Цепная реакция", player.Get("Guilds").(*Table).Get(1))
	require.Equal(t, -0.5, player.Get("X"))
	require.Equal(t, 1.25e-3, player.Get("Y"))
	require.Equal(t, 2, players.Get("Player-6794-00A3DFC0").(*Table).Get("At").(*Table).Len())

	awards, err := AwardsFromSavedVariables(src)
	require.NoError(t, err)
	require.Equal(t, []Award{
		{
			UID: "Player-5826-0A1B2C3D-1764870000-3", Raid: 42, Zone: 2717, Item: 18814,
			ItemName: "Choker of the Fire Lord", Name: "Тошка", Slug: "тошка-фамилия", Kind: "ms", Roll: 87,
			At: 1764870000, By: "Данпиэль", Changed: 1764870000,
		},
		{
			UID: "Player-5826-0A1B2C3D-1764870300-4", Item: 17204, ItemName: "Eye of Sulfuras", Name: "Кексик",
			Kind: "sr", At: 1764870300, By: "Данпиэль", Changed: 1764870450, Deleted: true,
		},
		{
			UID: "Player-5826-0A1B2C3D-1764870600-5", Raid: 42, Zone: 2717, Item: 16901,
			ItemName: `Stormrage Legguards "of" the\Test`, Name: "Ёлка", Slug: "ёлка-зелёная", Kind: "os", Roll: 12,
			At: 1764870600, By: "Данпиэль", Changed: 1764870600,
		},
	}, awards)
}

func TestAwardsNeedTheDB(t *testing.T) {
	t.Parallel()
	_, err := AwardsFromSavedVariables([]byte(""))
	require.ErrorIs(t, err, errNoDB, "an empty file is being written, not a file without awards")
	_, err = AwardsFromSavedVariables([]byte("OtherAddonDB = {}\n"))
	require.ErrorIs(t, err, errNoDB)

	awards, err := AwardsFromSavedVariables([]byte("ChronicleCompanionForeverDB = { [\"loot\"] = { [\"Version\"] = 1 } }"))
	require.NoError(t, err)
	require.Empty(t, awards)

	// Awards keyed by anything, entries that are not tables or lack a Uid.
	awards, err = AwardsFromSavedVariables([]byte(`ChronicleCompanionForeverDB = { loot = { Awards = {
		{ Uid = "a", Item = 1 }, "junk", { Item = 2 }, [7] = { Uid = "b", Item = 3, Roll = 4.6 },
	} } }`))
	require.NoError(t, err)
	require.Equal(t, []Award{{UID: "a", Item: 1}, {UID: "b", Item: 3, Roll: 5}}, awards)
}

func TestDecodeStrings(t *testing.T) {
	t.Parallel()
	src := "s1 = \"q\\\"b\\\\s\\n\\r\\t\\a\\b\\f\\v\\'\"\n" +
		"s2 = 'single \"inner\" \\'q\\''\n" +
		"s3 = \"\\65\\066\\0671\\x41\\x6a\\z   \n   end\"\n" +
		"s4 = \"line\\\nnext\"\n" +
		"s5 = \"\\u{416}\\u{1F600}\"\n" +
		"s6 = [[\nlong \"raw\" \\n]]\n" +
		"s7 = [==[\r\nhas ]] and ]=] inside\r\nend]==]\n" +
		"s8 = \"Тошка-тошка\"\n" +
		"s9 = \"\\0\\255\"\n"
	globals, err := DecodeSavedVariables([]byte(src))
	require.NoError(t, err)
	require.Equal(t, "q\"b\\s\n\r\t\a\b\f\v'", globals["s1"])
	require.Equal(t, `single "inner" 'q'`, globals["s2"])
	require.Equal(t, "ABC1Ajend", globals["s3"])
	require.Equal(t, "line\nnext", globals["s4"])
	require.Equal(t, "Ж😀", globals["s5"])
	require.Equal(t, `long "raw" \n`, globals["s6"])
	require.Equal(t, "has ]] and ]=] inside\nend", globals["s7"])
	require.Equal(t, "Тошка-тошка", globals["s8"])
	require.Equal(t, "\x00\xff", globals["s9"])
}

func TestDecodeNumbers(t *testing.T) {
	t.Parallel()
	globals, err := DecodeSavedVariables([]byte(`N = { 0, -5, 1.5, -2.5E-2, 1e3, .5, 3., 0x1F, 0XfF, -0x10, 0x1p4, 0x.8,
		1764870000, 9007199254740993, math.huge, -math.huge, - 7 }`))
	require.NoError(t, err)
	n := globals["N"].(*Table)
	want := []float64{0, -5, 1.5, -0.025, 1000, 0.5, 3, 31, 255, -16, 16, 0.5, 1764870000, 9007199254740992, math.Inf(1), math.Inf(-1), -7}
	require.Equal(t, len(want), n.Len())
	for i, w := range want {
		require.Equal(t, w, n.Get(i+1), "item %d", i+1)
	}
}

func TestDecodeTablesAndComments(t *testing.T) {
	t.Parallel()
	src := `--[[ a block comment
	over two lines ]] -- ends at the first ]]
-- a line comment
--[==[ a long comment with ]] inside ]==]
A = {
	bare = 1; ["quoted key"] = "v", [3] = "three", [-1] = "minus", [1.5] = "frac", [true] = "yes",
	"first", -- [1]
	"second", -- [2]
	nested = { { {} } },
	gone = nil,
	["x"] = 1, ["x"] = 2,
}; B = true
C = false D = "no separator needed"
`
	globals, err := DecodeSavedVariables([]byte(src))
	require.NoError(t, err)
	a := globals["A"].(*Table)
	require.Equal(t, float64(1), a.Get("bare"))
	require.Equal(t, "v", a.Get("quoted key"))
	require.Equal(t, "first", a.Get(1))
	require.Equal(t, "second", a.Get(2))
	require.Equal(t, "three", a.Get(3))
	require.Equal(t, 3, a.Len())
	require.Equal(t, "minus", a.Get(-1))
	require.Equal(t, "frac", a.Get(1.5))
	require.Equal(t, "yes", a.Get(true))
	require.Nil(t, a.Get("gone"))
	require.Equal(t, float64(2), a.Get("x"))
	require.Equal(t, 0, a.Get("nested").(*Table).Get(1).(*Table).Get(1).(*Table).Len())
	require.Equal(t, []any{"first", "second", "three", float64(1), "v", "minus", "frac", "yes", a.Get("nested"), float64(2)}, a.Values())
	require.Equal(t, true, globals["B"])
	require.Equal(t, false, globals["C"])
	require.Equal(t, "no separator needed", globals["D"])

	// Positional nils still take their index.
	globals, err = DecodeSavedVariables([]byte(`L = { "a", nil, "c" }`))
	require.NoError(t, err)
	l := globals["L"].(*Table)
	require.Equal(t, 1, l.Len())
	require.Equal(t, "c", l.Get(3))
}

func TestDecodeErrors(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"truncated table":       "ChronicleCompanionForeverDB = {\n[\"loot\"] = {\n[\"Awards\"] = {\n{\n[\"Uid\"] = \"a\",\n",
		"truncated string":      `A = "abc`,
		"newline in string":     "A = \"ab\ncd\"",
		"bad escape":            `A = "\q"`,
		"escape too large":      `A = "\300"`,
		"bad hex escape":        `A = "\xZZ"`,
		"unknown identifier":    `A = foo`,
		"function call":         `A = print("x")`,
		"no equals":             `A {}`,
		"comparison":            `A == 1`,
		"keyword global":        `local A = 1`,
		"missing separator":     `A = { 1 2 }`,
		"nil key":               `A = { [nil] = 1 }`,
		"table key":             `A = { [{}] = 1 }`,
		"nan key":               `A = { [nan] = 1 }`,
		"unfinished long":       `A = [[abc`,
		"unfinished comment":    "--[[ never closed\nA = 1",
		"number then letters":   `A = 12abc`,
		"bad exponent":          `A = 1e+`,
		"empty hex":             `A = 0x`,
		"too deep":              "A = " + strings.Repeat("{", maxLuaDepth+1) + strings.Repeat("}", maxLuaDepth+1),
		"missing value":         `A =`,
		"stray closing bracket": `A = ]`,
	} {
		_, err := DecodeSavedVariables([]byte(src))
		require.Error(t, err, name)
	}
}
