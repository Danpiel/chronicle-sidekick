package main

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Emyrk/chronicle-sidekick/internal/flogs"
	"github.com/Emyrk/chronicle-sidekick/internal/store"
	"github.com/Emyrk/chronicle-sidekick/internal/ui"
	"github.com/Emyrk/chronicle-sidekick/internal/upload"
)

func TestUploadTargetDefaultsToForeverLogs(t *testing.T) {
	t.Parallel()
	require.Equal(t, ui.TargetForeverLogs, uploadTarget(store.State{}))
	require.Equal(t, ui.TargetForeverLogs, uploadTarget(store.State{UploadTarget: "bogus"}))
	require.Equal(t, ui.TargetChronicle, uploadTarget(store.State{UploadTarget: ui.TargetChronicle}))
}

func TestLogStartTimeFromTheClientsName(t *testing.T) {
	t.Parallel()
	got, ok := logStartTime("WoWCombatLog-120526_201455.txt")
	require.True(t, ok)
	require.Equal(t, time.Date(2026, 12, 5, 20, 14, 55, 0, time.Local), got)
	_, ok = logStartTime("WoWCombatLog.txt")
	require.False(t, ok)
	_, ok = logStartTime("Dec_05_26_21_51_CombatLog.txt")
	require.False(t, ok)
}

func TestReportTitle(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 5, 20, 14, 55, 0, time.Local)
	require.Equal(t, "Chain Reaction 2026-12-05 20:14", reportTitle("Chain Reaction", start))
	require.Equal(t, "WoW Forever 2026-12-05 20:14", reportTitle("", start))
}

func TestForeverLogsGuild(t *testing.T) {
	t.Parallel()
	one := []store.ForeverLogsGuild{{ID: 5, Name: "Chain Reaction"}}
	two := append([]store.ForeverLogsGuild{{ID: 9, Name: "Other"}}, one...)

	id, name := foreverLogsGuild(store.State{ForeverLogsGuilds: one})
	require.Equal(t, int64(5), id, "the only guild is the default")
	require.Equal(t, "Chain Reaction", name)

	id, _ = foreverLogsGuild(store.State{ForeverLogsGuilds: two})
	require.Zero(t, id, "with several guilds nothing is guessed")

	id, _ = foreverLogsGuild(store.State{ForeverLogsGuilds: two, ForeverLogsGuildSet: true, ForeverLogsGuildID: 5})
	require.Equal(t, int64(5), id)

	id, _ = foreverLogsGuild(store.State{ForeverLogsGuilds: one, ForeverLogsGuildSet: true, ForeverLogsGuildID: 0})
	require.Zero(t, id, "a chosen personal log stays personal")

	id, _ = foreverLogsGuild(store.State{ForeverLogsGuilds: one, ForeverLogsGuildSet: true, ForeverLogsGuildID: 77})
	require.Zero(t, id, "a guild the account left is not used")
}

func TestUploadErrorKeepsTheEnginesRetryRules(t *testing.T) {
	t.Parallel()
	require.ErrorIs(t, uploadError(flogs.ErrUnauthorized), upload.ErrUnauthorized)

	var e *upload.Error
	require.True(t, errors.As(uploadError(&flogs.Error{Status: http.StatusBadGateway, Message: "down"}), &e))
	require.True(t, upload.Retryable(e))

	require.True(t, errors.As(uploadError(&flogs.TooLargeError{Size: 101 << 20}), &e))
	require.Equal(t, http.StatusRequestEntityTooLarge, e.Status)
	require.False(t, upload.Retryable(e))
}
