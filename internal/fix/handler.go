// Package fix implements the FIX 4.4 initiator: session lifecycle, market-data
// parsing (35=W / 35=X), and outbound subscriptions (35=V). It exposes a small
// control surface (Connect/Disconnect/Subscribe/...) consumed by the admin API.
package fix

import (
	"fmt"
	"sync"
	"time"

	"github.com/quickfixgo/quickfix"
	"github.com/rs/zerolog"

	"github.com/ofeliacode/fix-marketdata-connector-spec/config"
	"github.com/ofeliacode/fix-marketdata-connector-spec/internal/model"
)

// MessageHandler consumes the connector's outputs: normalised price updates and
// connector-state transitions. The NATS publisher implements it.
type MessageHandler interface {
	OnPriceUpdate(model.PriceUpdate)
	OnStateChange(model.ConnectorState)
}

// instrumentState merges per-instrument subscription and last-price data into a
// single struct so there are never two maps keyed by instrument ID.
type instrumentState struct {
	subscription model.Subscription
	lastPrice    model.PriceUpdate
	hasPrice     bool
}

// Application is the FIX initiator. It implements quickfix.Application and the
// admin Controller surface.
type Application struct {
	cfg       config.FIXConfig
	handler   MessageHandler
	log       zerolog.Logger
	settings  *quickfix.Settings
	initiator *quickfix.Initiator

	mu          sync.RWMutex
	state       model.ConnectorState
	sessionID   quickfix.SessionID
	hasSession  bool
	instruments map[string]*instrumentState
}

// NewApplication builds the FIX application and its initiator from config.
func NewApplication(cfg config.FIXConfig, handler MessageHandler, log zerolog.Logger) (*Application, error) {
	settings, err := buildSettings(cfg)
	if err != nil {
		return nil, fmt.Errorf("build fix settings: %w", err)
	}

	app := &Application{
		cfg:         cfg,
		handler:     handler,
		log:         log.With().Str("component", "fix").Logger(),
		settings:    settings,
		state:       model.StateDisconnected,
		instruments: make(map[string]*instrumentState),
	}

	initiator, err := quickfix.NewInitiator(
		app,
		quickfix.NewMemoryStoreFactory(),
		settings,
		quickfix.NewNullLogFactory(),
	)
	if err != nil {
		return nil, fmt.Errorf("create fix initiator: %w", err)
	}
	app.initiator = initiator

	return app, nil
}

// Connect starts the initiator and begins establishing the FIX session.
func (a *Application) Connect() error {
	a.setState(model.StateConnecting)
	if err := a.initiator.Start(); err != nil {
		a.setState(model.StateError)
		return fmt.Errorf("start fix initiator: %w", err)
	}
	a.log.Info().Msg("fix initiator started")
	return nil
}

// Disconnect stops the initiator and tears down the FIX session.
func (a *Application) Disconnect() error {
	a.initiator.Stop()
	a.setState(model.StateDisconnected)
	a.log.Info().Msg("fix initiator stopped")
	return nil
}

// Subscribe registers an instrument subscription and, if the session is up,
// sends a MarketDataRequest immediately.
func (a *Application) Subscribe(sub model.Subscription) error {
	if sub.InstrumentID == "" {
		return fmt.Errorf("subscribe: instrument_id is required")
	}
	if sub.MDReqID == "" {
		sub.MDReqID = sub.InstrumentID
	}
	if sub.CreatedAt.IsZero() {
		sub.CreatedAt = time.Now().UTC()
	}

	a.mu.Lock()
	st := a.instruments[sub.InstrumentID]
	if st == nil {
		st = &instrumentState{}
		a.instruments[sub.InstrumentID] = st
	}
	st.subscription = sub
	sessionUp := a.hasSession
	sessionID := a.sessionID
	a.mu.Unlock()

	if !sessionUp {
		a.log.Info().Str("instrument", sub.InstrumentID).Msg("subscription queued; session not up")
		return nil
	}
	if err := quickfix.SendToTarget(buildMarketDataRequest(sub, true), sessionID); err != nil {
		return fmt.Errorf("send market data request for %s: %w", sub.InstrumentID, err)
	}
	a.log.Info().Str("instrument", sub.InstrumentID).Msg("subscribed")
	return nil
}

// Unsubscribe removes a subscription and, if the session is up, sends an
// unsubscribe MarketDataRequest.
func (a *Application) Unsubscribe(instrumentID string) error {
	a.mu.Lock()
	st, ok := a.instruments[instrumentID]
	if !ok {
		a.mu.Unlock()
		return fmt.Errorf("unsubscribe: no subscription for %s", instrumentID)
	}
	sub := st.subscription
	delete(a.instruments, instrumentID)
	sessionUp := a.hasSession
	sessionID := a.sessionID
	a.mu.Unlock()

	if !sessionUp {
		return nil
	}
	if err := quickfix.SendToTarget(buildMarketDataRequest(sub, false), sessionID); err != nil {
		return fmt.Errorf("send unsubscribe for %s: %w", instrumentID, err)
	}
	a.log.Info().Str("instrument", instrumentID).Msg("unsubscribed")
	return nil
}

// Subscriptions returns a snapshot of the active subscriptions.
func (a *Application) Subscriptions() []model.Subscription {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]model.Subscription, 0, len(a.instruments))
	for _, st := range a.instruments {
		out = append(out, st.subscription)
	}
	return out
}

// State returns the current connector state.
func (a *Application) State() model.ConnectorState {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.state
}

// LastPrice returns the most recent price for an instrument, if any.
func (a *Application) LastPrice(instrumentID string) (model.PriceUpdate, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	st, ok := a.instruments[instrumentID]
	if !ok || !st.hasPrice {
		return model.PriceUpdate{}, false
	}
	return st.lastPrice, true
}

// --- quickfix.Application: application messages ---

// OnCreate is called when the session is created.
func (a *Application) OnCreate(sessionID quickfix.SessionID) {
	a.mu.Lock()
	a.sessionID = sessionID
	a.mu.Unlock()
	a.log.Info().Str("session", sessionID.String()).Msg("fix session created")
}

// ToApp is called for outbound application messages before they are sent.
func (a *Application) ToApp(msg *quickfix.Message, sessionID quickfix.SessionID) error {
	return nil
}

// FromApp dispatches inbound application messages (snapshots and incrementals).
func (a *Application) FromApp(msg *quickfix.Message, sessionID quickfix.SessionID) quickfix.MessageRejectError {
	msgType, err := msg.Header.GetString(tagMsgType)
	if err != nil {
		return err
	}

	switch msgType {
	case "W":
		pu, perr := parseSnapshot(msg)
		if perr != nil {
			a.log.Error().Err(perr).Msg("parse snapshot")
			return nil // do not reject; log and continue
		}
		a.applySnapshot(pu)
	case "X":
		entries, perr := parseIncremental(msg)
		if perr != nil {
			a.log.Error().Err(perr).Msg("parse incremental")
			return nil
		}
		a.applyIncremental(msg, entries)
	default:
		a.log.Debug().Str("msg_type", msgType).Msg("ignoring application message")
	}
	return nil
}

// applySnapshot stores a full snapshot and publishes it.
func (a *Application) applySnapshot(pu model.PriceUpdate) {
	a.mu.Lock()
	st := a.instruments[pu.InstrumentID]
	if st == nil {
		st = &instrumentState{}
		a.instruments[pu.InstrumentID] = st
	}
	st.lastPrice = pu
	st.hasPrice = true
	a.mu.Unlock()

	a.handler.OnPriceUpdate(pu)
}

// applyIncremental merges each incremental entry with the last known book and
// publishes the resulting price for every touched instrument.
func (a *Application) applyIncremental(msg *quickfix.Message, entries []mdEntry) {
	ts := sendingTime(msg)
	seq := seqNum(msg)

	for _, e := range entries {
		a.mu.Lock()
		st := a.instruments[e.symbol]
		if st == nil {
			st = &instrumentState{}
			a.instruments[e.symbol] = st
		}
		pu := st.lastPrice
		pu.InstrumentID = e.symbol
		pu.Timestamp = ts
		pu.Sequence = seq
		switch {
		case e.action == mdActionDelete && e.isBid:
			pu.Bid, pu.BidSize = 0, 0
		case e.action == mdActionDelete && !e.isBid:
			pu.Ask, pu.AskSize = 0, 0
		case e.isBid:
			pu.Bid, pu.BidSize = e.price, e.size
		default:
			pu.Ask, pu.AskSize = e.price, e.size
		}
		st.lastPrice = pu
		st.hasPrice = true
		a.mu.Unlock()

		a.handler.OnPriceUpdate(pu)
	}
}
