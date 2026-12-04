package crloot

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// AddonFolder is the WoW Forever addon that carries the loot module.
const AddonFolder = "ChronicleCompanionForever"

// LootSyncFile is the addon file Sidekick rewrites with the site's reserves.
const LootSyncFile = "LootSync.lua"

const shaPrefix = "-- sha256:"

// SyncResponse is the answer of GET /api/loot/sync.
type SyncResponse struct {
	Version   int64  `json:"version"`
	Site      string `json:"site"`
	Guild     string `json:"guild"`
	Generated int64  `json:"generated"`
	Raids     []Raid `json:"raids"`
}

// Raid is one raid the site offers for reserves.
type Raid struct {
	ID       int64           `json:"id"`
	Title    string          `json:"title"`
	Zone     int64           `json:"zone"`
	Instance int64           `json:"instance"`
	ZoneName string          `json:"zoneName"`
	Starts   int64           `json:"starts"`
	Status   string          `json:"status"`
	SR       int64           `json:"sr"`
	Reserves []Reserve       `json:"reserves"`
	Hard     []HardReserve   `json:"hard"`
	Awards   []SiteAward     `json:"awards"`
	Items    map[string]Item `json:"items"`
}

// Reserve is one soft reserve.
type Reserve struct {
	Item int64  `json:"item"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// HardReserve is an item the raid keeps out of rolls.
type HardReserve struct {
	Item int64  `json:"item"`
	Note string `json:"note"`
}

// SiteAward is an award the site already has, for the +1 counts.
type SiteAward struct {
	UID  string `json:"uid"`
	Item int64  `json:"item"`
	Name string `json:"name"`
	Slug string `json:"slug"`
	Kind string `json:"kind"`
	At   int64  `json:"at"`
}

// Item names an item the raid's lists mention.
type Item struct {
	Name    string `json:"name"`
	Quality int64  `json:"quality"`
}

// normalized returns the raids with absent lists as empty ones, so a missing
// and an empty list hash and render the same.
func normalizedRaids(raids []Raid) []Raid {
	out := make([]Raid, len(raids))
	for i, r := range raids {
		if r.Reserves == nil {
			r.Reserves = []Reserve{}
		}
		if r.Hard == nil {
			r.Hard = []HardReserve{}
		}
		if r.Awards == nil {
			r.Awards = []SiteAward{}
		}
		if r.Items == nil {
			r.Items = map[string]Item{}
		}
		out[i] = r
	}
	return out
}

// RaidsSHA256 is the hex SHA-256 of the canonical raids JSON: the raids as
// compact JSON in the contract's field order, object keys of items sorted,
// absent lists as [] and {}, and no HTML escaping.
func RaidsSHA256(raids []Raid) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(normalizedRaids(raids)) // plain structs always encode
	sum := sha256.Sum256(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
	return hex.EncodeToString(sum[:])
}

// RenderLootSync returns LootSync.lua for a sync answer from server, and the
// hash written on its sha256 line.
func RenderLootSync(server string, sync *SyncResponse) ([]byte, string) {
	sum := RaidsSHA256(sync.Raids)
	var b strings.Builder
	b.WriteString("-- Chronicle Sidekick: Chain Reaction loot from " + commentText(server) + ". Do not edit: Sidekick rewrites it.\n")
	b.WriteString(shaPrefix + sum + "\n")
	b.WriteString("ChronicleLootSync = {\n")
	fmt.Fprintf(&b, "\tversion = %d,\n", sync.Version)
	fmt.Fprintf(&b, "\tsite = %s,\n", luaString(sync.Site))
	fmt.Fprintf(&b, "\tguild = %s,\n", luaString(sync.Guild))
	fmt.Fprintf(&b, "\tgenerated = %d,\n", sync.Generated)
	if len(sync.Raids) == 0 {
		b.WriteString("\traids = {},\n")
	} else {
		b.WriteString("\traids = {\n")
		for _, r := range normalizedRaids(sync.Raids) {
			writeRaid(&b, r)
		}
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	return []byte(b.String()), sum
}

func writeRaid(b *strings.Builder, r Raid) {
	b.WriteString("\t\t{\n")
	fmt.Fprintf(b, "\t\t\tid = %d, title = %s, zone = %d, instance = %d, zoneName = %s,\n",
		r.ID, luaString(r.Title), r.Zone, r.Instance, luaString(r.ZoneName))
	fmt.Fprintf(b, "\t\t\tstarts = %d, status = %s, sr = %d,\n", r.Starts, luaString(r.Status), r.SR)

	reserves := make([]string, len(r.Reserves))
	for i, x := range r.Reserves {
		reserves[i] = fmt.Sprintf("{ item = %d, name = %s, slug = %s }", x.Item, luaString(x.Name), luaString(x.Slug))
	}
	b.WriteString("\t\t\treserves = " + luaList(reserves) + ",\n")

	hard := make([]string, len(r.Hard))
	for i, x := range r.Hard {
		hard[i] = fmt.Sprintf("{ item = %d, note = %s }", x.Item, luaString(x.Note))
	}
	b.WriteString("\t\t\thard = " + luaList(hard) + ",\n")

	awards := make([]string, len(r.Awards))
	for i, x := range r.Awards {
		awards[i] = fmt.Sprintf("{ uid = %s, item = %d, name = %s, slug = %s, kind = %s, at = %d }",
			luaString(x.UID), x.Item, luaString(x.Name), luaString(x.Slug), luaString(x.Kind), x.At)
	}
	b.WriteString("\t\t\tawards = " + luaList(awards) + ",\n")

	// Item ids are numeric keys, in ascending order. A key that is not an
	// integer (the contract has none) stays a string key, after the numbers.
	type itemKey struct {
		id      int64
		numeric bool
		raw     string
	}
	keys := make([]itemKey, 0, len(r.Items))
	for raw := range r.Items {
		id, err := strconv.ParseInt(raw, 10, 64)
		keys = append(keys, itemKey{id: id, numeric: err == nil, raw: raw})
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].numeric != keys[j].numeric {
			return keys[i].numeric
		}
		if keys[i].numeric && keys[i].id != keys[j].id {
			return keys[i].id < keys[j].id
		}
		return keys[i].raw < keys[j].raw
	})
	items := make([]string, len(keys))
	for i, k := range keys {
		key := "[" + luaString(k.raw) + "]"
		if k.numeric {
			key = "[" + strconv.FormatInt(k.id, 10) + "]"
		}
		it := r.Items[k.raw]
		items[i] = fmt.Sprintf("%s = { name = %s, quality = %d }", key, luaString(it.Name), it.Quality)
	}
	b.WriteString("\t\t\titems = " + luaList(items) + ",\n")
	b.WriteString("\t\t},\n")
}

func luaList(entries []string) string {
	if len(entries) == 0 {
		return "{}"
	}
	return "{ " + strings.Join(entries, ", ") + " }"
}

// luaString quotes s as a Lua literal: \\, \", \n and \r escaped, every other
// control byte as a three-digit \ddd, and UTF-8 passed through unchanged.
func luaString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\':
			b.WriteString(`\\`)
		case c == '"':
			b.WriteString(`\"`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, `\%03d`, c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// commentText keeps a value on its comment line.
func commentText(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// LootSyncPath is where an install's addon reads the site's reserves.
func LootSyncPath(installDir string) string {
	return filepath.Join(installDir, "Interface", "AddOns", AddonFolder, LootSyncFile)
}

// WriteLootSync replaces the install's LootSync.lua with content when the
// addon folder exists and the file's sha256 line differs from sum. It reports
// whether the file was written; a missing addon folder is not an error.
func WriteLootSync(installDir string, content []byte, sum string) (bool, error) {
	path := LootSyncPath(installDir)
	dir := filepath.Dir(path)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return false, nil
	}
	if existing, err := os.ReadFile(path); err == nil && fileSHA(existing) == sum {
		return false, nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	tmp, err := os.CreateTemp(dir, ".LootSync-*.tmp")
	if err != nil {
		return false, err
	}
	tmpPath := tmp.Name()
	_, err = tmp.Write(content)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmpPath, path)
	}
	if err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}
	return true, nil
}

// fileSHA returns the hash on a LootSync.lua's sha256 line, or "".
func fileSHA(content []byte) string {
	for i, line := range strings.SplitN(string(content), "\n", 4) {
		if i == 3 {
			break
		}
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, shaPrefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, shaPrefix))
		}
	}
	return ""
}
