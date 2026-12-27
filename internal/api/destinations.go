package api

import (
	"errors"
	"net/http"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/monitors"
	"github.com/gotry-io/webb/internal/notify"
)

// A target is what is told of a destination: nothing of its address.
type target struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type targetList struct {
	Destinations []target `json:"destinations"`
}

func (s *Server) listDestinations(w http.ResponseWriter, r *http.Request) error {
	var out targetList
	for _, d := range s.Monitors.Destinations() {
		out.Destinations = append(out.Destinations, target{d.String(), d.Kind()})
	}
	return answer(w, http.StatusOK, out)
}

func (s *Server) testDestination(w http.ResponseWriter, r *http.Request) error {
	done, err := s.Place()
	if err != nil {
		return err
	}
	defer done()
	if err := s.Monitors.TestDestination(r.Context(), r.PathValue("name")); err != nil {
		return untaken(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// untaken is why a test did not arrive, as the API says it.
func untaken(err error) error {
	if errors.Is(err, monitors.ErrNoDestination) {
		return missing{unknownDestination, err.Error()}
	}
	if why, ok := errors.AsType[*notify.Error](err); ok {
		f := failure.New(notify.NotDelivered, "%s", failure.Said(why.Reason))
		f.RetryAt = why.After
		return f
	}
	return err
}
