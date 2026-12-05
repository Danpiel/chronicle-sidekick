package addon

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

type zipEntry struct {
	name string
	body string
	mode fs.FileMode
}

func makeZip(t *testing.T, entries ...zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		f, err := w.CreateHeader(h)
		require.NoError(t, err)
		_, err = f.Write([]byte(e.body))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func toc(version string) string {
	return "## Interface: 16001\n## Title: Chronicle Companion Forever\n## Version: " + version + "\n\nChronicleCompanionForever.lua\n"
}

func releaseZip(t *testing.T, version string) []byte {
	return makeZip(t,
		zipEntry{name: Folder + "/"},
		zipEntry{name: Folder + "/" + Folder + ".toc", body: toc(version)},
		zipEntry{name: Folder + "/ChronicleCompanionForever.lua", body: "-- " + version + "\n"},
		zipEntry{name: Folder + "/Media/icon.tga", body: "tga"},
	)
}

// fakeGitHub serves the latest release and its zip.
type fakeGitHub struct {
	srv *httptest.Server
	mu  sync.Mutex
	tag string
	zip []byte
	big int // a body of this many bytes instead of the zip, without Content-Length
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	g := &fakeGitHub{tag: "v1.2.0"}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/Danpiel/ChronicleCompanionForever/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "application/vnd.github+json", r.Header.Get("Accept"))
		require.NotEmpty(t, r.Header.Get("User-Agent"))
		g.mu.Lock()
		defer g.mu.Unlock()
		base := "http://" + r.Host
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": g.tag,
			"html_url": "https://github.com/" + Repo + "/releases/tag/" + g.tag,
			"assets": []map[string]any{
				{"name": "release.json", "browser_download_url": base + "/download/release.json"},
				{"name": "ChronicleCompanionForever-" + g.tag + "-forever.zip", "browser_download_url": base + "/download/addon.zip"},
			},
		})
	})
	mux.HandleFunc("GET /download/addon.zip", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.big > 0 {
			chunk := make([]byte, 1<<20)
			for sent := 0; sent < g.big; sent += len(chunk) {
				if _, err := w.Write(chunk); err != nil {
					return
				}
				w.(http.Flusher).Flush()
			}
			return
		}
		_, _ = w.Write(g.zip)
	})
	g.srv = httptest.NewServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeGitHub) set(fn func(*fakeGitHub)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	fn(g)
}

func (g *fakeGitHub) latest(t *testing.T) Release {
	t.Helper()
	rel, err := LatestFrom(context.Background(), g.srv.Client(), g.srv.URL)
	require.NoError(t, err)
	return rel
}

// wowInstall is a WoW Forever folder, optionally with the addon installed.
func wowInstall(t *testing.T, version string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "Interface", "AddOns", "OtherAddon"), 0o755))
	if version != "" {
		addon := Dir(dir)
		require.NoError(t, os.MkdirAll(addon, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(addon, Folder+".toc"), []byte(toc(version)), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(addon, "LootSync.lua"), []byte("-- written by Sidekick\n"), 0o644))
	}
	return dir
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func TestLatest(t *testing.T) {
	t.Parallel()
	g := newFakeGitHub(t)
	rel := g.latest(t)
	require.Equal(t, Release{
		Version: "1.2.0",
		ZipURL:  g.srv.URL + "/download/addon.zip",
		PageURL: "https://github.com/Danpiel/ChronicleCompanionForever/releases/tag/v1.2.0",
	}, rel)

	_, err := LatestFrom(context.Background(), g.srv.Client(), g.srv.URL+"/missing")
	require.ErrorContains(t, err, "GitHub answered 404")

	noZip := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v2","assets":[{"name":"release.json","browser_download_url":"x"}]}`))
	}))
	defer noZip.Close()
	_, err = LatestFrom(context.Background(), noZip.Client(), noZip.URL)
	require.ErrorIs(t, err, ErrNoZip)
}

func TestFind(t *testing.T) {
	t.Parallel()
	_, ok := Find(wowInstall(t, ""))
	require.False(t, ok)

	dir := wowInstall(t, "1.1.0")
	got, ok := Find(dir)
	require.True(t, ok)
	require.Equal(t, Installed{Version: "1.1.0", Dir: Dir(dir)}, got)

	// A byte order mark and CRLF line ends, as some editors save a .toc.
	require.NoError(t, os.WriteFile(filepath.Join(Dir(dir), Folder+".toc"), []byte("\xef\xbb\xbf## Title: x\r\n##  version :  2.0.1 \r\n"), 0o644))
	got, _ = Find(dir)
	require.Equal(t, "2.0.1", got.Version)

	// A git checkout is a development copy.
	require.NoError(t, os.Mkdir(filepath.Join(Dir(dir), ".git"), 0o755))
	got, _ = Find(dir)
	require.True(t, got.Dev)
}

func TestInstallFreshAndUpdate(t *testing.T) {
	t.Parallel()
	g := newFakeGitHub(t)
	g.set(func(g *fakeGitHub) { g.zip = releaseZip(t, "1.2.0") })
	ctx := context.Background()

	// Fresh: nothing to back up.
	dir := wowInstall(t, "")
	require.NoError(t, Install(ctx, g.srv.Client(), dir, g.latest(t)))
	got, ok := Find(dir)
	require.True(t, ok)
	require.Equal(t, "1.2.0", got.Version)
	require.Equal(t, []string{"ChronicleCompanionForever.lua", Folder + ".toc", "Media"}, listDir(t, Dir(dir)))
	require.Equal(t, []string{"AddOns"}, listDir(t, filepath.Join(dir, "Interface")), "no temporary folder or backup left")

	// Updates: the old version moves out of AddOns; three backups are kept.
	dir = wowInstall(t, "1.1.0")
	for i, version := range []string{"1.2.0", "1.3.0", "1.4.0", "1.5.0", "1.6.0"} {
		g.set(func(g *fakeGitHub) { g.tag, g.zip = "v"+version, releaseZip(t, version) })
		require.NoError(t, Install(ctx, g.srv.Client(), dir, g.latest(t)), version)
		got, _ = Find(dir)
		require.Equal(t, version, got.Version)
		backups := listDir(t, filepath.Join(dir, "Interface", BackupFolder))
		require.Len(t, backups, min(i+1, KeepBackups))
		if i == 0 {
			require.FileExists(t, filepath.Join(dir, "Interface", BackupFolder, backups[0], "LootSync.lua"), "the whole old folder")
		}
	}
	backups := listDir(t, filepath.Join(dir, "Interface", BackupFolder))
	for i, version := range []string{"1.3.0", "1.4.0", "1.5.0"} {
		require.True(t, strings.HasPrefix(backups[i], Folder+"-"+version+"-"), backups)
	}
	require.FileExists(t, filepath.Join(dir, "Interface", BackupFolder, backups[0], Folder+".toc"), "a backup is the whole old folder")
	require.Equal(t, []string{"AddOns", BackupFolder}, listDir(t, filepath.Join(dir, "Interface")))
	require.Equal(t, []string{Folder, "OtherAddon"}, listDir(t, filepath.Join(dir, "Interface", "AddOns")))
}

func TestInstallRefusesDevelopmentCopies(t *testing.T) {
	t.Parallel()
	g := newFakeGitHub(t)
	g.set(func(g *fakeGitHub) { g.zip = releaseZip(t, "1.2.0") })
	ctx := context.Background()

	dir := wowInstall(t, "1.1.0")
	require.NoError(t, os.Mkdir(filepath.Join(Dir(dir), ".git"), 0o755))
	err := Install(ctx, g.srv.Client(), dir, g.latest(t))
	require.ErrorIs(t, err, ErrDevFolder)
	got, _ := Find(dir)
	require.Equal(t, "1.1.0", got.Version, "untouched")

	// Linked folders: a symlink, and on Windows a junction.
	links := map[string]func(target, link string) error{"symlink": os.Symlink}
	if runtime.GOOS == "windows" {
		links["junction"] = func(target, link string) error {
			out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
			if err != nil {
				return fmt.Errorf("%w: %s", err, out)
			}
			return nil
		}
	}
	for kind, makeLink := range links {
		t.Run(kind, func(t *testing.T) {
			src := wowInstall(t, "0.9.0")
			linked := wowInstall(t, "")
			if err := makeLink(Dir(src), Dir(linked)); err != nil {
				t.Skipf("cannot make a %s here: %v", kind, err)
			}
			got, ok := Find(linked)
			require.True(t, ok)
			require.True(t, got.Dev)
			require.Equal(t, "0.9.0", got.Version)
			require.ErrorIs(t, Install(ctx, g.srv.Client(), linked, g.latest(t)), ErrDevFolder)
			got, _ = Find(src)
			require.Equal(t, "0.9.0", got.Version, "the link's target is untouched")
		})
	}
}

func TestInstallRejectsBadZips(t *testing.T) {
	t.Parallel()
	toc := zipEntry{name: Folder + "/" + Folder + ".toc", body: toc("1.2.0")}
	for name, zipped := range map[string][]zipEntry{
		"climbs out":        {toc, {name: "../evil.lua", body: "x"}},
		"climbs out inside": {toc, {name: Folder + "/../../evil.lua", body: "x"}},
		"backslashes":       {toc, {name: Folder + `\..\..\evil.lua`, body: "x"}},
		"absolute":          {toc, {name: "/etc/evil", body: "x"}},
		"drive":             {toc, {name: "C:/evil.lua", body: "x"}},
		"stream":            {toc, {name: Folder + "/a.lua:evil", body: "x"}},
		"two top folders":   {toc, {name: "Libs/x.lua", body: "x"}},
		"other case":        {{name: "chroniclecompanionforever/" + Folder + ".toc", body: "x"}},
		"no toc":            {{name: Folder + "/x.lua", body: "x"}},
		"symlink":           {toc, {name: Folder + "/link", body: "/etc/passwd", mode: fs.ModeSymlink | 0o777}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newFakeGitHub(t)
			g.set(func(g *fakeGitHub) { g.zip = makeZip(t, zipped...) })
			root := t.TempDir()
			dir := filepath.Join(root, "WoW")
			require.NoError(t, os.MkdirAll(filepath.Join(dir, "Interface", "AddOns"), 0o755))
			err := Install(context.Background(), g.srv.Client(), dir, g.latest(t))
			require.ErrorIs(t, err, ErrBadZip)
			require.Equal(t, []string{"AddOns"}, listDir(t, filepath.Join(dir, "Interface")))
			require.Equal(t, []string{"WoW"}, listDir(t, root), "nothing written outside")
		})
	}

	t.Run("not a zip", func(t *testing.T) {
		t.Parallel()
		g := newFakeGitHub(t)
		g.set(func(g *fakeGitHub) { g.zip = []byte("<html>rate limited</html>") })
		err := Install(context.Background(), g.srv.Client(), wowInstall(t, ""), g.latest(t))
		require.ErrorIs(t, err, ErrBadZip)
	})
}

func TestInstallSizeCap(t *testing.T) {
	t.Parallel()
	g := newFakeGitHub(t)
	g.set(func(g *fakeGitHub) { g.big = MaxZipSize + 1<<20 })
	dir := wowInstall(t, "1.1.0")
	err := Install(context.Background(), g.srv.Client(), dir, g.latest(t))
	require.ErrorIs(t, err, ErrTooLarge)
	got, _ := Find(dir)
	require.Equal(t, "1.1.0", got.Version)
}

func TestInstallKeepsOldVersionWhenTheDownloadFails(t *testing.T) {
	t.Parallel()
	g := newFakeGitHub(t)
	dir := wowInstall(t, "1.1.0")
	rel := g.latest(t)
	rel.ZipURL = g.srv.URL + "/download/missing.zip"
	err := Install(context.Background(), g.srv.Client(), dir, rel)
	require.Error(t, err)
	require.False(t, errors.Is(err, ErrBadZip))
	got, _ := Find(dir)
	require.Equal(t, "1.1.0", got.Version)
	require.Equal(t, []string{"AddOns"}, listDir(t, filepath.Join(dir, "Interface")))
	require.ErrorIs(t, Install(context.Background(), nil, dir, Release{}), ErrNoZip)
}

func TestBackupPathAndPrune(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := backupPath(dir, "1.2.0-beta/1", 100)
	require.Equal(t, filepath.Join(dir, Folder+"-1.2.0_beta_1-100"), p)
	require.NoError(t, os.Mkdir(p, 0o755))
	require.Equal(t, filepath.Join(dir, Folder+"-1.2.0_beta_1-101"), backupPath(dir, "1.2.0-beta/1", 100), "never overwrites")
	require.Equal(t, filepath.Join(dir, Folder+"-unknown-101"), backupPath(dir, "", 5), "after the newest backup, even with a clock behind")

	for _, name := range []string{Folder + "-1.0-200", Folder + "-1.1-300", Folder + "-0.9-50", "Unrelated-1", Folder + "-x-notanumber"} {
		require.NoError(t, os.Mkdir(filepath.Join(dir, name), 0o755))
	}
	pruneBackups(dir)
	require.Equal(t, []string{Folder + "-1.0-200", Folder + "-1.1-300", Folder + "-1.2.0_beta_1-100", Folder + "-x-notanumber", "Unrelated-1"},
		listDir(t, dir))
}
