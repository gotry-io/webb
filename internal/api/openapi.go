package api

import (
	_ "embed"
	"encoding/json/jsontext"
	"net/http"
)

// openAPI describes the API for programs (docs/design/openapi.md). It is written by hand,
// and the tests hold it to the code and to the documents.
//
//go:embed openapi.json
var openAPI []byte

func (s *Server) description(w http.ResponseWriter, _ *http.Request) error {
	send(w, http.StatusOK, jsontext.Value(openAPI))
	return nil
}
