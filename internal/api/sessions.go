package api

import (
	"net/http"
	"time"

	"github.com/gotry-io/webb/internal/session"
	"github.com/gotry-io/webb/internal/store"
	"github.com/gotry-io/webb/internal/wire"
)

// A holding is what is told of a session: for which hosts it is, and nothing that would
// log anyone in.
type holding struct {
	Name              string    `json:"name"`
	Hosts             []string  `json:"hosts"`
	CookieCount       int       `json:"cookie_count"`
	LocalStorageCount int       `json:"local_storage_count"`
	CreatedAt         time.Time `json:"created_at"`
	RenewedAt         time.Time `json:"renewed_at,omitzero"`
	ExpiresAt         time.Time `json:"expires_at,omitzero"`
}

func holdingOf(s *store.Session) *holding {
	return &holding{s.Name, s.State.Hosts, len(s.State.Cookies), s.State.Entries(), s.Created, s.Renewed, s.State.Ends()}
}

func noSession(err error) error { return none(err, unknownSession, "there is no such session") }

func (s *Server) session(w http.ResponseWriter, r *http.Request) error {
	return s.showSession(w, r, http.StatusOK)
}

func (s *Server) showSession(w http.ResponseWriter, r *http.Request, status int) error {
	held, err := s.Store.Session(r.Context(), r.PathValue("name"))
	if err != nil {
		return noSession(err)
	}
	return answer(w, status, holdingOf(held))
}

func (s *Server) putSession(w http.ResponseWriter, r *http.Request) error {
	text, err := body(w, r)
	if err != nil {
		return err
	}
	name := r.PathValue("name")
	if err := wire.Name("a session", name); err != nil {
		return err
	}
	state, err := session.Read(text, s.Crawler.Client.Clock().Now())
	if err != nil {
		return err
	}
	created, err := s.Store.PutSession(r.Context(), name, state)
	if err != nil {
		return err
	}
	if !created {
		return s.session(w, r)
	}
	w.Header().Set("Location", "/v1/sessions/"+name)
	return s.showSession(w, r, http.StatusCreated)
}

type sessionList struct {
	Sessions []*holding `json:"sessions"`
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) error {
	var out sessionList
	for held, err := range s.Store.Sessions(r.Context()) {
		if err != nil {
			return err
		}
		out.Sessions = append(out.Sessions, holdingOf(held))
	}
	return answer(w, http.StatusOK, out)
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) error {
	if err := s.Store.DeleteSession(r.Context(), r.PathValue("name")); err != nil {
		return noSession(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
