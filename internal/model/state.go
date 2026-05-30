package model

// ConnectorState is the lifecycle state of the FIX connector.
type ConnectorState string

const (
	StateDisconnected ConnectorState = "DISCONNECTED"
	StateConnecting   ConnectorState = "CONNECTING"
	StateConnected    ConnectorState = "CONNECTED"
	StateReconnecting ConnectorState = "RECONNECTING"
	StateError        ConnectorState = "ERROR"
)
