package flogs

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSignInTradesTheCodeWithPKCE(t *testing.T) {
	t.Parallel()
	var challenge string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/desktop/token":
			var body map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			sum := sha256.Sum256([]byte(body["code_verifier"]))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge || body["code"] != "the-code" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			require.True(t, strings.HasPrefix(body["redirect_uri"], "http://127.0.0.1:"), body["redirect_uri"])
			require.Contains(t, body["device_label"], "Chronicle Sidekick")
			_ = json.NewEncoder(w).Encode(Tokens{AccessToken: "access-1", RefreshToken: "refresh-1", ExpiresIn: 3600, User: User{ID: 7, Username: "Danpiel"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, Version: "test"}
	browser := func(raw string) {
		u, err := url.Parse(raw)
		require.NoError(t, err)
		require.Equal(t, "/api/auth/desktop/authorize", u.Path)
		q := u.Query()
		require.Equal(t, "code", q.Get("response_type"))
		require.Equal(t, "S256", q.Get("code_challenge_method"))
		require.Equal(t, "upload", q.Get("scope"))
		challenge = q.Get("code_challenge")
		// The site sends the browser back to the listener with the code.
		back := q.Get("redirect_uri") + "?code=the-code&state=" + url.QueryEscape(q.Get("state"))
		go func() {
			resp, err := http.Get(back)
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
	}
	tokens, err := c.SignIn(context.Background(), browser)
	require.NoError(t, err)
	require.Equal(t, "refresh-1", tokens.RefreshToken)
	require.Equal(t, "Danpiel", tokens.User.Username)
}

func TestSignInRejectsAForeignState(t *testing.T) {
	t.Parallel()
	c := &Client{BaseURL: "http://127.0.0.1:1"}
	_, err := c.SignIn(context.Background(), func(raw string) {
		u, _ := url.Parse(raw)
		go func() {
			resp, err := http.Get(u.Query().Get("redirect_uri") + "?code=x&state=forged")
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
	})
	require.ErrorContains(t, err, "state_mismatch")
}

func TestSignInDenied(t *testing.T) {
	t.Parallel()
	c := &Client{BaseURL: "http://127.0.0.1:1"}
	_, err := c.SignIn(context.Background(), func(raw string) {
		u, _ := url.Parse(raw)
		q := u.Query()
		go func() {
			resp, err := http.Get(q.Get("redirect_uri") + "?error=access_denied&state=" + url.QueryEscape(q.Get("state")))
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
	})
	require.ErrorIs(t, err, ErrDenied)
}

// uploadServer accepts uploads and records the last one.
type uploadServer struct {
	mu     sync.Mutex
	fields map[string]string
	file   string
	name   string
	auth   []string
	origin string
	status []int // answers to give, in order; then 200
}

func (s *uploadServer) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		require.Equal(t, "/api/upload", r.URL.Path)
		s.auth = append(s.auth, r.Header.Get("Authorization"))
		s.origin = r.Header.Get("Origin")
		if len(s.status) > 0 {
			code := s.status[0]
			s.status = s.status[1:]
			w.WriteHeader(code)
			_, _ = io.WriteString(w, `{"error":"nope"}`)
			return
		}
		require.Equal(t, r.ContentLength > 0, true)
		require.NoError(t, r.ParseMultipartForm(32<<20))
		s.fields = map[string]string{}
		for k, v := range r.MultipartForm.Value {
			s.fields[k] = v[0]
		}
		f, h, err := r.FormFile("combatLogs")
		require.NoError(t, err)
		s.name = h.Filename
		zr, err := gzip.NewReader(f)
		require.NoError(t, err)
		b, err := io.ReadAll(zr)
		require.NoError(t, err)
		s.file = string(b)
		_, _ = io.WriteString(w, `{"report":{"id":3228},"results":[{"filename":"x","status":"queued"}]}`)
	})
}

func writeLog(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "WoWCombatLog-120526_201455.txt")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestUploadSendsTheGzippedLog(t *testing.T) {
	t.Parallel()
	us := &uploadServer{}
	srv := httptest.NewServer(us.handler(t))
	defer srv.Close()
	path := writeLog(t, "line one\nline two\nstill being written")

	c := &Client{BaseURL: srv.URL, Version: "1.2.3"}
	res, err := c.Upload(context.Background(), "tok", Upload{
		Path: path, Size: int64(len("line one\nline two\n")), Name: "WoWCombatLog-120526_201455.txt",
		Title: "Chain Reaction 2026-12-05 20:14", GuildID: 12, TimeZone: "Europe/Riga",
	})
	require.NoError(t, err)
	require.Equal(t, int64(3228), res.ReportID)
	require.Equal(t, srv.URL+"/reports/3228", res.ReportURL)
	require.Equal(t, "line one\nline two\n", us.file, "only the bytes up to Size go")
	require.Equal(t, "WoWCombatLog-120526_201455.txt.gz", us.name)
	require.Equal(t, map[string]string{
		"title": "Chain Reaction 2026-12-05 20:14", "visibility": "public", "timezone": "Europe/Riga", "guild_id": "12",
	}, us.fields)
	require.Equal(t, []string{"Bearer tok"}, us.auth)
	require.Equal(t, srv.URL, us.origin, "the site's Origin check lets the client through")
}

func TestUploadErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		status    int
		body      string
		retryable bool
		unauth    bool
	}{
		{status: http.StatusUnauthorized, unauth: true},
		{status: http.StatusBadGateway, retryable: true},
		{status: http.StatusTooManyRequests, retryable: true},
		{status: http.StatusBadRequest},
		{status: http.StatusOK, body: `{"results":[{"filename":"a.txt.gz","status":"validation_failed","error":"not a combat log"}]}`},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		c := &Client{BaseURL: srv.URL}
		_, err := c.Upload(context.Background(), "tok", Upload{Path: writeLog(t, "x"), Size: 1})
		srv.Close()
		require.Error(t, err, tc.status)
		require.Equal(t, tc.unauth, err == ErrUnauthorized, tc.status)
		require.Equal(t, tc.retryable, Retryable(err), "%d: %v", tc.status, err)
		if tc.body != "" {
			require.ErrorContains(t, err, "not a combat log")
		}
	}
}

func TestRetryableNetworkErrors(t *testing.T) {
	t.Parallel()
	require.True(t, Retryable(io.ErrUnexpectedEOF))
	require.False(t, Retryable(ErrUnauthorized))
	require.False(t, Retryable(&TooLargeError{Size: 200 << 20}))
	require.False(t, Retryable(context.Canceled))
}

// memKeychain is a keychain in memory.
type memKeychain struct {
	mu    sync.Mutex
	value string
}

func (k *memKeychain) keychain() Keychain {
	return Keychain{
		Load:   func() (string, error) { k.mu.Lock(); defer k.mu.Unlock(); return k.value, nil },
		Save:   func(v string) error { k.mu.Lock(); defer k.mu.Unlock(); k.value = v; return nil },
		Delete: func() error { k.mu.Lock(); defer k.mu.Unlock(); k.value = ""; return nil },
	}
}

func (k *memKeychain) creds(t *testing.T) Credentials {
	t.Helper()
	k.mu.Lock()
	defer k.mu.Unlock()
	var c Credentials
	require.NoError(t, json.Unmarshal([]byte(k.value), &c))
	return c
}

func signedIn(t *testing.T, refresh string) *memKeychain {
	t.Helper()
	b, err := json.Marshal(Credentials{RefreshToken: refresh, UserID: 7, Username: "Danpiel", SignedInAt: time.Unix(100, 0)})
	require.NoError(t, err)
	return &memKeychain{value: string(b)}
}

func TestSessionRotatesTheRefreshToken(t *testing.T) {
	t.Parallel()
	var refreshes int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/auth/desktop/refresh", r.URL.Path)
		var body map[string]string
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		refreshes++
		if body["refreshToken"] != "r1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(Tokens{AccessToken: "a2", RefreshToken: "r2", ExpiresIn: 3600})
	}))
	defer srv.Close()
	kc := signedIn(t, "r1")
	now := time.Unix(1000, 0)
	s := &Session{Client: &Client{BaseURL: srv.URL}, Keychain: kc.keychain(), Now: func() time.Time { return now }}
	marker := s.Marker()
	require.NotEmpty(t, marker)

	tok, err := s.AccessToken(context.Background(), false)
	require.NoError(t, err)
	require.Equal(t, "a2", tok)
	require.Equal(t, "r2", kc.creds(t).RefreshToken, "the rotated refresh token is kept at once")
	require.Equal(t, "Danpiel", kc.creds(t).Username)
	require.Equal(t, marker, s.Marker(), "rotation is not a new sign-in")

	_, err = s.AccessToken(context.Background(), false)
	require.NoError(t, err)
	require.Equal(t, 1, refreshes, "a fresh access token is reused")

	// r2 is unknown to this server: the sign-in is gone.
	_, err = s.AccessToken(context.Background(), true)
	require.ErrorIs(t, err, ErrUnauthorized)
	require.Empty(t, kc.value, "a refused refresh signs out")
	require.Empty(t, s.Marker())
}

func TestSessionUploadRenewsATurnedDownToken(t *testing.T) {
	t.Parallel()
	us := &uploadServer{status: []int{http.StatusUnauthorized}}
	mux := http.NewServeMux()
	var n int
	mux.HandleFunc("/api/auth/desktop/refresh", func(w http.ResponseWriter, r *http.Request) {
		n++
		_ = json.NewEncoder(w).Encode(Tokens{AccessToken: "a" + string(rune('0'+n)), RefreshToken: "r" + string(rune('0'+n)), ExpiresIn: 3600})
	})
	mux.Handle("/api/upload", us.handler(t))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	s := &Session{Client: &Client{BaseURL: srv.URL}, Keychain: signedIn(t, "r0").keychain()}
	res, err := s.Upload(context.Background(), Upload{Path: writeLog(t, "fight"), Size: 5, Title: "t"})
	require.NoError(t, err)
	require.Equal(t, int64(3228), res.ReportID)
	require.Equal(t, []string{"Bearer a1", "Bearer a2"}, us.auth)
	require.Equal(t, "fight", us.file)
}

func TestSessionSignedOut(t *testing.T) {
	t.Parallel()
	s := &Session{Client: &Client{}, Keychain: (&memKeychain{}).keychain()}
	_, ok, err := s.Account()
	require.NoError(t, err)
	require.False(t, ok)
	require.Empty(t, s.Marker())
	_, err = s.AccessToken(context.Background(), false)
	require.ErrorIs(t, err, ErrUnauthorized)
}

func TestParseGuilds(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		`[{"id":5,"name":"Chain Reaction","realm":"Normal-EU"}]`,
		`{"guilds":[{"id":5,"name":"Chain Reaction"}]}`,
		`{"data":[{"id":5,"name":"Chain Reaction"}]}`,
	} {
		g, err := parseGuilds([]byte(raw))
		require.NoError(t, err, raw)
		require.Len(t, g, 1)
		require.Equal(t, int64(5), g[0].ID)
		require.Equal(t, "Chain Reaction", g[0].Name)
	}
}

func TestOffsetZone(t *testing.T) {
	t.Parallel()
	require.Equal(t, "Etc/GMT-2", offsetZone(time.Date(2026, 12, 5, 20, 0, 0, 0, time.FixedZone("EET", 2*3600))))
	require.Equal(t, "Etc/GMT+5", offsetZone(time.Date(2026, 12, 5, 20, 0, 0, 0, time.FixedZone("EST", -5*3600))))
	require.Equal(t, "UTC", offsetZone(time.Date(2026, 12, 5, 20, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))))
	require.NotEmpty(t, TimeZone())
}
