package wowdir

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// productDBInstallPaths returns the WoW install folders in Battle.net's
// product.db (C:\ProgramData\Battle.net\Agent\product.db, protobuf): every
// product install whose product code starts with "wow" (wow, wowt,
// wow_classic, wowf, …) and its install path. When the file cannot be read
// that way it falls back to the length-prefixed path strings in it that name
// World of Warcraft.
func productDBInstallPaths(data []byte) []string {
	var out []string
	if top, ok := pbFields(data); ok {
		for _, install := range top {
			if install.num != 1 || install.wire != 2 {
				continue
			}
			fields, ok := pbFields(install.data)
			if !ok {
				continue
			}
			var product, path string
			for _, f := range fields {
				switch {
				case f.num == 2 && f.wire == 2:
					product = string(f.data)
				case f.num == 3 && f.wire == 2:
					if settings, ok := pbFields(f.data); ok {
						for _, s := range settings {
							if s.num == 1 && s.wire == 2 {
								path = string(s.data)
							}
						}
					}
				}
			}
			if strings.HasPrefix(strings.ToLower(product), "wow") && path != "" && utf8.ValidString(path) {
				out = append(out, path)
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, path := range productDBPathStrings(data) {
		if strings.Contains(strings.ToLower(path), "world of warcraft") {
			out = append(out, path)
		}
	}
	return out
}

var drivePath = regexp.MustCompile(`[A-Za-z]:[\\/]`)

// productDBPathStrings extracts the drive paths of a protobuf blob by the
// length prefix in front of each.
func productDBPathStrings(data []byte) []string {
	var out []string
	for _, loc := range drivePath.FindAllIndex(data, -1) {
		start := loc[0]
		if start < 1 || data[start-1] >= 0x80 {
			continue
		}
		// A one-byte length, or the last byte of a two-byte one (128 and up).
		n := int(data[start-1])
		if start >= 2 && data[start-2] >= 0x80 && n > 0 {
			if long := int(data[start-2]&0x7f) | n<<7; start+long <= len(data) {
				n = long
			}
		}
		if n < 3 || start+n > len(data) {
			continue
		}
		s := data[start : start+n]
		if utf8.Valid(s) && !bytes.ContainsFunc(s, func(r rune) bool { return r < 0x20 }) {
			out = append(out, string(s))
		}
	}
	return out
}

// pbField is one protobuf field: its number, wire type and, for
// length-delimited fields, its bytes.
type pbField struct {
	num  uint64
	wire uint64
	data []byte
}

// pbFields splits a protobuf message into its fields; ok is false when it is
// not one.
func pbFields(b []byte) ([]pbField, bool) {
	var out []pbField
	for len(b) > 0 {
		key, n := pbVarint(b)
		if n == 0 {
			return nil, false
		}
		b = b[n:]
		f := pbField{num: key >> 3, wire: key & 7}
		if f.num == 0 {
			return nil, false
		}
		switch f.wire {
		case 0:
			if _, n = pbVarint(b); n == 0 {
				return nil, false
			}
			b = b[n:]
		case 1:
			if len(b) < 8 {
				return nil, false
			}
			b = b[8:]
		case 2:
			size, n := pbVarint(b)
			if n == 0 || size > uint64(len(b)-n) {
				return nil, false
			}
			f.data = b[n : n+int(size)]
			b = b[n+int(size):]
		case 5:
			if len(b) < 4 {
				return nil, false
			}
			b = b[4:]
		default:
			return nil, false
		}
		out = append(out, f)
	}
	return out, true
}

// pbVarint decodes a varint; n is 0 when there is none.
func pbVarint(b []byte) (v uint64, n int) {
	for i := 0; i < len(b) && i < 10; i++ {
		v |= uint64(b[i]&0x7f) << (7 * i)
		if b[i] < 0x80 {
			return v, i + 1
		}
	}
	return 0, 0
}

// clientExe matches WoW client executables: Wow.exe, WowB.exe, WowT.exe,
// WowClassic.exe, WowClassicT.exe, Wow-64.exe, WoW.exe of a legacy client.
var clientExe = regexp.MustCompile(`^wow[a-z]*(-64)?\.exe$`)

func isClientExe(name string) bool {
	lower := strings.ToLower(name)
	return clientExe.MatchString(lower) && !strings.HasPrefix(lower, "wowup") // the WowUp addon manager
}

// driveCandidates are the usual WoW folders on a drive root such as `E:\`.
func driveCandidates(drive string) []string {
	var out []string
	for _, rel := range [][]string{
		{"World of Warcraft"},
		{"Games", "World of Warcraft"},
		{"Program Files (x86)", "World of Warcraft"},
		{"Program Files", "World of Warcraft"},
		{"Blizzard", "World of Warcraft"},
		{"Battle.net", "World of Warcraft"},
		{"Games", "Blizzard", "World of Warcraft"},
	} {
		out = append(out, filepath.Join(append([]string{drive}, rel...)...))
	}
	return out
}
