package pipeline

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/ofeliacode/fix-marketdata-connector-spec/internal/model"
)

func TestAppendJSON(t *testing.T) {
	ts := time.Date(2026, 5, 30, 12, 34, 56, 789_000_000, time.UTC)
	pu := model.PriceUpdate{
		InstrumentID: "EUR/USD",
		Bid:          1.1055,
		Ask:          1.1057,
		BidSize:      1000000,
		AskSize:      1500000,
		Timestamp:    ts,
		Sequence:     42,
	}

	buf := appendJSON(nil, pu)

	var got model.PriceUpdate
	if err := json.Unmarshal(buf, &got); err != nil {
		t.Fatalf("appendJSON produced invalid JSON %q: %v", buf, err)
	}
	if got.InstrumentID != pu.InstrumentID {
		t.Errorf("InstrumentID = %q, want %q", got.InstrumentID, pu.InstrumentID)
	}
	if got.Bid != pu.Bid || got.Ask != pu.Ask {
		t.Errorf("price = (%v,%v), want (%v,%v)", got.Bid, got.Ask, pu.Bid, pu.Ask)
	}
	if got.BidSize != pu.BidSize || got.AskSize != pu.AskSize {
		t.Errorf("size = (%v,%v), want (%v,%v)", got.BidSize, got.AskSize, pu.BidSize, pu.AskSize)
	}
	if !got.Timestamp.Equal(pu.Timestamp) {
		t.Errorf("Timestamp = %v, want %v", got.Timestamp, pu.Timestamp)
	}
	if got.Sequence != pu.Sequence {
		t.Errorf("Sequence = %d, want %d", got.Sequence, pu.Sequence)
	}
}
