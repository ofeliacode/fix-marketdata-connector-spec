package fix

import (
	"fmt"
	"strconv"
	"time"

	"github.com/quickfixgo/quickfix"

	"github.com/ofeliacode/fix-marketdata-connector-spec/internal/model"
)

// FIX 4.4 tags used by the market-data messages. Declared locally so the
// connector depends only on the core quickfix engine, not the generated
// field/tag packages.
const (
	tagMsgType        quickfix.Tag = 35
	tagMsgSeqNum      quickfix.Tag = 34
	tagSendingTime    quickfix.Tag = 52
	tagSymbol         quickfix.Tag = 55
	tagNoRelatedSym   quickfix.Tag = 146
	tagMDReqID        quickfix.Tag = 262
	tagSubReqType     quickfix.Tag = 263
	tagMarketDepth    quickfix.Tag = 264
	tagMDUpdateType   quickfix.Tag = 265
	tagNoMDEntryTypes quickfix.Tag = 267
	tagNoMDEntries    quickfix.Tag = 268
	tagMDEntryType    quickfix.Tag = 269
	tagMDEntryPx      quickfix.Tag = 270
	tagMDEntrySize    quickfix.Tag = 271
	tagMDUpdateAction quickfix.Tag = 279
	tagUsername       quickfix.Tag = 553
	tagPassword       quickfix.Tag = 554
)

// MDEntryType values.
const (
	mdEntryTypeBid = "0"
	mdEntryTypeAsk = "1"
)

// SubscriptionRequestType values.
const (
	subReqSnapshotPlusUpdates = "1"
	subReqDisablePrevious     = "2"
)

// MDUpdateAction values.
const (
	mdActionNew    = "0"
	mdActionChange = "1"
	mdActionDelete = "2"
)

// fixTimeLayouts are tried in order when parsing SendingTime (tag 52).
var fixTimeLayouts = []string{
	"20060102-15:04:05.000",
	"20060102-15:04:05",
}

// mdEntry is a single parsed MDEntry from an incremental refresh, before it is
// merged with the last known book to form a PriceUpdate.
type mdEntry struct {
	symbol string
	isBid  bool
	action string
	price  float64
	size   float64
}

// buildMarketDataRequest builds a 35=V MarketDataRequest. When subscribe is
// false it builds an unsubscribe (SubscriptionRequestType=2) request.
func buildMarketDataRequest(sub model.Subscription, subscribe bool) *quickfix.Message {
	msg := quickfix.NewMessage()
	msg.Header.SetString(tagMsgType, "V")

	msg.Body.SetString(tagMDReqID, sub.MDReqID)
	if subscribe {
		msg.Body.SetString(tagSubReqType, subReqSnapshotPlusUpdates)
	} else {
		msg.Body.SetString(tagSubReqType, subReqDisablePrevious)
	}
	msg.Body.SetInt(tagMarketDepth, sub.MarketDepth)
	// 0 = Full refresh (snapshot replaces book) is the typical incremental mode.
	msg.Body.SetInt(tagMDUpdateType, 0)

	entryTypes := quickfix.NewRepeatingGroup(
		tagNoMDEntryTypes,
		quickfix.GroupTemplate{quickfix.GroupElement(tagMDEntryType)},
	)
	entryTypes.Add().SetString(tagMDEntryType, mdEntryTypeBid)
	entryTypes.Add().SetString(tagMDEntryType, mdEntryTypeAsk)
	msg.Body.SetGroup(entryTypes)

	relatedSym := quickfix.NewRepeatingGroup(
		tagNoRelatedSym,
		quickfix.GroupTemplate{quickfix.GroupElement(tagSymbol)},
	)
	relatedSym.Add().SetString(tagSymbol, sub.InstrumentID)
	msg.Body.SetGroup(relatedSym)

	return msg
}

// parseSnapshot parses a 35=W MarketDataSnapshotFullRefresh into a PriceUpdate
// representing the top of book.
func parseSnapshot(msg *quickfix.Message) (model.PriceUpdate, error) {
	symbol, err := msg.Body.GetString(tagSymbol)
	if err != nil {
		return model.PriceUpdate{}, fmt.Errorf("parse snapshot: symbol: %w", err)
	}

	group := quickfix.NewRepeatingGroup(
		tagNoMDEntries,
		quickfix.GroupTemplate{
			quickfix.GroupElement(tagMDEntryType),
			quickfix.GroupElement(tagMDEntryPx),
			quickfix.GroupElement(tagMDEntrySize),
		},
	)
	if err := msg.Body.GetGroup(group); err != nil {
		return model.PriceUpdate{}, fmt.Errorf("parse snapshot: NoMDEntries: %w", err)
	}

	pu := model.PriceUpdate{
		InstrumentID: symbol,
		Timestamp:    sendingTime(msg),
		Sequence:     seqNum(msg),
	}

	var haveBid, haveAsk bool
	for i := 0; i < group.Len(); i++ {
		entry := group.Get(i)
		entryType, err := entry.GetString(tagMDEntryType)
		if err != nil {
			return model.PriceUpdate{}, fmt.Errorf("parse snapshot: entry %d type: %w", i, err)
		}
		px, size, perr := entryPxSize(entry, i)
		if perr != nil {
			return model.PriceUpdate{}, fmt.Errorf("parse snapshot: %w", perr)
		}
		switch entryType {
		case mdEntryTypeBid:
			if !haveBid { // keep top-of-book (first) entry
				pu.Bid, pu.BidSize, haveBid = px, size, true
			}
		case mdEntryTypeAsk:
			if !haveAsk {
				pu.Ask, pu.AskSize, haveAsk = px, size, true
			}
		}
	}

	return pu, nil
}

// parseIncremental parses a 35=X MarketDataIncrementalRefresh into a slice of
// per-entry updates. Each entry carries its own symbol and side; the caller
// merges them with the last known book.
func parseIncremental(msg *quickfix.Message) ([]mdEntry, error) {
	group := quickfix.NewRepeatingGroup(
		tagNoMDEntries,
		quickfix.GroupTemplate{
			quickfix.GroupElement(tagMDUpdateAction),
			quickfix.GroupElement(tagMDEntryType),
			quickfix.GroupElement(tagSymbol),
			quickfix.GroupElement(tagMDEntryPx),
			quickfix.GroupElement(tagMDEntrySize),
		},
	)
	if err := msg.Body.GetGroup(group); err != nil {
		return nil, fmt.Errorf("parse incremental: NoMDEntries: %w", err)
	}

	entries := make([]mdEntry, 0, group.Len())
	for i := 0; i < group.Len(); i++ {
		g := group.Get(i)

		action, err := g.GetString(tagMDUpdateAction)
		if err != nil {
			return nil, fmt.Errorf("parse incremental: entry %d action: %w", i, err)
		}
		entryType, err := g.GetString(tagMDEntryType)
		if err != nil {
			return nil, fmt.Errorf("parse incremental: entry %d type: %w", i, err)
		}
		if entryType != mdEntryTypeBid && entryType != mdEntryTypeAsk {
			continue // ignore trades, index values, etc.
		}
		symbol, err := g.GetString(tagSymbol)
		if err != nil {
			return nil, fmt.Errorf("parse incremental: entry %d symbol: %w", i, err)
		}

		e := mdEntry{
			symbol: symbol,
			isBid:  entryType == mdEntryTypeBid,
			action: action,
		}
		// Delete carries no price/size.
		if action != mdActionDelete {
			px, size, perr := entryPxSize(g, i)
			if perr != nil {
				return nil, fmt.Errorf("parse incremental: %w", perr)
			}
			e.price, e.size = px, size
		}
		entries = append(entries, e)
	}

	return entries, nil
}

// entryPxSize reads MDEntryPx (270) and MDEntrySize (271) from a group entry.
func entryPxSize(entry *quickfix.Group, idx int) (px, size float64, err error) {
	pxStr, rejErr := entry.GetString(tagMDEntryPx)
	if rejErr != nil {
		return 0, 0, fmt.Errorf("entry %d price: %w", idx, rejErr)
	}
	px, perr := strconv.ParseFloat(pxStr, 64)
	if perr != nil {
		return 0, 0, fmt.Errorf("entry %d price %q: %w", idx, pxStr, perr)
	}
	// Size is optional on some venues; treat a missing tag as zero.
	if sizeStr, rejErr := entry.GetString(tagMDEntrySize); rejErr == nil {
		size, perr = strconv.ParseFloat(sizeStr, 64)
		if perr != nil {
			return 0, 0, fmt.Errorf("entry %d size %q: %w", idx, sizeStr, perr)
		}
	}
	return px, size, nil
}

// sendingTime extracts SendingTime (52) from the header, falling back to the
// receive time when absent or malformed.
func sendingTime(msg *quickfix.Message) time.Time {
	raw, err := msg.Header.GetString(tagSendingTime)
	if err != nil {
		return time.Now().UTC()
	}
	for _, layout := range fixTimeLayouts {
		if t, perr := time.Parse(layout, raw); perr == nil {
			return t.UTC()
		}
	}
	return time.Now().UTC()
}

// seqNum extracts MsgSeqNum (34) from the header, returning 0 when absent.
func seqNum(msg *quickfix.Message) int64 {
	n, err := msg.Header.GetInt(tagMsgSeqNum)
	if err != nil {
		return 0
	}
	return int64(n)
}
