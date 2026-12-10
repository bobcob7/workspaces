package fakeanthropic

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
)

// Faults returns the active faults, with Count holding what remains.
func (s *Server) Faults() []Fault {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.faults)
}

// SetFaults replaces the active faults.
func (s *Server) SetFaults(faults ...Fault) error {
	if err := validateFaults(faults, s.cfg.Models); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faults = slices.Clone(faults)
	return nil
}

// Requests returns the API requests received so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// Reset clears the faults and the recorded requests.
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faults = nil
	s.requests = nil
}

// Control serves the control API: GET, PUT and DELETE /faults, GET /requests
// and POST /reset. It listens apart from the API, so it keeps answering while
// the API is faulted.
func (s *Server) Control() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /faults", s.handleGetFaults)
	mux.HandleFunc("PUT /faults", s.handlePutFaults)
	mux.HandleFunc("DELETE /faults", s.handleDeleteFaults)
	mux.HandleFunc("GET /requests", s.handleGetRequests)
	mux.HandleFunc("POST /reset", s.handleReset)
	return mux
}

func (s *Server) handleGetFaults(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.Faults())
}

// handlePutFaults replaces the active faults with the fault object or array
// of faults in the body.
func (s *Server) handlePutFaults(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeControlError(w, http.StatusBadRequest, err)
		return
	}
	faults, err := decodeFaults(body)
	if err == nil {
		err = s.SetFaults(faults...)
	}
	if err != nil {
		writeControlError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, s.Faults())
}

func (s *Server) handleDeleteFaults(w http.ResponseWriter, _ *http.Request) {
	if err := s.SetFaults(); err != nil {
		writeControlError(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetRequests(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.Requests())
}

func (s *Server) handleReset(w http.ResponseWriter, _ *http.Request) {
	s.Reset()
	w.WriteHeader(http.StatusNoContent)
}

// decodeFaults accepts a single fault object or an array of them.
func decodeFaults(data []byte) ([]Fault, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("%w: empty body", errInvalidFault)
	}
	if trimmed[0] == '[' {
		var faults []Fault
		if err := json.Unmarshal(trimmed, &faults, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("%w: %w", errInvalidFault, err)
		}
		return faults, nil
	}
	var f Fault
	if err := json.Unmarshal(trimmed, &f, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidFault, err)
	}
	return []Fault{f}, nil
}

func writeControlError(w http.ResponseWriter, status int, err error) {
	if errors.Is(err, errInvalidFault) {
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
