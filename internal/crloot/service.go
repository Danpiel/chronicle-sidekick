// Package crloot carries Chain Reaction raid loot between the guild site
// (cr.danpiel.net) and the ChronicleCompanionForever addon: the site's
// reserves go into the addon's LootSync.lua, and the awards the addon saves
// go back to the site. It has its own sign-in, separate from Chronicle's.
// The contract is docs/cr-loot-sync.md.
package crloot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// DefaultServer is the Chain Reaction guild site.
const DefaultServer = "https://cr.danpiel.net"

// DefaultInterval is how often Sidekick syncs while connected.
const DefaultInterval = time.Minute

const notifyTitle = "Chain Reaction"

// NormalizeServer checks a site URL and drops its trailing slash. Empty means
// DefaultServer.
func NormalizeServer(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultServer, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%q is not a site URL like %s", raw, DefaultServer)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// Credentials are the site sign-in kept in the OS keychain. Server binds the
// token to the site that issued it, so it is never sent anywhere else.
type Credentials struct {
	Server string `json:"server"`
	Token  string `json:"access_token"`
	Name   string `json:"name,omitempty"`
}

// Keychain reads and writes the one keychain entry holding Credentials as JSON.
// Load returns "" when there is none.
type Keychain struct {
	Load   func() (string, error)
	Save   func(string) error
	Delete func() error
}

// Ledger persists, per award uid, the fingerprint of the version the site
// last answered for, so restarts do not resend.
type Ledger interface {
	Load(server string) map[string]string
	Save(server string, sent map[string]string) error
}

// State is the connection's state in the tray.
type State int

const (
	StateDisconnected State = iota
	StatePairing
	StateConnected
	StateNotOfficer
	StateError
)

// Status is what the tray shows.
type Status struct {
	State     State
	Name      string
	LastSync  time.Time
	Raids     int
	HaveRaids bool
	// Code is the user code while pairing.
	Code string
	// Message is the error in StateError, or the outcome of the last pairing
	// while disconnected.
	Message string
}

// Connected reports whether a sign-in is in use (whatever its last result).
func (s Status) Connected() bool {
	return s.State == StateConnected || s.State == StateNotOfficer || s.State == StateError
}

// Label is the tray's status line.
func (s Status) Label() string {
	switch s.State {
	case StatePairing:
		if s.Code == "" {
			return "Подключение: жду код…"
		}
		return "Код " + s.Code + ": подтвердите в браузере…"
	case StateConnected:
		label := "Подключено"
		if s.Name != "" {
			label += ": " + s.Name
		}
		if !s.LastSync.IsZero() {
			label += " · синхр. " + s.LastSync.Format("15:04")
		}
		if s.HaveRaids {
			label += fmt.Sprintf(" · рейдов: %d", s.Raids)
		}
		return label
	case StateNotOfficer:
		if s.Name != "" {
			return "Не офицер: " + s.Name
		}
		return "Не офицер"
	case StateError:
		return "Ошибка: " + s.Message
	}
	if s.Message != "" {
		return s.Message
	}
	return "Не подключено"
}

// Config wires a Service.
type Config struct {
	// Server is the normalized site URL (NormalizeServer).
	Server   string
	Keychain Keychain
	// Ledger persists award fingerprints; nil keeps them in memory only.
	Ledger Ledger
	// Installs lists the configured WoW Forever folders.
	Installs   func() []string
	HTTP       *http.Client
	DeviceName string
	Version    string
	Interval   time.Duration
	Notify     func(title, message string)
	OnStatus   func(Status)
	Logger     *slog.Logger
	Now        func() time.Time
}

// Service runs the sync.
type Service struct {
	cfg  Config
	http *http.Client
	wake chan struct{}

	mu         sync.Mutex
	creds      *Credentials
	gen        int // bumped whenever creds change
	pairing    bool
	pairCancel context.CancelFunc
	pairCode   string
	pairMsg    string
	state      State
	name       string
	lastSync   time.Time
	raids      int
	haveRaids  bool
	errMsg     string

	// Owned by Sync, which runs one pass at a time.
	syncMu         sync.Mutex
	syncGen        int
	etag           string
	last           *SyncResponse
	content        []byte
	sum            string
	me             *Me
	files          map[string]*savedFile
	sent           map[string]string
	notifiedUpload bool
}

// New loads the saved sign-in and returns an idle Service; call Run.
func New(cfg Config) *Service {
	if cfg.Server == "" {
		cfg.Server = DefaultServer
	}
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultInterval
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if cfg.Notify == nil {
		cfg.Notify = func(string, string) {}
	}
	if cfg.OnStatus == nil {
		cfg.OnStatus = func(Status) {}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Installs == nil {
		cfg.Installs = func() []string { return nil }
	}
	client := cfg.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	s := &Service{cfg: cfg, http: client, wake: make(chan struct{}, 1), files: map[string]*savedFile{}}
	s.loadCredentials()
	return s
}

func (s *Service) loadCredentials() {
	if s.cfg.Keychain.Load == nil {
		return
	}
	raw, err := s.cfg.Keychain.Load()
	if err != nil {
		s.cfg.Logger.Warn("load loot sign-in", "err", err)
		return
	}
	if raw == "" {
		return
	}
	var c Credentials
	if err := json.Unmarshal([]byte(raw), &c); err != nil || c.Token == "" {
		s.cfg.Logger.Warn("loot sign-in in the keychain is unreadable; connect again")
		return
	}
	if c.Server != s.cfg.Server {
		s.cfg.Logger.Info("loot sign-in belongs to another site; connect again", "saved", c.Server, "server", s.cfg.Server)
		return
	}
	s.creds = &c
	s.state = StateConnected
	s.name = c.Name
}

// Host is the site's host name, for menu labels.
func (s *Service) Host() string {
	if u, err := url.Parse(s.cfg.Server); err == nil && u.Host != "" {
		return u.Host
	}
	return s.cfg.Server
}

// Status returns the current status.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pairing {
		return Status{State: StatePairing, Code: s.pairCode}
	}
	if s.creds == nil {
		return Status{State: StateDisconnected, Message: s.pairMsg}
	}
	return Status{
		State: s.state, Name: s.name, LastSync: s.lastSync, Raids: s.raids, HaveRaids: s.haveRaids, Message: s.errMsg,
	}
}

func (s *Service) publish() { s.cfg.OnStatus(s.Status()) }

// Run syncs now, then every Interval and on SyncNow, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()
	for {
		s.Sync(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

// SyncNow asks Run for a pass without waiting for the next tick.
func (s *Service) SyncNow() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) api(creds *Credentials) *api {
	ua := "ChronicleSidekick"
	if s.cfg.Version != "" {
		ua += "/" + s.cfg.Version
	}
	return &api{base: s.cfg.Server, token: creds.Token, userAgent: ua, http: s.http}
}

// Sync runs one pass: who is connected, reserves in, awards out. It does
// nothing while disconnected.
func (s *Service) Sync(ctx context.Context) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.mu.Lock()
	creds, gen := s.creds, s.gen
	s.mu.Unlock()
	if creds == nil {
		s.publish()
		return
	}
	if gen != s.syncGen {
		s.syncGen = gen
		s.etag, s.last, s.content, s.sum, s.me = "", nil, nil, "", nil
	}
	err := s.pass(ctx, s.api(creds))
	if ctx.Err() != nil {
		return
	}
	s.finish(creds, err)
}

func (s *Service) pass(ctx context.Context, c *api) error {
	// Who is connected: once per sign-in, and on every pass while the site
	// says they are not an officer, so a promotion is picked up.
	if s.me == nil || !s.me.Officer {
		me, err := c.me(ctx)
		if err != nil {
			return err
		}
		s.me = &me
		if !me.Officer {
			return ErrForbidden
		}
	}
	first := s.syncReserves(ctx, c)
	if errors.Is(first, ErrUnauthorized) || errors.Is(first, ErrForbidden) {
		return first
	}
	if err := s.syncAwards(ctx, c); err != nil && (first == nil || errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrForbidden)) {
		return err
	}
	return first
}

// finish turns a pass's error into the status.
func (s *Service) finish(creds *Credentials, err error) {
	s.mu.Lock()
	if s.creds != creds { // disconnected or reconnected meanwhile
		s.mu.Unlock()
		s.publish()
		return
	}
	if s.me != nil && s.me.Name != "" {
		s.name = s.me.Name
	}
	switch {
	case err == nil:
		s.state, s.errMsg = StateConnected, ""
	case errors.Is(err, ErrUnauthorized):
		s.cfg.Logger.Warn("loot sign-in was revoked on the site; connect again")
		if s.cfg.Keychain.Delete != nil {
			if derr := s.cfg.Keychain.Delete(); derr != nil {
				s.cfg.Logger.Error("delete revoked loot sign-in", "err", derr)
			}
		}
		s.creds = nil
		s.gen++
		s.pairMsg = "Не подключено: вход отозван на сайте"
	case errors.Is(err, ErrForbidden):
		s.state, s.errMsg = StateNotOfficer, ""
	default:
		s.cfg.Logger.Warn("loot sync", "err", err)
		s.state, s.errMsg = StateError, s.errorLabel(err)
	}
	s.mu.Unlock()
	s.publish()
}

// writeError is a failure to write LootSync.lua.
type writeError struct{ err error }

func (e *writeError) Error() string { return "write LootSync.lua: " + e.err.Error() }
func (e *writeError) Unwrap() error { return e.err }

func (s *Service) errorLabel(err error) string {
	var httpErr *HTTPError
	var wErr *writeError
	var netErr net.Error
	var urlErr *url.Error
	switch {
	case errors.As(err, &wErr):
		return "не удалось записать " + LootSyncFile
	case errors.As(err, &httpErr):
		return fmt.Sprintf("%s ответил %d", s.Host(), httpErr.Status)
	case errors.Is(err, errBadResponse):
		return "непонятный ответ " + s.Host()
	case errors.As(err, &netErr), errors.As(err, &urlErr):
		return "нет связи с " + s.Host()
	}
	return "подробности в журнале"
}

func (s *Service) syncReserves(ctx context.Context, c *api) error {
	etag := s.etag
	if s.last == nil {
		etag = ""
	}
	out, newETag, notModified, err := c.sync(ctx, etag)
	if err != nil {
		if errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrForbidden) {
			return err
		}
		// Keep the files current with the last answer: an addon update puts
		// its stub back.
		if s.content != nil {
			_ = s.writeFiles()
		}
		return err
	}
	if !notModified {
		s.last, s.etag = out, newETag
		s.content, s.sum = RenderLootSync(s.cfg.Server, out)
	} else if s.last == nil {
		return fmt.Errorf("%w: 304 to an unconditional request", errBadResponse)
	}
	s.mu.Lock()
	s.lastSync, s.raids, s.haveRaids = s.cfg.Now(), len(s.last.Raids), true
	s.mu.Unlock()
	return s.writeFiles()
}

// writeFiles puts the last answer into every Forever install with the addon.
func (s *Service) writeFiles() error {
	var first error
	for _, dir := range s.cfg.Installs() {
		written, err := WriteLootSync(dir, s.content, s.sum)
		if err != nil {
			s.cfg.Logger.Warn("write LootSync.lua", "path", LootSyncPath(dir), "err", err)
			if first == nil {
				first = &writeError{err}
			}
			continue
		}
		if written {
			s.cfg.Logger.Info("wrote LootSync.lua", "path", LootSyncPath(dir), "raids", len(s.last.Raids), "sha256", s.sum)
		}
	}
	return first
}

// scanAwards reads the SavedVariables files whose size or time changed and
// merges every file's awards. complete is false when a file could not be read.
func (s *Service) scanAwards() (awards map[string]Award, complete bool) {
	complete = true
	seen := map[string]bool{}
	for _, dir := range s.cfg.Installs() {
		paths, ok := savedVariablesPaths(dir)
		if !ok {
			complete = false
			// Keep the cached awards of a folder that cannot be listed now.
			prefix := filepath.Join(dir, "WTF", "Account") + string(filepath.Separator)
			for path := range s.files {
				if strings.HasPrefix(path, prefix) {
					seen[path] = true
				}
			}
		}
		for _, path := range paths {
			seen[path] = true
			if !s.readSaved(path) {
				complete = false
			}
		}
	}
	for path := range s.files {
		if !seen[path] {
			delete(s.files, path)
		}
	}
	return mergeAwards(s.files), complete
}

// readSaved refreshes one file's cached awards. A file that cannot be read or
// decoded (WoW may be writing it) keeps its last awards and is read again on
// the next pass.
func (s *Service) readSaved(path string) bool {
	f := s.files[path]
	if f == nil {
		f = &savedFile{}
		s.files[path] = f
	}
	info, err := os.Stat(path)
	if err != nil {
		f.ok = false
		return false
	}
	if f.ok && f.size == info.Size() && f.modTime.Equal(info.ModTime()) {
		return true
	}
	body, err := os.ReadFile(path)
	var awards []Award
	if err == nil {
		awards, err = AwardsFromSavedVariables(body)
	}
	if err != nil {
		f.ok = false
		if sig := fmt.Sprintf("%d/%d", info.Size(), info.ModTime().UnixNano()); f.failed != sig {
			f.failed = sig
			s.cfg.Logger.Warn("read loot awards; retrying on the next sync", "path", path, "err", err)
		}
		return false
	}
	*f = savedFile{size: info.Size(), modTime: info.ModTime(), awards: awards, ok: true}
	s.cfg.Logger.Info("read loot awards", "path", path, "awards", len(awards))
	return true
}

func (s *Service) loadSent() map[string]string {
	if s.sent == nil {
		if s.cfg.Ledger != nil {
			s.sent = s.cfg.Ledger.Load(s.cfg.Server)
		}
		if s.sent == nil {
			s.sent = map[string]string{}
		}
	}
	return s.sent
}

func (s *Service) saveSent() {
	if s.cfg.Ledger == nil {
		return
	}
	if err := s.cfg.Ledger.Save(s.cfg.Server, s.sent); err != nil {
		s.cfg.Logger.Error("save loot award fingerprints", "err", err)
	}
}

// syncAwards uploads the awards whose uid is new or whose fingerprint differs
// from the version the site last answered for.
func (s *Service) syncAwards(ctx context.Context, c *api) error {
	awards, complete := s.scanAwards()
	sent := s.loadSent()
	dirty := false
	if complete { // forget uids no file has any more
		for uid := range sent {
			if _, ok := awards[uid]; !ok {
				delete(sent, uid)
				dirty = true
			}
		}
	}
	var pending []Award
	for uid, a := range awards {
		if sent[uid] != a.Fingerprint() {
			pending = append(pending, a)
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		if pending[i].At != pending[j].At {
			return pending[i].At < pending[j].At
		}
		return pending[i].UID < pending[j].UID
	})

	var err error
	uploaded, rejected, reason := 0, 0, ""
	for len(pending) > 0 {
		batch := pending[:min(len(pending), MaxAwardsPerRequest)]
		pending = pending[len(batch):]
		var results []Result
		if results, err = c.postAwards(ctx, batch); err != nil {
			break
		}
		byUID := make(map[string]Result, len(results))
		for i, r := range results {
			if r.UID == "" && i < len(batch) {
				r.UID = batch[i].UID // results are in order
			}
			byUID[r.UID] = r
		}
		for _, a := range batch {
			r, ok := byUID[a.UID]
			if !ok || !r.Final() {
				continue // no final answer: send again on the next pass
			}
			sent[a.UID] = a.Fingerprint()
			dirty = true
			if r.Status == "rejected" {
				rejected++
				if reason == "" {
					reason = r.Error
				}
				s.cfg.Logger.Warn("loot award rejected", "uid", a.UID, "item", a.Item, "name", a.Name, "raid", a.Raid, "error", r.Error)
			} else {
				uploaded++
			}
		}
		s.saveSent()
		dirty = false
	}
	if dirty {
		s.saveSent()
	}
	if uploaded > 0 {
		s.cfg.Logger.Info("uploaded loot awards", "accepted", uploaded, "rejected", rejected)
		if !s.notifiedUpload {
			s.notifiedUpload = true
			s.cfg.Notify(notifyTitle, fmt.Sprintf("Лут загружен на сайт: %d", uploaded))
		}
	}
	if rejected > 0 {
		message := fmt.Sprintf("Сайт не принял награды: %d.", rejected)
		if reason != "" {
			message += " " + reason
		}
		s.cfg.Notify(notifyTitle, message+" Подробности в журнале Sidekick.")
	}
	return err
}

// Connect runs the browser sign-in; open shows the approval page.
func (s *Service) Connect(ctx context.Context, open func(string)) {
	pairCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.pairing {
		s.mu.Unlock()
		cancel()
		return
	}
	s.pairing, s.pairCancel, s.pairCode, s.pairMsg = true, cancel, "", ""
	s.mu.Unlock()
	s.publish()

	msg := s.pair(pairCtx, open)
	cancel()

	s.mu.Lock()
	s.pairing, s.pairCancel, s.pairCode, s.pairMsg = false, nil, "", msg
	s.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	s.publish()
	s.SyncNow()
}

// CancelConnect stops a sign-in that is waiting for approval.
func (s *Service) CancelConnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pairCancel != nil {
		s.pairCancel()
	}
}

// pair returns the outcome to show, or "" when connected.
func (s *Service) pair(ctx context.Context, open func(string)) string {
	const canceled = "Подключение отменено"
	host := s.Host()
	flow := &deviceFlow{base: s.cfg.Server, http: s.http, name: s.cfg.DeviceName}
	device, err := flow.start(ctx)
	if ctx.Err() != nil {
		return canceled
	}
	if err != nil {
		s.cfg.Logger.Error("loot device authorization", "err", err)
		s.cfg.Notify(notifyTitle, "Не удалось связаться с "+host+". Проверьте соединение и попробуйте снова.")
		return "Не удалось связаться с " + host
	}
	s.mu.Lock()
	s.pairCode = device.UserCode
	s.mu.Unlock()
	s.publish()
	if open != nil {
		open(VerificationURL(device))
	}

	outcome, creds, err := flow.wait(ctx, device)
	if outcome != Approved && ctx.Err() != nil {
		return canceled
	}
	switch {
	case outcome == Approved && err == nil:
		if err := s.saveCredentials(creds); err != nil {
			s.cfg.Logger.Error("save loot sign-in", "err", err)
			s.cfg.Notify(notifyTitle, "Не удалось сохранить вход в связку ключей.")
			return "Не удалось сохранить вход"
		}
		message := "Подключено к " + host
		if creds.Name != "" {
			message += ": " + creds.Name
		}
		s.cfg.Notify(notifyTitle, message+".")
		return ""
	case err != nil:
		s.cfg.Logger.Warn("loot device authorization wait", "err", err)
		s.cfg.Notify(notifyTitle, "Не удалось связаться с "+host+". Попробуйте снова.")
		return "Не удалось связаться с " + host
	case outcome == Denied:
		s.cfg.Notify(notifyTitle, "Подключение отклонено.")
		return "Подключение отклонено"
	default:
		s.cfg.Notify(notifyTitle, "Код подключения истёк, попробуйте снова.")
		return "Код истёк, подключитесь снова"
	}
}

func (s *Service) saveCredentials(c *Credentials) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.Keychain.Save != nil {
		if err := s.cfg.Keychain.Save(string(raw)); err != nil {
			return err
		}
	}
	s.creds = c
	s.gen++
	s.state, s.name, s.errMsg = StateConnected, c.Name, ""
	s.lastSync, s.raids, s.haveRaids = time.Time{}, 0, false
	return nil
}

// Disconnect revokes the token on the site (best effort) and forgets it.
func (s *Service) Disconnect(ctx context.Context) {
	s.mu.Lock()
	creds := s.creds
	s.mu.Unlock()
	if creds != nil {
		revokeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		if err := s.api(creds).revoke(revokeCtx); err != nil {
			s.cfg.Logger.Warn("revoke loot sign-in", "err", err)
		}
		cancel()
	}
	s.mu.Lock()
	if s.cfg.Keychain.Delete != nil {
		if err := s.cfg.Keychain.Delete(); err != nil {
			s.mu.Unlock()
			s.cfg.Logger.Error("delete loot sign-in", "err", err)
			s.cfg.Notify(notifyTitle, "Не удалось удалить вход из связки ключей.")
			return
		}
	}
	s.creds = nil
	s.gen++
	s.pairMsg = ""
	s.mu.Unlock()
	s.publish()
}
