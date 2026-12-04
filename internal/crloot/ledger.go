package crloot

import "github.com/Emyrk/chronicle-sidekick/internal/store"

// StoreLedger keeps the award fingerprints in Sidekick's state.json. They
// belong to one site: another server starts from an empty ledger.
type StoreLedger struct{ Store *store.Store }

// Load returns a copy of the fingerprints recorded for server.
func (l StoreLedger) Load(server string) map[string]string {
	st := l.Store.Get()
	out := map[string]string{}
	if st.CRLootServer != server {
		return out
	}
	for uid, fp := range st.CRLootSent {
		out[uid] = fp
	}
	return out
}

// Save replaces the recorded fingerprints with sent, for server.
func (l StoreLedger) Save(server string, sent map[string]string) error {
	copied := make(map[string]string, len(sent))
	for uid, fp := range sent {
		copied[uid] = fp
	}
	return l.Store.Update(func(s *store.State) {
		s.CRLootServer = server
		s.CRLootSent = copied
	})
}
