package model

import "time"

// Subscription describes a market-data subscription for a single instrument.
type Subscription struct {
	InstrumentID string    `json:"instrument_id"`
	MDReqID      string    `json:"md_req_id"`
	MarketDepth  int       `json:"market_depth"`
	CreatedAt    time.Time `json:"created_at"`
}
