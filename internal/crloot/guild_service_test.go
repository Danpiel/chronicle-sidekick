package crloot

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// withoutGuild is what the site decodes: the guild travels in the request.
func withoutGuild[T RosterEvent | BankLogEntry](list []T) []T {
	out := make([]T, len(list))
	for i, e := range list {
		switch x := any(&e).(type) {
		case *RosterEvent:
			x.Guild = ""
		case *BankLogEntry:
			x.Guild = ""
		}
		out[i] = e
	}
	return out
}

func TestGuildSync(t *testing.T) {
	t.Parallel()
	install := testInstall(t)
	h := newHarness(t, install)
	ctx := context.Background()
	g := guildSample()
	path := savedPath(install, "ACCOUNT1")
	writeSavedGuild(t, path, g, award("uid-1", 1))
	h.svc.Sync(ctx)

	st := h.svc.Status()
	require.Equal(t, StateConnected, st.State, "a refused guild is the feature's error, not the connection's")
	require.Equal(t, [][]string{{"uid-1"}}, h.site.postedUIDs(), "awards go up next to the guild data")
	h.site.mu.Lock()
	require.Equal(t, []rosterRequest{{Guild: "Chain Reaction", Events: withoutGuild([]RosterEvent{g.Roster[1], g.Roster[0]})}},
		h.site.rosterPosts, "one guild per request, oldest first")
	rosterBodies := h.site.rawBodies["/api/guild/roster"]
	require.Len(t, rosterBodies, 2)
	require.Equal(t, "Other Guild", rosterBodies[1]["guild"], "another guild's events go up on their own and are refused")
	require.Equal(t, []bankRequest{{Guild: "Chain Reaction", At: g.Bank.At, Money: 12345678, Tabs: g.Bank.Tabs, Log: withoutGuild(g.BankLog)}},
		h.site.bankPosts)
	bankBody := h.site.rawBodies["/api/guild/bank"][0]
	require.Equal(t, map[string]any{"index": 2.0, "name": "Пусто", "icon": 134400.0, "items": []any{}}, bankBody["tabs"].([]any)[1])
	require.Equal(t, map[string]any{
		"uid": "b-2", "tab": 1.0, "kind": "move", "name": "Тошка", "item": 13444.0, "itemName": "Major Mana Potion",
		"count": 1.0, "money": 0.0, "toTab": 2.0, "at": 1796410100.0,
	}, bankBody["log"].([]any)[1])
	require.Equal(t, []calendarRequest{{Guild: "Chain Reaction", At: g.Calendar.At, From: g.Calendar.From, To: g.Calendar.To,
		Events: g.Calendar.Events}}, h.site.calPosts)
	require.Equal(t, map[string]any{
		"uid": "cal-2", "title": "Собрание", "calendarType": "GUILD_ANNOUNCEMENT", "type": "meeting", "starts": 1796500000.0,
		"creator": "Данпиэль", "description": "",
	}, h.site.rawBodies["/api/guild/calendar"][0]["events"].([]any)[1])
	h.site.mu.Unlock()

	require.Equal(t, FeatureStatus{At: testNow, Count: 2, Note: NoteRosterUploaded, Err: "wrong_guild:Other Guild"}, st.Feature[FeatureRoster])
	require.Equal(t, FeatureStatus{At: testNow, Count: 4, Note: NoteBankUploaded}, st.Feature[FeatureBank], "2 tabs and 2 log entries")
	require.Equal(t, FeatureStatus{At: testNow, Count: 2, Note: NoteCalendarUploaded}, st.Feature[FeatureCalendar])
	require.Contains(t, h.notes.all(), Notice{Kind: NoticeWrongGuild, Detail: "Other Guild"})

	sent := h.st.Get().CRLootSent
	require.Equal(t, award("uid-1", 1).Fingerprint(), sent["uid-1"])
	require.Equal(t, g.Roster[0].Fingerprint(), sent["guild:roster:r-2"])
	require.Contains(t, sent, "guild:roster:r-1")
	require.NotContains(t, sent, "guild:roster:r-x", "refused: sent again after a restart")
	require.Contains(t, sent, "guild:banklog:b-1")
	require.Contains(t, sent, "guild:banklog:b-2")
	require.Equal(t, "1796413531", sent["guild:bank:Chain Reaction"])
	require.Equal(t, "1796413531", sent["guild:calendar:Chain Reaction"])

	// Nothing new: nothing goes up, the refused guild is not tried again.
	h.svc.Sync(ctx)
	require.Equal(t, 2, h.site.count(func(f *fakeSite) int { return len(f.rawBodies["/api/guild/roster"]) }))
	require.Equal(t, 1, h.site.count(func(f *fakeSite) int { return len(f.bankPosts) }))
	require.Equal(t, 1, h.site.count(func(f *fakeSite) int { return len(f.calPosts) }))
	require.Equal(t, "wrong_guild:Other Guild", h.svc.Status().Feature[FeatureRoster].Err)
	require.Len(t, h.notes.all(), 2, "awards uploaded and wrong guild, once each")

	// New and changed entries and a newer bank go up; the calendar did not change.
	g.Roster = append(g.Roster, RosterEvent{UID: "r-3", Kind: "leave", Name: "Тошка", Guild: "Chain Reaction", At: 1796414000})
	g.Bank.At += 100
	g.BankLog[0].Count = 6
	g.BankLog = append(g.BankLog, BankLogEntry{UID: "b-3", Kind: "depositMoney", Name: "Кексик", Money: 500000, At: 1796410200})
	writeSavedGuild(t, path, g, award("uid-1", 1))
	h.svc.Sync(ctx)
	h.site.mu.Lock()
	require.Len(t, h.site.rosterPosts, 2)
	require.Equal(t, withoutGuild(g.Roster[3:]), h.site.rosterPosts[1].Events)
	require.Len(t, h.site.bankPosts, 2)
	require.Equal(t, g.Bank.At, h.site.bankPosts[1].At)
	require.Len(t, h.site.bankPosts[1].Tabs, 2)
	require.Equal(t, []string{"b-1", "b-3"}, []string{h.site.bankPosts[1].Log[0].UID, h.site.bankPosts[1].Log[1].UID})
	require.Len(t, h.site.calPosts, 1)
	h.site.mu.Unlock()
	st = h.svc.Status()
	require.Equal(t, 1, st.Feature[FeatureRoster].Count)
	require.Equal(t, 4, st.Feature[FeatureBank].Count)
	require.Equal(t, 2, st.Feature[FeatureCalendar].Count, "kept from the last upload")

	// A restart does not resend; the refused guild is tried once more.
	restarted := h.newService()
	restarted.Sync(ctx)
	require.Equal(t, 4, h.site.count(func(f *fakeSite) int { return len(f.rawBodies["/api/guild/roster"]) }))
	require.Equal(t, 2, h.site.count(func(f *fakeSite) int { return len(f.bankPosts) }))
	require.Equal(t, 1, h.site.count(func(f *fakeSite) int { return len(f.calPosts) }))

	// Entries no file has any more are forgotten; the awards are kept.
	g.Roster, g.BankLog = g.Roster[2:], nil
	writeSavedGuild(t, path, g, award("uid-1", 1))
	restarted.Sync(ctx)
	sent = h.st.Get().CRLootSent
	require.NotContains(t, sent, "guild:roster:r-1")
	require.Contains(t, sent, "guild:roster:r-3")
	require.NotContains(t, sent, "guild:banklog:b-1")
	require.Contains(t, sent, "uid-1")
	require.Contains(t, sent, "guild:bank:Chain Reaction")
}

func TestGuildFeaturesOff(t *testing.T) {
	t.Parallel()
	install := testInstall(t)
	h := newHarness(t, install)
	ctx := context.Background()
	h.setFeatures(Features{})
	h.site.set(func(f *fakeSite) {
		f.sync.Events = []Event{{ID: "raid-12", Title: "Огненные Недра", Starts: 1796420700, Kind: "raid", ZoneName: "Огненные Недра",
			Signups: 18, URL: "https://cr.danpiel.net/loot/12"}}
	})
	writeSavedGuild(t, savedPath(install, "ACCOUNT1"), guildSample(), award("uid-1", 1))
	h.svc.Sync(ctx)

	require.Empty(t, h.site.postedUIDs(), "loot off: no award uploads")
	h.site.mu.Lock()
	require.Empty(t, h.site.rawBodies)
	h.site.mu.Unlock()
	content, err := os.ReadFile(LootSyncPath(install))
	require.NoError(t, err)
	require.Contains(t, string(content),
		"\tfeatures = { loot = false, roster = false, bank = false, calendar = false, events = false },\n\traids = {},\n\tevents = {},\n}\n")
	st := h.svc.Status()
	require.Equal(t, StateConnected, st.State)
	require.Equal(t, Features{}, st.Features)
	require.Zero(t, st.Raids)
	require.True(t, st.HaveRaids)
	for _, name := range FeatureNames {
		require.Equal(t, FeatureStatus{}, st.Feature[name], name)
	}
	require.Empty(t, h.st.Get().CRLootSent)

	// Switching roster and events on rewrites the file from the cached answer
	// (the site says 304) and sends the roster only.
	h.setFeatures(Features{Roster: true, Events: true})
	h.svc.Sync(ctx)
	require.Equal(t, 1, h.site.count(func(f *fakeSite) int { return f.conditional }))
	content, err = os.ReadFile(LootSyncPath(install))
	require.NoError(t, err)
	want, _ := RenderLootSync(h.site.srv.URL, &h.site.sync, Features{Roster: true, Events: true})
	require.Equal(t, string(want), string(content))
	require.Contains(t, string(content), "\traids = {},\n\tevents = {\n\t\t{ id = \"raid-12\"")
	require.Empty(t, h.site.postedUIDs())
	h.site.mu.Lock()
	require.Len(t, h.site.rosterPosts, 1)
	require.Empty(t, h.site.bankPosts)
	require.Empty(t, h.site.calPosts)
	h.site.mu.Unlock()
	st = h.svc.Status()
	require.Equal(t, FeatureStatus{At: testNow, Count: 1, Note: NoteEventsWritten}, st.Feature[FeatureEvents])
	require.Equal(t, FeatureStatus{At: testNow, Count: 2, Note: NoteRosterUploaded, Err: "wrong_guild:Other Guild"}, st.Feature[FeatureRoster])

	// Switched off again: the feature's error is cleared, what moved is kept.
	h.setFeatures(Features{Events: true})
	h.svc.Sync(ctx)
	st = h.svc.Status()
	require.Equal(t, FeatureStatus{At: testNow, Count: 2, Note: NoteRosterUploaded}, st.Feature[FeatureRoster])
}

func TestGuildBankLogInBatches(t *testing.T) {
	t.Parallel()
	install := testInstall(t)
	h := newHarness(t, install)
	h.setFeatures(Features{Bank: true, Calendar: true})
	h.site.set(func(f *fakeSite) { f.bankTabs = "stale" })
	g := guildSample()
	g.BankLog = nil
	for i := range 450 {
		g.BankLog = append(g.BankLog, BankLogEntry{UID: fmt.Sprintf("b-%03d", i), Kind: "deposit", Name: "Тошка", Item: 1, Count: 1, At: int64(1000 + i)})
	}
	g.Calendar.Events = nil
	for i := range 250 {
		g.Calendar.Events = append(g.Calendar.Events, CalendarEvent{UID: fmt.Sprintf("cal-%03d", i), Starts: int64(5000 - i)})
	}
	writeSavedGuild(t, savedPath(install, "ACCOUNT1"), g)
	h.svc.Sync(context.Background())

	h.site.mu.Lock()
	require.Len(t, h.site.bankPosts, 3)
	first, second, third := h.site.bankPosts[0], h.site.bankPosts[1], h.site.bankPosts[2]
	require.Len(t, first.Log, 200)
	require.Equal(t, "b-000", first.Log[0].UID)
	require.Len(t, first.Tabs, 2)
	require.Equal(t, int64(12345678), first.Money)
	for _, later := range []bankRequest{second, third} {
		require.Empty(t, later.Tabs, "only the first request replaces tabs")
		require.NotNil(t, later.Tabs)
		require.Equal(t, int64(-1), later.Money)
		require.Equal(t, g.Bank.At, later.At)
	}
	require.Len(t, second.Log, 200)
	require.Len(t, third.Log, 50)
	require.Len(t, h.site.calPosts, 1)
	require.Len(t, h.site.calPosts[0].Events, MaxGuildEntriesPerRequest, "a calendar is one snapshot: the soonest events")
	require.Equal(t, int64(5000-249), h.site.calPosts[0].Events[0].Starts)
	h.site.mu.Unlock()

	st := h.svc.Status()
	require.Equal(t, FeatureStatus{At: testNow, Count: 450, Note: NoteBankStale}, st.Feature[FeatureBank], "stale tabs are not counted")
	n := 0
	for key := range h.st.Get().CRLootSent {
		if strings.HasPrefix(key, "guild:banklog:") {
			n++
		}
	}
	require.Equal(t, 450, n)
}

func TestGuildSiteErrors(t *testing.T) {
	t.Parallel()
	install := testInstall(t)
	h := newHarness(t, install)
	ctx := context.Background()
	writeSavedGuild(t, savedPath(install, "ACCOUNT1"), guildSample(), award("uid-1", 1))

	// A site without the guild API yet: the features show it, loot works.
	h.site.set(func(f *fakeSite) { f.guildStatus = http.StatusNotFound })
	h.svc.Sync(ctx)
	st := h.svc.Status()
	require.Equal(t, StateConnected, st.State)
	require.Equal(t, [][]string{{"uid-1"}}, h.site.postedUIDs())
	for _, name := range []string{FeatureRoster, FeatureBank, FeatureCalendar} {
		require.Equal(t, FeatureStatus{Err: "http:404"}, st.Feature[name], name)
	}
	for key := range h.st.Get().CRLootSent {
		require.False(t, strings.HasPrefix(key, "guild:"), key)
	}

	// Fixed: everything goes up and the errors clear.
	h.site.set(func(f *fakeSite) { f.guildStatus = 0 })
	h.svc.Sync(ctx)
	st = h.svc.Status()
	require.Equal(t, "wrong_guild:Other Guild", st.Feature[FeatureRoster].Err)
	require.Empty(t, st.Feature[FeatureBank].Err)
	require.Empty(t, st.Feature[FeatureCalendar].Err)

	// 403 on a guild endpoint: no longer an officer.
	g := guildSample()
	g.Bank.At++
	writeSavedGuild(t, savedPath(install, "ACCOUNT1"), g, award("uid-1", 1))
	h.site.set(func(f *fakeSite) { f.guildStatus = http.StatusForbidden })
	h.svc.Sync(ctx)
	require.Equal(t, StateNotOfficer, h.svc.Status().State)
	require.NotEmpty(t, h.keys.get())
}
