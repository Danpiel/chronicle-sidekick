package wowdir

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// pb encodes protobuf fields for the product.db tests.
type pb []byte

func (b pb) varint(v uint64) pb {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

func (b pb) bytes(num uint64, data []byte) pb {
	b = b.varint(num<<3 | 2)
	b = b.varint(uint64(len(data)))
	return append(b, data...)
}

func (b pb) str(num uint64, s string) pb { return b.bytes(num, []byte(s)) }

func (b pb) num(num, v uint64) pb { return b.varint(num << 3).varint(v) }

// productInstall is one ProductInstall message: uid, product code and
// settings with the install path.
func productInstall(uid, product, path string) []byte {
	settings := pb(nil).str(1, path).str(2, "enUS").num(3, 1)
	return pb(nil).str(1, uid).str(2, product).bytes(3, settings).bytes(4, pb(nil).num(1, 2))
}

func TestProductDBInstallPaths(t *testing.T) {
	t.Parallel()
	db := pb(nil).
		bytes(1, productInstall("wow_forever", "wowf", "E:/World of Warcraft")).
		bytes(1, productInstall("wow", "wow", "D:/Games/World of Warcraft")).
		bytes(1, productInstall("w3", "w3", "C:/Program Files/Warcraft III")).
		bytes(1, productInstall("battle.net", "bna", "C:/Program Files (x86)/Battle.net")).
		bytes(2, []byte{0x08, 0x01}). // some other top-level message
		num(3, 7)
	require.Equal(t, []string{"E:/World of Warcraft", "D:/Games/World of Warcraft"}, productDBInstallPaths(db))

	t.Run("fallback", func(t *testing.T) {
		t.Parallel()
		// A file that does not parse: the length-prefixed WoW paths still count.
		var raw []byte
		raw = append(raw, 0xff, 0xff, 0xff) // broken header
		raw = append(raw, 0x12, byte(len("F:/World of Warcraft")))
		raw = append(raw, "F:/World of Warcraft"...)
		raw = append(raw, 0x12, byte(len("C:/Games/Diablo IV")))
		raw = append(raw, "C:/Games/Diablo IV"...)
		long := "G:/Very long folder name/" + strings.Repeat("x", 120) + "/World of Warcraft"
		raw = append(raw, 0x12, byte(len(long)&0x7f|0x80), byte(len(long)>>7))
		raw = append(raw, long...)
		raw = append(raw, 0x12, 50) // claims more than is left
		raw = append(raw, "H:/World of Warcraft"...)
		require.Equal(t, []string{"F:/World of Warcraft", long}, productDBInstallPaths(raw))
	})

	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, productDBInstallPaths(nil))
		require.Empty(t, productDBInstallPaths([]byte("not a product db")))
	})
}

func TestIsClientExe(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Wow.exe", "WoW.exe", "WowB.exe", "WowT.exe", "WowClassic.exe", "WowClassicT.exe", "Wow-64.exe", "WOW-64.EXE"} {
		require.True(t, isClientExe(name), name)
	}
	for _, name := range []string{"WowUp.exe", "WowUp-CF.exe", "WowUpCF.exe", "Battle.net.exe", "Agent.exe", "wow.exe.bak", "Wow", "Wow 2.exe", "MyWow.exe", "Warcraft III.exe"} {
		require.False(t, isClientExe(name), name)
	}
}

func TestDriveCandidates(t *testing.T) {
	t.Parallel()
	drive := filepath.FromSlash("/mnt/e/")
	if runtime.GOOS == "windows" {
		drive = `E:\`
	}
	got := driveCandidates(drive)
	require.Contains(t, got, filepath.Join(drive, "World of Warcraft"))
	require.Contains(t, got, filepath.Join(drive, "Games", "World of Warcraft"))
	require.Contains(t, got, filepath.Join(drive, "Program Files (x86)", "World of Warcraft"))
	for _, p := range got {
		require.Equal(t, "World of Warcraft", filepath.Base(p))
		require.Equal(t, filepath.Clean(p), p)
	}
}

func TestWithParent(t *testing.T) {
	t.Parallel()
	require.Nil(t, withParent(""))
	require.Nil(t, withParent("   "))
	dir := filepath.Join(t.TempDir(), "World of Warcraft", "_forever_")
	require.Equal(t, []string{dir, filepath.Dir(dir)}, withParent(" "+dir+string(filepath.Separator)+" "))

	// A drive or file system root is never added as a parent.
	top := filepath.FromSlash("/World of Warcraft")
	if runtime.GOOS == "windows" {
		top = `E:\World of Warcraft`
		require.Equal(t, []string{`E:\`}, withParent(`E:\`))
	}
	require.Equal(t, []string{top}, withParent(top))
}

func TestDedupeRoots(t *testing.T) {
	t.Parallel()
	a := filepath.Join(t.TempDir(), "World of Warcraft")
	b := filepath.Join(t.TempDir(), "Games", "World of Warcraft")
	got := dedupeRoots([]string{"", a, a + string(filepath.Separator), b, filepath.Join(a, "_forever_", ".."), a})
	require.Equal(t, []string{a, b}, got)

	if runtime.GOOS == "windows" {
		require.Equal(t, []string{`E:\World of Warcraft`}, dedupeRoots([]string{`E:\World of Warcraft`, `e:\world of warcraft`, `E:\WORLD OF WARCRAFT\`}))
	}
}
