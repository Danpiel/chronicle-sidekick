package upload_test

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Danpiel/cr-sidekick/internal/upload"
)

func TestUpload(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "WoWCombatLog.txt")
	require.NoError(t, os.WriteFile(path, []byte("1/1 20:00:00.000  COMBAT_LOG_VERSION,22\nmore bytes appended later"), 0o644))
	const size = 42 // only this much is sent even though the file is larger

	respond := func(status int, body string) (*upload.Client, *http.Request, *string) {
		var gotReq http.Request
		var gotBody string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotReq = *r.Clone(context.Background())
			require.NoError(t, r.ParseMultipartForm(1<<20))
			f, h, err := r.FormFile("combat_log")
			require.NoError(t, err)
			require.Equal(t, "WoWCombatLog.txt.gz", h.Filename)
			zr, err := gzip.NewReader(f)
			require.NoError(t, err)
			b, err := io.ReadAll(zr)
			require.NoError(t, err)
			gotBody = string(b)
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return &upload.Client{BaseURL: srv.URL, Token: "tok", Format: "v22-cleu", Flavor: "vanilla,wow-forever"}, &gotReq, &gotBody
	}

	t.Run("created", func(t *testing.T) {
		t.Parallel()
		c, req, body := respond(201, `{"log_id":"abc","file_ids":[]}`)
		res, err := c.Upload(context.Background(), path, "chr1-11-abcd", size)
		require.NoError(t, err)
		require.Equal(t, "abc", res.LogID)
		require.Equal(t, c.BaseURL+"/logs/abc", res.ReportURL)
		require.False(t, res.Duplicate)
		require.Equal(t, "Bearer tok", req.Header.Get("Authorization"))
		require.Equal(t, "/api/v1/raidlogs/logs/upload-v2", req.URL.Path)
		require.Equal(t, "v22-cleu", req.URL.Query().Get("format"))
		require.Equal(t, "vanilla,wow-forever", req.URL.Query().Get("flavor"))
		require.Equal(t, "chr1-11-abcd", req.Header.Get("X-Chronicle-Source-Id"))
		require.Len(t, *body, size)
	})

	t.Run("append", func(t *testing.T) {
		t.Parallel()
		c, req, _ := respond(200, `{"log_id":"group-id","url":"/logs/group-id"}`)
		c.AppendLogID = "group-id"
		c.UploadID = "550e8400-e29b-41d4-a716-446655440000"
		c.ChunkSequence = 2
		res, err := c.Upload(context.Background(), path, "chr1-11-abcd", size)
		require.NoError(t, err)
		require.Equal(t, "group-id", res.LogID)
		require.Equal(t, "/api/v1/raidlogs/logs/group-id/append", req.URL.Path)
		require.Equal(t, "550e8400-e29b-41d4-a716-446655440000", req.Header.Get("X-Chronicle-Upload-ID"))
		require.Equal(t, "2", req.Header.Get("X-Chronicle-Chunk-Sequence"))
		require.Equal(t, "v22-cleu", req.URL.Query().Get("format"))
		require.Equal(t, "vanilla,wow-forever", req.URL.Query().Get("flavor"))
	})

	t.Run("append validates upload identity", func(t *testing.T) {
		t.Parallel()
		c := &upload.Client{BaseURL: "http://127.0.0.1:1", Token: "tok", AppendLogID: "abc"}
		_, err := c.Upload(context.Background(), path, "", size)
		require.ErrorContains(t, err, "valid upload ID")

		c.UploadID = "not-a-uuid"
		_, err = c.Upload(context.Background(), path, "", size)
		require.ErrorContains(t, err, "valid upload ID")

		c.UploadID = "550e8400-e29b-41d4-a716-446655440000"
		_, err = c.Upload(context.Background(), path, "", size)
		require.ErrorContains(t, err, "positive chunk sequence")
	})

	t.Run("sidekick storage", func(t *testing.T) {
		t.Parallel()
		storagePath := filepath.Join(t.TempDir(), "Chronicle.lua")
		require.NoError(t, os.WriteFile(storagePath, []byte("ChronicleDB = {}"), 0o644))
		var content, filename, contentType string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, r.ParseMultipartForm(1<<20))
			f, h, err := r.FormFile("sidekick_storage")
			require.NoError(t, err)
			b, err := io.ReadAll(f)
			require.NoError(t, err)
			content = string(b)
			filename = h.Filename
			contentType = h.Header.Get("Content-Type")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"log_id":"abc"}`))
		}))
		t.Cleanup(srv.Close)
		c := &upload.Client{BaseURL: srv.URL, Token: "tok", SidekickStoragePath: storagePath}
		_, err := c.Upload(context.Background(), path, "", size)
		require.NoError(t, err)
		require.Equal(t, "ChronicleDB = {}", content)
		require.Equal(t, "Chronicle.lua", filename)
		require.Equal(t, "text/plain", contentType)
	})

	t.Run("append includes sidekick storage", func(t *testing.T) {
		t.Parallel()
		storagePath := filepath.Join(t.TempDir(), "Chronicle.lua")
		require.NoError(t, os.WriteFile(storagePath, []byte("ChronicleDB = {append=true}"), 0o644))
		var content string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "/api/v1/raidlogs/logs/group-id/append", r.URL.Path)
			require.NoError(t, r.ParseMultipartForm(1<<20))
			f, _, err := r.FormFile("sidekick_storage")
			require.NoError(t, err)
			b, err := io.ReadAll(f)
			require.NoError(t, err)
			content = string(b)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"log_id":"group-id"}`))
		}))
		t.Cleanup(srv.Close)
		c := &upload.Client{
			BaseURL: srv.URL, Token: "tok", SidekickStoragePath: storagePath,
			AppendLogID: "group-id", UploadID: "550e8400-e29b-41d4-a716-446655440000", ChunkSequence: 1,
		}
		_, err := c.Upload(context.Background(), path, "", size)
		require.NoError(t, err)
		require.Equal(t, "ChronicleDB = {append=true}", content)
	})

	t.Run("forever scouting", func(t *testing.T) {
		t.Parallel()
		scoutingPath := filepath.Join(t.TempDir(), "sidekick-events-v1.json")
		const artifact = `{"schema_version":1,"kind":"sidekick-events","sources":[]}`
		require.NoError(t, os.WriteFile(scoutingPath, []byte(artifact), 0o600))
		var content, filename, contentType string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, r.ParseMultipartForm(1<<20))
			f, h, err := r.FormFile("forever_events")
			require.NoError(t, err)
			b, err := io.ReadAll(f)
			require.NoError(t, err)
			content = string(b)
			filename = h.Filename
			contentType = h.Header.Get("Content-Type")
			_, _, err = r.FormFile("sidekick_storage")
			require.ErrorIs(t, err, http.ErrMissingFile)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"log_id":"abc"}`))
		}))
		t.Cleanup(srv.Close)
		c := &upload.Client{BaseURL: srv.URL, Token: "tok", ForeverScoutingPath: scoutingPath}
		_, err := c.Upload(context.Background(), path, "", size)
		require.NoError(t, err)
		require.Equal(t, artifact, content)
		require.Equal(t, "sidekick-events-v1.json", filename)
		require.Equal(t, "application/json", contentType)
	})

	t.Run("tenant defaults need no parse query", func(t *testing.T) {
		t.Parallel()
		c, req, _ := respond(201, `{"log_id":"abc"}`)
		c.Format, c.Flavor = "", ""
		_, err := c.Upload(context.Background(), path, "", size)
		require.NoError(t, err)
		require.Empty(t, req.URL.RawQuery)
	})

	t.Run("server provided url wins", func(t *testing.T) {
		t.Parallel()
		c, _, _ := respond(200, `{"log_id":"abc","url":"/logs/abc?x=1"}`)
		res, err := c.Upload(context.Background(), path, "", size)
		require.NoError(t, err)
		require.Equal(t, c.BaseURL+"/logs/abc?x=1", res.ReportURL)
	})

	t.Run("no source id sends no header", func(t *testing.T) {
		t.Parallel()
		c, req, _ := respond(201, `{"log_id":"abc"}`)
		_, err := c.Upload(context.Background(), path, "", size)
		require.NoError(t, err)
		require.Empty(t, req.Header.Values("X-Chronicle-Source-Id"))
	})

	t.Run("duplicate in a 200", func(t *testing.T) {
		t.Parallel()
		c, _, _ := respond(200, `{"log_id":"abc","url":"/logs/abc","duplicate":true}`)
		res, err := c.Upload(context.Background(), path, "chr1-11-abcd", size)
		require.NoError(t, err)
		require.True(t, res.Duplicate)
		require.Equal(t, c.BaseURL+"/logs/abc", res.ReportURL)
	})

	t.Run("duplicate", func(t *testing.T) {
		t.Parallel()
		c, _, _ := respond(400, `{"message":"A log file with the same contents has already been uploaded by you","link":"/logs/file/deadbeef"}`)
		res, err := c.Upload(context.Background(), path, "", size)
		require.NoError(t, err)
		require.True(t, res.Duplicate)
		require.Equal(t, c.BaseURL+"/logs/file/deadbeef", res.ReportURL)
	})

	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()
		c, _, _ := respond(401, `{"message":"nope"}`)
		_, err := c.Upload(context.Background(), path, "", size)
		require.ErrorIs(t, err, upload.ErrUnauthorized)
		require.False(t, upload.Retryable(err))
	})

	t.Run("structured error detail", func(t *testing.T) {
		t.Parallel()
		c, _, _ := respond(400, `{"message":"Invalid Format","Detail":"expected a Wrath 3.3.5a combat log"}`)
		_, err := c.Upload(context.Background(), path, "", size)
		require.EqualError(t, err, "upload failed (HTTP 400): Invalid Format: expected a Wrath 3.3.5a combat log")
	})

	t.Run("server error is retryable, bad request is not", func(t *testing.T) {
		t.Parallel()
		c, _, _ := respond(503, ``)
		_, err := c.Upload(context.Background(), path, "", size)
		require.True(t, upload.Retryable(err))

		c, _, _ = respond(400, `{"message":"bad log"}`)
		_, err = c.Upload(context.Background(), path, "", size)
		require.Error(t, err)
		require.False(t, upload.Retryable(err))
	})

	t.Run("offline is retryable", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		c := &upload.Client{BaseURL: url, Token: "tok"}
		_, err := c.Upload(context.Background(), path, "", size)
		require.Error(t, err)
		require.True(t, upload.Retryable(err))
	})

	t.Run("no token", func(t *testing.T) {
		t.Parallel()
		c := &upload.Client{BaseURL: "http://127.0.0.1:1"}
		_, err := c.Upload(context.Background(), path, "", size)
		require.ErrorIs(t, err, upload.ErrUnauthorized)
	})
}

func TestIsQuotaError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "Chronicle storage limit",
			err: &upload.Error{
				Status: 400, Message: "storage limit exceeded",
				Detail: "This append would exceed the storage limit of 10 GB; delete log files to free up space",
			},
			want: true,
		},
		{name: "rate limit", err: &upload.Error{Status: 429, Message: "Too Many Requests"}},
		{name: "unrelated bad request", err: &upload.Error{Status: 400, Message: "Invalid Format"}},
		{name: "network error", err: errors.New("connection reset")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, upload.IsQuotaError(tt.err))
		})
	}
}

func TestUploadFast(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "WoWCombatLog.txt")
	require.NoError(t, os.WriteFile(path, []byte("some combat"), 0o644))
	// Byte 8 of a gzip stream is XFL: 4 is "fastest", 0 is the default level.
	xfl := func(fast bool) byte {
		var got byte
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, r.ParseMultipartForm(1<<20))
			f, _, err := r.FormFile("combat_log")
			require.NoError(t, err)
			b, err := io.ReadAll(f)
			require.NoError(t, err)
			got = b[8]
			w.WriteHeader(http.StatusCreated)
		}))
		defer srv.Close()
		c := upload.Client{BaseURL: srv.URL, Token: "tok", Fast: fast}
		_, err := c.Upload(context.Background(), path, "", 11)
		require.NoError(t, err)
		return got
	}
	require.Equal(t, byte(4), xfl(true))
	require.Equal(t, byte(0), xfl(false))
}

func TestPing(t *testing.T) {
	t.Parallel()
	for status, ok := range map[int]bool{400: true, 401: true, 403: true, 404: false, 405: false, 503: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		t.Cleanup(srv.Close)
		err := upload.Ping(context.Background(), nil, srv.URL)
		if ok {
			require.NoError(t, err, "HTTP %d", status)
			continue
		}
		var nc *upload.NotChronicleError
		require.ErrorAs(t, err, &nc, "HTTP %d", status)
	}
}

func TestHave(t *testing.T) {
	t.Parallel()

	respond := func(status int, body string) (*upload.Client, *http.Request) {
		var gotReq http.Request
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotReq = *r.Clone(context.Background())
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return &upload.Client{BaseURL: srv.URL, Token: "tok"}, &gotReq
	}

	t.Run("found", func(t *testing.T) {
		t.Parallel()
		c, req := respond(200, `{"log_id":"abc","size":4096,"url":"/logs/abc"}`)
		have, err := c.Have(context.Background(), "chr1-11-abcd")
		require.NoError(t, err)
		require.Equal(t, int64(4096), have.Size)
		require.Equal(t, c.BaseURL+"/logs/abc", have.ReportURL)
		require.Equal(t, "/api/v1/raidlogs/logs/by-source-id/chr1-11-abcd", req.URL.Path)
		require.Equal(t, "Bearer tok", req.Header.Get("Authorization"))
	})

	t.Run("server has nothing", func(t *testing.T) {
		t.Parallel()
		c, _ := respond(404, `{"message":"No log has been uploaded under that source id."}`)
		have, err := c.Have(context.Background(), "chr1-11-abcd")
		require.NoError(t, err)
		require.Zero(t, have.Size)
		require.Empty(t, have.ReportURL)
	})

	t.Run("server without the route", func(t *testing.T) {
		t.Parallel()
		c, _ := respond(405, ``)
		have, err := c.Have(context.Background(), "chr1-11-abcd")
		require.NoError(t, err)
		require.Zero(t, have.Size)
	})

	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()
		c, _ := respond(401, `{"message":"nope"}`)
		_, err := c.Have(context.Background(), "chr1-11-abcd")
		require.ErrorIs(t, err, upload.ErrUnauthorized)
	})

	t.Run("server error", func(t *testing.T) {
		t.Parallel()
		c, _ := respond(503, ``)
		_, err := c.Have(context.Background(), "chr1-11-abcd")
		require.Error(t, err)
		require.True(t, upload.Retryable(err))
	})

	t.Run("no token, no source id", func(t *testing.T) {
		t.Parallel()
		c, req := respond(200, `{"size":1}`)
		c.Token = ""
		_, err := c.Have(context.Background(), "chr1-11-abcd")
		require.ErrorIs(t, err, upload.ErrUnauthorized)

		c.Token = "tok"
		have, err := c.Have(context.Background(), "")
		require.NoError(t, err)
		require.Zero(t, have.Size)
		require.Empty(t, req.URL, "neither case reaches the server")
	})
}

func TestProcessing(t *testing.T) {
	t.Parallel()
	const logID = "550e8400-e29b-41d4-a716-446655440000"
	t.Run("processing", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "/api/v1/raidlogs/logs/"+logID, r.URL.Path)
			require.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
			_, _ = w.Write([]byte(`{"status":{"state":"running"}}`))
		}))
		t.Cleanup(srv.Close)
		result, err := (&upload.Client{BaseURL: srv.URL, Token: "tok"}).Processing(context.Background(), logID)
		require.NoError(t, err)
		require.Equal(t, "processing", result.State)
	})
	t.Run("completed instances", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"status":{"state":"completed","output":{"instances":[{"id":"11111111-1111-1111-1111-111111111111","name":"Molten Core","slug":"molten-core-abc"},{"id":"22222222-2222-2222-2222-222222222222","name":"Blackwing Lair","slug":"blackwing-lair-def"}]}}}`))
		}))
		t.Cleanup(srv.Close)
		result, err := (&upload.Client{BaseURL: srv.URL, Token: "tok"}).Processing(context.Background(), logID)
		require.NoError(t, err)
		require.Equal(t, "complete", result.State)
		require.Equal(t, []upload.Instance{
			{ID: "11111111-1111-1111-1111-111111111111", Name: "Molten Core", URL: srv.URL + "/instances/molten-core-abc"},
			{ID: "22222222-2222-2222-2222-222222222222", Name: "Blackwing Lair", URL: srv.URL + "/instances/blackwing-lair-def"},
		}, result.Instances)
	})
	t.Run("discarded with reconstructed output", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"status":{"state":"discarded","output":{"instances":[{"id":"11111111-1111-1111-1111-111111111111","name":"Molten Core","slug":"molten-core-abc"}]}}}`))
		}))
		t.Cleanup(srv.Close)
		result, err := (&upload.Client{BaseURL: srv.URL, Token: "tok"}).Processing(context.Background(), logID)
		require.NoError(t, err)
		require.Equal(t, "complete", result.State)
		require.Len(t, result.Instances, 1)
	})
	t.Run("discarded", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"status":{"state":"discarded","errors":[{"error":"parser failed"}]}}`))
		}))
		t.Cleanup(srv.Close)
		result, err := (&upload.Client{BaseURL: srv.URL, Token: "tok"}).Processing(context.Background(), logID)
		require.NoError(t, err)
		require.Equal(t, "failed", result.State)
		require.Equal(t, "Chronicle could not process this log.", result.Message)
	})
}

func TestReprocess(t *testing.T) {
	t.Parallel()
	const logID = "550e8400-e29b-41d4-a716-446655440000"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/api/v1/raidlogs/logs/"+logID+"/reparse", r.URL.Path)
		require.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(srv.Close)
	require.NoError(t, (&upload.Client{BaseURL: srv.URL, Token: "tok"}).Reprocess(context.Background(), logID))
}
