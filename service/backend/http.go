package backend

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/disgoorg/snowflake/v2"
)

// maxBodySize caps request bodies; the biggest is a tag's content.
const maxBodySize = 1 << 20

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// writeError answers with {"error": message}, which the website shows to the user.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodySize))
	if err := decoder.Decode(v); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "That is too long")
			return false
		}
		writeError(w, http.StatusBadRequest, "Invalid request body")
		return false
	}
	return true
}

func pathID(r *http.Request, name string) (snowflake.ID, bool) {
	id, err := snowflake.Parse(r.PathValue(name))
	return id, err == nil && id != 0
}

func pathInt(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

// Snowflake is a snowflake that JSON reads from a string or a number and writes as a string,
// since JavaScript numbers can't hold them. Zero means unset and is written as null.
type Snowflake snowflake.ID

func (s Snowflake) MarshalJSON() ([]byte, error) {
	if s == 0 {
		return []byte("null"), nil
	}
	return json.Marshal(snowflake.ID(s).String())
}

func (s *Snowflake) UnmarshalJSON(data []byte) error {
	text := strings.Trim(string(data), `"`)
	if text == "" || text == "null" || text == "0" || text == "-1" {
		*s = 0
		return nil
	}
	id, err := snowflake.Parse(text)
	if err != nil {
		return err
	}
	*s = Snowflake(id)
	return nil
}

// storedID turns the -1 the database stores for unset ids into 0.
func storedID(id int64) Snowflake {
	if id <= 0 {
		return 0
	}
	return Snowflake(id)
}

// dbID turns an unset id into the -1 the database stores for it.
func dbID(id Snowflake) int64 {
	if id == 0 {
		return -1
	}
	return int64(id)
}

// sameOrigin guards the requests that change something against other sites submitting them in a user's name.
// Browsers send Origin with them; requests without one don't come from a browser page.
func (s *Server) sameOrigin(next http.Handler) http.Handler {
	public, _ := url.Parse(s.Config.Backend.PublicURL)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		// Bot lists post their vote webhooks from their own servers.
		if strings.HasPrefix(r.URL.Path, "/webhooks/") {
			next.ServeHTTP(w, r)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			parsed, err := url.Parse(origin)
			if err != nil || (parsed.Host != r.Host && (public == nil || parsed.Host != public.Host)) {
				writeError(w, http.StatusForbidden, "Cross-site requests are not allowed")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// securityHeaders sets the headers every response gets.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}
