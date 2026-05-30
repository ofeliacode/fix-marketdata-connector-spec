// Package model holds the canonical, FIX-agnostic data types shared across the
// connector (price updates, subscriptions, connector state).
package model

import "time"

// PriceUpdate is the normalised, internal representation of a top-of-book quote
// produced from FIX snapshots (35=W) and incremental refreshes (35=X).
type PriceUpdate struct {
	InstrumentID string    `json:"instrument_id"`
	Bid          float64   `json:"bid"`
	Ask          float64   `json:"ask"`
	BidSize      float64   `json:"bid_size"`
	AskSize      float64   `json:"ask_size"`
	Timestamp    time.Time `json:"timestamp"`
	Sequence     int64     `json:"sequence"`
}
