// Package admin exposes the REST admin API described in openapi.yaml. It drives
// the connector through the Controller interface, keeping it decoupled from the
// FIX implementation.
package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/rs/zerolog"

	"github.com/ofeliacode/fix-marketdata-connector-spec/internal/model"
)

// Controller is the connector control surface the admin API depends on.
// *fix.Application implements it.
type Controller interface {
	Connect() error
	Disconnect() error
	Subscribe(model.Subscription) error
	Unsubscribe(instrumentID string) error
	Subscriptions() []model.Subscription
	State() model.ConnectorState
	LastPrice(instrumentID string) (model.PriceUpdate, bool)
}

// Server is the REST admin HTTP server.
type Server struct {
	ctrl Controller
	log  zerolog.Logger
	http *http.Server
}

// New builds the admin server bound to addr.
func New(addr string, ctrl Controller, log zerolog.Logger) *Server {
	s := &Server{
		ctrl: ctrl,
		log:  log.With().Str("component", "admin").Logger(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /connect", s.handleConnect)
	mux.HandleFunc("POST /disconnect", s.handleDisconnect)
	mux.HandleFunc("GET /subscriptions", s.handleListSubscriptions)
	mux.HandleFunc("POST /subscriptions", s.handleCreateSubscription)
	mux.HandleFunc("DELETE /subscriptions/{instrument_id}", s.handleDeleteSubscription)
	mux.HandleFunc("GET /status", s.handleStatus)
	mux.HandleFunc("GET /status/last-price/{instrument_id}", s.handleLastPrice)
	mux.HandleFunc("GET /healthz", s.handleHealthz)

	s.http = &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	return s
}

// Start begins serving and blocks until the server stops. http.ErrServerClosed
// is returned as nil.
func (s *Server) Start() error {
	s.log.Info().Str("addr", s.http.Addr).Msg("admin server listening")
	if err := s.http.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown gracefully stops the admin server.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.http.Shutdown(ctx)
}

func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	if err := s.ctrl.Connect(); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]string{"state": string(s.ctrl.State())})
}

func (s *Server) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	if err := s.ctrl.Disconnect(); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]string{"state": string(s.ctrl.State())})
}

func (s *Server) handleListSubscriptions(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.ctrl.Subscriptions())
}

type createSubscriptionRequest struct {
	InstrumentID string `json:"instrument_id"`
	MDReqID      string `json:"md_req_id"`
	MarketDepth  int    `json:"market_depth"`
}

func (s *Server) handleCreateSubscription(w http.ResponseWriter, r *http.Request) {
	var req createSubscriptionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if req.InstrumentID == "" {
		s.writeError(w, http.StatusBadRequest, "instrument_id is required")
		return
	}

	sub := model.Subscription{
		InstrumentID: req.InstrumentID,
		MDReqID:      req.MDReqID,
		MarketDepth:  req.MarketDepth,
		CreatedAt:    time.Now().UTC(),
	}
	if err := s.ctrl.Subscribe(sub); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusCreated, sub)
}

func (s *Server) handleDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	instrumentID := r.PathValue("instrument_id")
	if err := s.ctrl.Unsubscribe(instrumentID); err != nil {
		s.writeError(w, http.StatusNotFound, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type statusResponse struct {
	State             model.ConnectorState `json:"state"`
	SubscriptionCount int                  `json:"subscription_count"`
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, statusResponse{
		State:             s.ctrl.State(),
		SubscriptionCount: len(s.ctrl.Subscriptions()),
	})
}

func (s *Server) handleLastPrice(w http.ResponseWriter, r *http.Request) {
	instrumentID := r.PathValue("instrument_id")
	pu, ok := s.ctrl.LastPrice(instrumentID)
	if !ok {
		s.writeError(w, http.StatusNotFound, "no price for instrument "+instrumentID)
		return
	}
	s.writeJSON(w, http.StatusOK, pu)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		s.log.Error().Err(err).Msg("encode response")
	}
}

func (s *Server) writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
