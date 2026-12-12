package httpapi

import (
	"encoding/json"
	"net/http"
	"time"
)

// stationRevision is one row from the stations service. SavedBy is a user id.
type stationRevision struct {
	Revision int       `json:"revision"`
	SavedBy  *string   `json:"savedBy"`
	SavedAt  time.Time `json:"savedAt"`
	Changed  []string  `json:"changed"`
}

// ListStationConfigRevisions implements ServerInterface.
func (h *Server) ListStationConfigRevisions(w http.ResponseWriter, r *http.Request, stationID string) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	raw, err := h.stations.History(r.Context(), stationID)
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	var body struct {
		Revisions []stationRevision `json:"revisions"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		h.log.Error("config history", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	revs := body.Revisions
	if len(revs) > 100 {
		revs = revs[:100]
	}
	names, ok := h.revisionNames(w, r, revs)
	if !ok {
		return
	}
	out := make([]ConfigRevision, 0, len(revs))
	for _, rev := range revs {
		changed := rev.Changed
		if changed == nil {
			changed = []string{}
		}
		out = append(out, ConfigRevision{
			Revision: rev.Revision,
			SavedBy:  displayName(rev.SavedBy, names),
			SavedAt:  rev.SavedAt,
			Changed:  changed,
		})
	}
	writeJSON(w, http.StatusOK, ConfigRevisionList{Revisions: out})
}

// GetStationConfigRevision implements ServerInterface.
func (h *Server) GetStationConfigRevision(w http.ResponseWriter, r *http.Request, stationID string, revision int) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	raw, err := h.stations.ConfigAt(r.Context(), stationID, revision)
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	writeRawJSON(w, http.StatusOK, raw)
}

// revisionNames maps saver user ids to display names. Accounts is not called
// when no revision names a saver. ok is false when the lookup fails; the 500
// response is already written and no revision list is returned.
func (h *Server) revisionNames(w http.ResponseWriter, r *http.Request, revs []stationRevision) (map[string]string, bool) {
	ids := distinctSavers(revs)
	if len(ids) == 0 {
		return nil, true
	}
	users, err := h.users.Users(r.Context(), ids)
	if err != nil {
		h.log.Error("config history users", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return nil, false
	}
	names := make(map[string]string, len(users))
	for _, user := range users {
		names[user.ID] = user.DisplayName
	}
	return names, true
}

func distinctSavers(revs []stationRevision) []string {
	seen := make(map[string]struct{}, len(revs))
	ids := make([]string, 0)
	for _, rev := range revs {
		if rev.SavedBy == nil {
			continue
		}
		id := *rev.SavedBy
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

func displayName(id *string, names map[string]string) *string {
	if id == nil {
		return nil
	}
	name, ok := names[*id]
	if !ok {
		return nil
	}
	return &name
}
