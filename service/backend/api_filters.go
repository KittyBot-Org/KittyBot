package backend

import (
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/db"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/internal/filters"
)

// handleSavedFilters lists the filter presets the user saved.
func (s *Server) handleSavedFilters(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	presets, err := s.Database.FilterPresets(r.Context(), current.UserID)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to get filter presets", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load your presets")
		return
	}
	writeJSON(w, http.StatusOK, presets)
}

type saveFilters struct {
	Name    string         `json:"name"`
	Filters jsontext.Value `json:"filters"`
}

// handleSaveFilters saves filters as one of the user's presets. A name they used already is replaced.
func (s *Server) handleSaveFilters(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	var body saveFilters
	if !decodeJSON(w, r, &body) {
		return
	}
	wanted, err := filters.Parse(body.Filters)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Those filters don't work")
		return
	}
	preset, err := s.Database.AddFilterPreset(r.Context(), current.UserID, body.Name, wanted)
	if err != nil {
		for _, known := range []error{db.ErrFilterPresetName, db.ErrFilterPresetEmpty, db.ErrTooManyFilterPreset} {
			if errors.Is(err, known) {
				message := known.Error()
				writeError(w, http.StatusBadRequest, strings.ToUpper(message[:1])+message[1:])
				return
			}
		}
		slog.ErrorContext(r.Context(), "failed to save filter preset", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to save the preset")
		return
	}
	writeJSON(w, http.StatusCreated, preset)
}

// handleDeleteFilters deletes one of the user's filter presets.
func (s *Server) handleDeleteFilters(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	id, err := strconv.ParseInt(r.PathValue("preset"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "Preset not found")
		return
	}
	deleted, err := s.Database.DeleteFilterPreset(r.Context(), dbsqlc.DeleteFilterPresetParams{ID: id, UserID: int64(current.UserID)})
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to delete filter preset", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to delete the preset")
		return
	}
	if deleted == 0 {
		writeError(w, http.StatusNotFound, "Preset not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
