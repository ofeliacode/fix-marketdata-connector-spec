// Package pipeline publishes normalised price updates to NATS.
package pipeline

import (
	"fmt"
	"strconv"
	"sync"

	"github.com/nats-io/nats.go"
	"github.com/rs/zerolog"

	"github.com/ofeliacode/fix-marketdata-connector-spec/internal/model"
)

// Publisher publishes PriceUpdate messages to NATS. It implements the
// fix.MessageHandler interface.
type Publisher struct {
	nc            *nats.Conn
	subjectPrefix string
	log           zerolog.Logger

	// bufPool recycles encode buffers to avoid allocations in the hot path.
	bufPool sync.Pool

	// subjectCache memoises the per-instrument subject string so the hot path
	// never re-concatenates.
	subjectMu     sync.RWMutex
	subjectByInst map[string]string
}

// New connects to NATS and returns a ready Publisher.
func New(url, subjectPrefix string, log zerolog.Logger) (*Publisher, error) {
	nc, err := nats.Connect(url,
		nats.Name("fix-marketdata-connector"),
		nats.MaxReconnects(-1),
	)
	if err != nil {
		return nil, fmt.Errorf("connect nats %s: %w", url, err)
	}

	return &Publisher{
		nc:            nc,
		subjectPrefix: subjectPrefix,
		log:           log.With().Str("component", "publisher").Logger(),
		bufPool: sync.Pool{
			New: func() any { return make([]byte, 0, 256) },
		},
		subjectByInst: make(map[string]string),
	}, nil
}

// OnPriceUpdate publishes a price update. It is the hot path and avoids
// allocations by reusing pooled buffers and cached subject strings.
func (p *Publisher) OnPriceUpdate(pu model.PriceUpdate) {
	subject := p.subjectFor(pu.InstrumentID)

	buf := p.bufPool.Get().([]byte)
	buf = appendJSON(buf[:0], pu)

	if err := p.nc.Publish(subject, buf); err != nil {
		p.log.Error().Err(err).Str("subject", subject).Msg("publish failed")
	}

	//nolint:staticcheck // SA6002: buf is a slice header; pooling it is intentional here.
	p.bufPool.Put(buf)
}

// OnStateChange publishes connector-state transitions on a control subject.
func (p *Publisher) OnStateChange(state model.ConnectorState) {
	subject := p.subjectPrefix + ".connector.state"
	if err := p.nc.Publish(subject, []byte(state)); err != nil {
		p.log.Error().Err(err).Str("subject", subject).Msg("publish state failed")
	}
}

// Close flushes pending messages and drains the NATS connection.
func (p *Publisher) Close() {
	if err := p.nc.Flush(); err != nil {
		p.log.Error().Err(err).Msg("flush on close")
	}
	p.nc.Close()
}

// subjectFor returns the cached NATS subject for an instrument, building it once.
func (p *Publisher) subjectFor(instrumentID string) string {
	p.subjectMu.RLock()
	s, ok := p.subjectByInst[instrumentID]
	p.subjectMu.RUnlock()
	if ok {
		return s
	}

	s = p.subjectPrefix + ".price." + instrumentID
	p.subjectMu.Lock()
	p.subjectByInst[instrumentID] = s
	p.subjectMu.Unlock()
	return s
}

// appendJSON serialises a PriceUpdate into buf without intermediate allocations.
func appendJSON(buf []byte, pu model.PriceUpdate) []byte {
	buf = append(buf, `{"instrument_id":"`...)
	buf = append(buf, pu.InstrumentID...)
	buf = append(buf, `","bid":`...)
	buf = strconv.AppendFloat(buf, pu.Bid, 'f', -1, 64)
	buf = append(buf, `,"ask":`...)
	buf = strconv.AppendFloat(buf, pu.Ask, 'f', -1, 64)
	buf = append(buf, `,"bid_size":`...)
	buf = strconv.AppendFloat(buf, pu.BidSize, 'f', -1, 64)
	buf = append(buf, `,"ask_size":`...)
	buf = strconv.AppendFloat(buf, pu.AskSize, 'f', -1, 64)
	buf = append(buf, `,"timestamp":"`...)
	buf = pu.Timestamp.AppendFormat(buf, "2006-01-02T15:04:05.000Z07:00")
	buf = append(buf, `","sequence":`...)
	buf = strconv.AppendInt(buf, pu.Sequence, 10)
	buf = append(buf, '}')
	return buf
}
