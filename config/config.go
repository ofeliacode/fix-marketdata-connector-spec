// Package config loads connector configuration from environment variables only.
package config

import (
	"fmt"
	"os"
	"strconv"
)

// Config is the fully resolved runtime configuration.
type Config struct {
	FIX         FIXConfig
	NATS        NATSConfig
	Admin       AdminConfig
	LogLevel    string
	AutoConnect bool
}

// FIXConfig holds the FIX 4.4 initiator session parameters.
type FIXConfig struct {
	SenderCompID      string
	TargetCompID      string
	Host              string
	Port              int
	Username          string
	Password          string
	HeartBtInt        int
	ReconnectInterval int
	ResetOnLogon      bool
}

// NATSConfig holds the NATS publisher parameters.
type NATSConfig struct {
	URL           string
	SubjectPrefix string
}

// AdminConfig holds the REST admin server parameters.
type AdminConfig struct {
	Addr string
}

// Load reads configuration from the environment and validates required fields.
func Load() (Config, error) {
	cfg := Config{
		FIX: FIXConfig{
			SenderCompID:      getEnvStr("FIX_SENDER_COMP_ID", ""),
			TargetCompID:      getEnvStr("FIX_TARGET_COMP_ID", ""),
			Host:              getEnvStr("FIX_HOST", ""),
			Port:              getEnvInt("FIX_PORT", 0),
			Username:          getEnvStr("FIX_USERNAME", ""),
			Password:          getEnvStr("FIX_PASSWORD", ""),
			HeartBtInt:        getEnvInt("FIX_HEARTBT_INT", 30),
			ReconnectInterval: getEnvInt("FIX_RECONNECT_INTERVAL", 5),
			ResetOnLogon:      getEnvBool("FIX_RESET_ON_LOGON", true),
		},
		NATS: NATSConfig{
			URL:           getEnvStr("NATS_URL", "nats://127.0.0.1:4222"),
			SubjectPrefix: getEnvStr("NATS_SUBJECT_PREFIX", "marketdata"),
		},
		Admin: AdminConfig{
			Addr: getEnvStr("ADMIN_ADDR", ":8080"),
		},
		LogLevel:    getEnvStr("LOG_LEVEL", "info"),
		AutoConnect: getEnvBool("AUTO_CONNECT", false),
	}

	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("validate config: %w", err)
	}
	return cfg, nil
}

func (c Config) validate() error {
	if c.FIX.SenderCompID == "" {
		return fmt.Errorf("FIX_SENDER_COMP_ID is required")
	}
	if c.FIX.TargetCompID == "" {
		return fmt.Errorf("FIX_TARGET_COMP_ID is required")
	}
	if c.FIX.Host == "" {
		return fmt.Errorf("FIX_HOST is required")
	}
	if c.FIX.Port <= 0 {
		return fmt.Errorf("FIX_PORT must be a positive integer, got %d", c.FIX.Port)
	}
	if c.NATS.URL == "" {
		return fmt.Errorf("NATS_URL is required")
	}
	return nil
}

func getEnvStr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func getEnvInt(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func getEnvBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}
