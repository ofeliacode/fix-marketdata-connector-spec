package fix

import (
	"testing"

	"github.com/quickfixgo/quickfix"
)

// snapshotEntry / incrementalEntry are test fixtures for building messages.
type snapshotEntry struct {
	entryType string
	px        string
	size      string
}

func buildSnapshot(symbol string, entries []snapshotEntry) *quickfix.Message {
	msg := quickfix.NewMessage()
	msg.Header.SetString(tagMsgType, "W")
	msg.Body.SetString(tagSymbol, symbol)

	grp := quickfix.NewRepeatingGroup(
		tagNoMDEntries,
		quickfix.GroupTemplate{
			quickfix.GroupElement(tagMDEntryType),
			quickfix.GroupElement(tagMDEntryPx),
			quickfix.GroupElement(tagMDEntrySize),
		},
	)
	for _, e := range entries {
		g := grp.Add()
		g.SetString(tagMDEntryType, e.entryType)
		g.SetString(tagMDEntryPx, e.px)
		if e.size != "" {
			g.SetString(tagMDEntrySize, e.size)
		}
	}
	msg.Body.SetGroup(grp)
	return msg
}

type incEntry struct {
	action    string
	entryType string
	symbol    string
	px        string
	size      string
}

func buildIncremental(entries []incEntry) *quickfix.Message {
	msg := quickfix.NewMessage()
	msg.Header.SetString(tagMsgType, "X")

	grp := quickfix.NewRepeatingGroup(
		tagNoMDEntries,
		quickfix.GroupTemplate{
			quickfix.GroupElement(tagMDUpdateAction),
			quickfix.GroupElement(tagMDEntryType),
			quickfix.GroupElement(tagSymbol),
			quickfix.GroupElement(tagMDEntryPx),
			quickfix.GroupElement(tagMDEntrySize),
		},
	)
	for _, e := range entries {
		g := grp.Add()
		g.SetString(tagMDUpdateAction, e.action)
		g.SetString(tagMDEntryType, e.entryType)
		g.SetString(tagSymbol, e.symbol)
		if e.px != "" {
			g.SetString(tagMDEntryPx, e.px)
		}
		if e.size != "" {
			g.SetString(tagMDEntrySize, e.size)
		}
	}
	msg.Body.SetGroup(grp)
	return msg
}

func TestParseSnapshot(t *testing.T) {
	tests := []struct {
		name    string
		symbol  string
		entries []snapshotEntry
		wantBid float64
		wantAsk float64
		wantBidSz float64
		wantAskSz float64
	}{
		{
			name:   "bid and ask",
			symbol: "EUR/USD",
			entries: []snapshotEntry{
				{entryType: mdEntryTypeBid, px: "1.10550", size: "1000000"},
				{entryType: mdEntryTypeAsk, px: "1.10570", size: "1500000"},
			},
			wantBid: 1.10550, wantAsk: 1.10570, wantBidSz: 1000000, wantAskSz: 1500000,
		},
		{
			name:   "bid only",
			symbol: "GBP/USD",
			entries: []snapshotEntry{
				{entryType: mdEntryTypeBid, px: "1.27000", size: "500000"},
			},
			wantBid: 1.27000, wantAsk: 0, wantBidSz: 500000, wantAskSz: 0,
		},
		{
			name:   "multiple bids keeps top of book",
			symbol: "USD/JPY",
			entries: []snapshotEntry{
				{entryType: mdEntryTypeBid, px: "157.10", size: "1000000"},
				{entryType: mdEntryTypeBid, px: "157.08", size: "2000000"},
				{entryType: mdEntryTypeAsk, px: "157.12", size: "1000000"},
			},
			wantBid: 157.10, wantAsk: 157.12, wantBidSz: 1000000, wantAskSz: 1000000,
		},
		{
			name:   "missing size defaults to zero",
			symbol: "AUD/USD",
			entries: []snapshotEntry{
				{entryType: mdEntryTypeBid, px: "0.66500"},
				{entryType: mdEntryTypeAsk, px: "0.66520"},
			},
			wantBid: 0.66500, wantAsk: 0.66520, wantBidSz: 0, wantAskSz: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pu, err := parseSnapshot(buildSnapshot(tt.symbol, tt.entries))
			if err != nil {
				t.Fatalf("parseSnapshot: %v", err)
			}
			if pu.InstrumentID != tt.symbol {
				t.Errorf("InstrumentID = %q, want %q", pu.InstrumentID, tt.symbol)
			}
			if pu.Bid != tt.wantBid {
				t.Errorf("Bid = %v, want %v", pu.Bid, tt.wantBid)
			}
			if pu.Ask != tt.wantAsk {
				t.Errorf("Ask = %v, want %v", pu.Ask, tt.wantAsk)
			}
			if pu.BidSize != tt.wantBidSz {
				t.Errorf("BidSize = %v, want %v", pu.BidSize, tt.wantBidSz)
			}
			if pu.AskSize != tt.wantAskSz {
				t.Errorf("AskSize = %v, want %v", pu.AskSize, tt.wantAskSz)
			}
		})
	}
}

func TestParseSnapshotMissingSymbol(t *testing.T) {
	msg := quickfix.NewMessage()
	msg.Header.SetString(tagMsgType, "W")
	if _, err := parseSnapshot(msg); err == nil {
		t.Fatal("expected error for missing symbol, got nil")
	}
}

func TestParseIncremental(t *testing.T) {
	tests := []struct {
		name    string
		entries []incEntry
		want    []mdEntry
	}{
		{
			name: "new bid and change ask",
			entries: []incEntry{
				{action: mdActionNew, entryType: mdEntryTypeBid, symbol: "EUR/USD", px: "1.10500", size: "1000000"},
				{action: mdActionChange, entryType: mdEntryTypeAsk, symbol: "EUR/USD", px: "1.10520", size: "2000000"},
			},
			want: []mdEntry{
				{symbol: "EUR/USD", isBid: true, action: mdActionNew, price: 1.10500, size: 1000000},
				{symbol: "EUR/USD", isBid: false, action: mdActionChange, price: 1.10520, size: 2000000},
			},
		},
		{
			name: "delete bid carries no price",
			entries: []incEntry{
				{action: mdActionDelete, entryType: mdEntryTypeBid, symbol: "GBP/USD"},
			},
			want: []mdEntry{
				{symbol: "GBP/USD", isBid: true, action: mdActionDelete, price: 0, size: 0},
			},
		},
		{
			name: "non bid/ask entries are ignored",
			entries: []incEntry{
				{action: mdActionNew, entryType: "2", symbol: "EUR/USD", px: "1.10510", size: "0"}, // trade
				{action: mdActionNew, entryType: mdEntryTypeBid, symbol: "EUR/USD", px: "1.10500", size: "1000000"},
			},
			want: []mdEntry{
				{symbol: "EUR/USD", isBid: true, action: mdActionNew, price: 1.10500, size: 1000000},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseIncremental(buildIncremental(tt.entries))
			if err != nil {
				t.Fatalf("parseIncremental: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d entries, want %d", len(got), len(tt.want))
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("entry %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}
