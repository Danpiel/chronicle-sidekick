// Package addon installs and updates the ChronicleCompanionForever addon in a
// WoW Forever folder from its GitHub releases. A development copy (a link or
// a git checkout) is never touched, and the replaced version is kept as a
// backup outside Interface/AddOns, so the game does not load it.
package addon

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// Repo is the GitHub repository whose releases carry the addon as a zip.
	Repo = "Danpiel/ChronicleCompanionForever"
	// Folder is the addon's folder in Interface/AddOns and the zip's top folder.
	Folder = "ChronicleCompanionForever"
	// DefaultAPIBase is GitHub's API.
	DefaultAPIBase = "https://api.github.com"
	// BackupFolder, in Interface/, holds the replaced versions.
	BackupFolder = "ChronicleSidekick-Backup"
	// KeepBackups is how many replaced versions are kept.
	KeepBackups = 3
	// MaxZipSize caps the download.
	MaxZipSize = 20 << 20
	// maxUnpacked caps the zip's unpacked size.
	maxUnpacked = 200 << 20
)

var (
	// ErrDevFolder means the installed addon is a link or a git checkout,
	// which Sidekick leaves alone.
	ErrDevFolder = errors.New("addon: the installed addon is a development copy")
	// ErrNoZip means the latest release has no zip asset.
	ErrNoZip = errors.New("addon: the latest release has no zip")
	// ErrBadZip means the zip is not one ChronicleCompanionForever folder
	// with its .toc, or holds paths that leave it.
	ErrBadZip = errors.New("addon: not a ChronicleCompanionForever release zip")
	// ErrTooLarge means the download is larger than MaxZipSize.
	ErrTooLarge = errors.New("addon: the download is too large")
)

const userAgent = "ChronicleSidekick"

// Release is a published addon version.
type Release struct {
	// Version is the release tag without a leading "v", as the .toc has it.
	Version string
	// ZipURL is the release's zip asset.
	ZipURL string
	// PageURL is the release's page on GitHub.
	PageURL string
}

// Latest returns the latest release of Repo.
func Latest(ctx context.Context, c *http.Client) (Release, error) {
	return LatestFrom(ctx, c, DefaultAPIBase)
}

// LatestFrom is Latest against another API base URL (a mirror, or a test server).
func LatestFrom(ctx context.Context, c *http.Client, apiBase string) (Release, error) {
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(apiBase, "/")+"/repos/"+Repo+"/releases/latest", nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("addon: GitHub answered %d for the latest release", resp.StatusCode)
	}
	var out struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return Release{}, fmt.Errorf("addon: read the latest release: %w", err)
	}
	rel := Release{Version: strings.TrimPrefix(strings.TrimPrefix(out.TagName, "v"), "V"), PageURL: out.HTMLURL}
	for _, a := range out.Assets {
		if !strings.HasSuffix(strings.ToLower(a.Name), ".zip") || a.URL == "" {
			continue
		}
		// Prefer the addon's own zip when a release carries several.
		if rel.ZipURL == "" || strings.HasPrefix(a.Name, Folder) {
			rel.ZipURL = a.URL
			if strings.HasPrefix(a.Name, Folder) {
				break
			}
		}
	}
	if rel.ZipURL == "" {
		return rel, ErrNoZip
	}
	return rel, nil
}

// Installed is the addon as found in a WoW folder.
type Installed struct {
	// Version is the .toc's "## Version", "" when it has none.
	Version string
	// Dir is the addon folder.
	Dir string
	// Dev is set for a link (symlink or junction) or a git checkout:
	// Install never touches it.
	Dev bool
}

// Dir is the addon folder of a WoW Forever install.
func Dir(installDir string) string {
	return filepath.Join(installDir, "Interface", "AddOns", Folder)
}

// Find reports the addon in installDir (the folder with Interface/ and WTF/).
func Find(installDir string) (Installed, bool) {
	dir := Dir(installDir)
	info, err := os.Lstat(dir)
	if err != nil {
		return Installed{}, false
	}
	out := Installed{Dir: dir}
	switch {
	case info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0:
		out.Dev = true // a symlink, or a junction or other reparse point on Windows
	case !info.IsDir():
		return Installed{}, false
	}
	if _, err := os.Readlink(dir); err == nil {
		out.Dev = true
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		out.Dev = true
	}
	out.Version = tocVersion(filepath.Join(dir, Folder+".toc"))
	return out, true
}

// tocVersion reads "## Version: x" from a .toc.
func tocVersion(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	scanner := bufio.NewScanner(io.LimitReader(f, 1<<20))
	for first := true; scanner.Scan(); first = false {
		line := scanner.Text()
		if first {
			line = strings.TrimPrefix(line, string(rune(0xFEFF))) // a byte order mark
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "##") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(line, "##"), ":")
		if ok && strings.EqualFold(strings.TrimSpace(key), "Version") {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// Install downloads rel and puts it in installDir's Interface/AddOns. The
// zip is unpacked into a temporary folder inside Interface/, the installed
// version (if any) is moved to Interface/ChronicleSidekick-Backup/
// ChronicleCompanionForever-<version>-<unix>, and the new folder is renamed
// into place. At most KeepBackups backups are kept. A development copy is
// refused with ErrDevFolder.
func Install(ctx context.Context, c *http.Client, installDir string, rel Release) error {
	if rel.ZipURL == "" {
		return ErrNoZip
	}
	if c == nil {
		c = &http.Client{Timeout: 5 * time.Minute}
	}
	old, had := Find(installDir)
	if had && old.Dev {
		return fmt.Errorf("%w: %s is a link or a git checkout; update it yourself", ErrDevFolder, old.Dir)
	}
	data, err := download(ctx, c, rel.ZipURL)
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBadZip, err)
	}
	if err := checkZip(zr); err != nil {
		return err
	}

	iface := filepath.Join(installDir, "Interface")
	target := Dir(installDir)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(iface, ".ChronicleSidekick-install-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := extract(zr, tmp); err != nil {
		return err
	}
	fresh := filepath.Join(tmp, Folder)

	if !had {
		return os.Rename(fresh, target)
	}
	backups := filepath.Join(iface, BackupFolder)
	if err := os.MkdirAll(backups, 0o755); err != nil {
		return err
	}
	backup := backupPath(backups, old.Version, time.Now().Unix())
	if err := os.Rename(old.Dir, backup); err != nil {
		return fmt.Errorf("addon: move the installed version aside (is the game running?): %w", err)
	}
	if err := os.Rename(fresh, target); err != nil {
		if rerr := os.Rename(backup, target); rerr != nil {
			return fmt.Errorf("addon: put the new version in place: %w; the previous one is in %s", err, backup)
		}
		return fmt.Errorf("addon: put the new version in place: %w", err)
	}
	pruneBackups(backups)
	return nil
}

func download(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("addon: the download answered %d", resp.StatusCode)
	}
	if resp.ContentLength > MaxZipSize {
		return nil, fmt.Errorf("%w: %d bytes", ErrTooLarge, resp.ContentLength)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxZipSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxZipSize {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrTooLarge, MaxZipSize)
	}
	return data, nil
}

// zipName returns an entry's cleaned slash path, or an error for one that is
// absolute, has a drive or stream colon, or climbs out.
func zipName(name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, ":") {
		return "", fmt.Errorf("%w: entry %q", ErrBadZip, name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", fmt.Errorf("%w: entry %q leaves the folder", ErrBadZip, name)
		}
	}
	return path.Clean(name), nil
}

// checkZip requires one top folder named Folder with Folder.toc in it, only
// files and folders, and a sane unpacked size.
func checkZip(zr *zip.Reader) error {
	toc := false
	var total uint64
	for _, f := range zr.File {
		name, err := zipName(f.Name)
		if err != nil {
			return err
		}
		if top, _, _ := strings.Cut(name, "/"); top != Folder {
			return fmt.Errorf("%w: %q is outside the one top folder %s", ErrBadZip, f.Name, Folder)
		}
		if mode := f.Mode(); !mode.IsDir() && !mode.IsRegular() {
			return fmt.Errorf("%w: %q is not a plain file", ErrBadZip, f.Name)
		}
		if name == Folder+"/"+Folder+".toc" && !f.Mode().IsDir() {
			toc = true
		}
		total += f.UncompressedSize64
		if total > maxUnpacked {
			return fmt.Errorf("%w: unpacks to more than %d bytes", ErrBadZip, maxUnpacked)
		}
	}
	if !toc {
		return fmt.Errorf("%w: no %s/%s.toc", ErrBadZip, Folder, Folder)
	}
	return nil
}

// extract unpacks a checked zip into dest.
func extract(zr *zip.Reader, dest string) error {
	for _, f := range zr.File {
		name, err := zipName(f.Name)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		if rel, err := filepath.Rel(dest, target); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("%w: entry %q leaves the folder", ErrBadZip, f.Name)
		}
		if f.Mode().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := extractFile(f, target); err != nil {
			return err
		}
	}
	return nil
}

func extractFile(f *zip.File, target string) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBadZip, err)
	}
	defer func() { _ = rc.Close() }()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(rc, int64(f.UncompressedSize64)+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if uint64(n) > f.UncompressedSize64 {
		return fmt.Errorf("%w: %q is larger than its header says", ErrBadZip, f.Name)
	}
	return nil
}

// backup is one replaced version in the backup folder.
type backup struct {
	name string
	unix int64
}

// listBackups returns the backups, newest first.
func listBackups(dir string) []backup {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var list []backup
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, Folder+"-") {
			continue
		}
		unix, err := strconv.ParseInt(name[strings.LastIndex(name, "-")+1:], 10, 64)
		if err != nil {
			continue
		}
		list = append(list, backup{name, unix})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].unix != list[j].unix {
			return list[i].unix > list[j].unix
		}
		return list[i].name > list[j].name
	})
	return list
}

// backupPath names a backup ChronicleCompanionForever-<version>-<unix>. The
// time is past every existing backup's, so the names keep the order the
// backups were made in, even within one second.
func backupPath(dir, version string, unix int64) string {
	safe := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '+' {
			return r
		}
		return '_'
	}, version)
	if safe == "" {
		safe = "unknown"
	}
	if list := listBackups(dir); len(list) > 0 && list[0].unix >= unix {
		unix = list[0].unix + 1
	}
	for ; ; unix++ {
		p := filepath.Join(dir, fmt.Sprintf("%s-%s-%d", Folder, safe, unix))
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
			return p
		}
	}
}

// pruneBackups keeps the KeepBackups newest backups.
func pruneBackups(dir string) {
	list := listBackups(dir)
	for _, b := range list[min(len(list), KeepBackups):] {
		_ = os.RemoveAll(filepath.Join(dir, b.name))
	}
}
