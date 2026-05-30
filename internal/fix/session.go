package fix

import (
	"fmt"
	"strconv"

	"github.com/quickfixgo/quickfix"

	"github.com/ofeliacode/fix-marketdata-connector-spec/config"
	"github.com/ofeliacode/fix-marketdata-connector-spec/internal/model"
)

// buildSettings constructs a quickfix initiator Settings object from config.
func buildSettings(cfg config.FIXConfig) (*quickfix.Settings, error) {
	settings := quickfix.NewSettings()

	global := settings.GlobalSettings()
	global.Set("ConnectionType", "initiator")
	global.Set("ReconnectInterval", strconv.Itoa(cfg.ReconnectInterval))
	global.Set("FileLogPath", "")

	session := quickfix.NewSessionSettings()
	session.Set("BeginString", "FIX.4.4")
	session.Set("SenderCompID", cfg.SenderCompID)
	session.Set("TargetCompID", cfg.TargetCompID)
	session.Set("SocketConnectHost", cfg.Host)
	session.Set("SocketConnectPort", strconv.Itoa(cfg.Port))
	session.Set("HeartBtInt", strconv.Itoa(cfg.HeartBtInt))
	session.Set("StartTime", "00:00:00")
	session.Set("EndTime", "00:00:00")
	if cfg.ResetOnLogon {
		session.Set("ResetOnLogon", "Y")
	}

	if _, err := settings.AddSession(session); err != nil {
		return nil, fmt.Errorf("add fix session settings: %w", err)
	}
	return settings, nil
}

// --- quickfix.Application: session/admin messages ---

// OnLogon marks the session connected and re-sends all queued subscriptions.
func (a *Application) OnLogon(sessionID quickfix.SessionID) {
	a.mu.Lock()
	a.sessionID = sessionID
	a.hasSession = true
	subs := make([]model.Subscription, 0, len(a.instruments))
	for _, st := range a.instruments {
		subs = append(subs, st.subscription)
	}
	a.mu.Unlock()

	a.setState(model.StateConnected)
	a.log.Info().Str("session", sessionID.String()).Msg("fix logon")

	for _, sub := range subs {
		if err := quickfix.SendToTarget(buildMarketDataRequest(sub, true), sessionID); err != nil {
			a.log.Error().Err(err).Str("instrument", sub.InstrumentID).Msg("resubscribe failed")
			continue
		}
		a.log.Info().Str("instrument", sub.InstrumentID).Msg("resubscribed on logon")
	}
}

// OnLogout marks the session as down. The initiator keeps retrying unless it was
// explicitly stopped, so the state becomes RECONNECTING rather than ERROR.
func (a *Application) OnLogout(sessionID quickfix.SessionID) {
	a.mu.Lock()
	a.hasSession = false
	a.mu.Unlock()

	a.setState(model.StateReconnecting)
	a.log.Warn().Str("session", sessionID.String()).Msg("fix logout")
}

// ToAdmin injects logon credentials into outbound Logon (35=A) messages.
func (a *Application) ToAdmin(msg *quickfix.Message, sessionID quickfix.SessionID) {
	msgType, err := msg.Header.GetString(tagMsgType)
	if err != nil || msgType != "A" {
		return
	}
	if a.cfg.Username != "" {
		msg.Body.SetString(tagUsername, a.cfg.Username)
	}
	if a.cfg.Password != "" {
		msg.Body.SetString(tagPassword, a.cfg.Password)
	}
}

// FromAdmin handles inbound admin messages (heartbeats, logout reasons).
func (a *Application) FromAdmin(msg *quickfix.Message, sessionID quickfix.SessionID) quickfix.MessageRejectError {
	msgType, err := msg.Header.GetString(tagMsgType)
	if err != nil {
		return nil
	}
	if msgType == "5" { // Logout
		if reason, rerr := msg.Body.GetString(58); rerr == nil {
			a.log.Warn().Str("reason", reason).Msg("logout received")
		}
	}
	return nil
}

// setState transitions the connector state and notifies the handler on change.
func (a *Application) setState(s model.ConnectorState) {
	a.mu.Lock()
	changed := a.state != s
	a.state = s
	a.mu.Unlock()
	if !changed {
		return
	}
	a.log.Info().Str("state", string(s)).Msg("connector state changed")
	a.handler.OnStateChange(s)
}
