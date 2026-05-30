# FIX Market Data Connector

A Go service that connects to a liquidity provider over **FIX 4.4**, receives
market-data updates, normalises them into an internal `PriceUpdate` format,
publishes them to **NATS**, and exposes a REST admin API.

## Architecture

```
LP (FIX 4.4) ──► internal/fix ──► internal/pipeline ──► NATS
                      ▲
                      │ Controller
                 internal/admin (REST)
```

- **internal/fix** — FIX 4.4 initiator (quickfixgo): session lifecycle
  (`session.go`), `quickfix.Application` impl + control surface (`handler.go`),
  and market-data parsing/building for `35=W`/`35=X`/`35=V` (`marketdata.go`).
- **internal/pipeline** — NATS publisher implementing `fix.MessageHandler`.
  The hot path reuses pooled buffers and cached subjects to avoid allocations.
- **internal/admin** — `net/http` REST API (see `openapi.yaml`), decoupled from
  FIX via the `Controller` interface.
- **internal/model** — canonical types: `PriceUpdate`, `Subscription`,
  `ConnectorState`.
- **config** — environment-only configuration.

## FIX messages

| Tag (35) | Message                          | Direction |
|----------|----------------------------------|-----------|
| `A`      | Logon (credentials injected)     | out       |
| `5`      | Logout                           | in/out    |
| `0`      | Heartbeat                        | in/out    |
| `V`      | MarketDataRequest (subscribe)    | out       |
| `W`      | MarketDataSnapshotFullRefresh    | in        |
| `X`      | MarketDataIncrementalRefresh     | in        |

## Configuration (environment variables)

| Variable                  | Default                  | Description                              |
|---------------------------|--------------------------|------------------------------------------|
| `FIX_SENDER_COMP_ID`      | — (required)             | Our SenderCompID                         |
| `FIX_TARGET_COMP_ID`      | — (required)             | LP TargetCompID                          |
| `FIX_HOST`                | — (required)             | LP host                                  |
| `FIX_PORT`                | — (required)             | LP port                                  |
| `FIX_USERNAME`            | —                        | Logon username (tag 553)                 |
| `FIX_PASSWORD`            | —                        | Logon password (tag 554)                 |
| `FIX_HEARTBT_INT`         | `30`                     | Heartbeat interval (s)                   |
| `FIX_RECONNECT_INTERVAL`  | `5`                      | Reconnect interval (s)                   |
| `FIX_RESET_ON_LOGON`      | `true`                   | Reset sequence numbers on logon          |
| `NATS_URL`                | `nats://127.0.0.1:4222`  | NATS server URL                          |
| `NATS_SUBJECT_PREFIX`     | `marketdata`             | Subject prefix                           |
| `ADMIN_ADDR`              | `:8080`                  | Admin HTTP listen address                |
| `LOG_LEVEL`               | `info`                   | zerolog level                            |
| `AUTO_CONNECT`            | `false`                  | Connect on startup                       |

Prices are published to `<prefix>.price.<instrument_id>`; state changes to
`<prefix>.connector.state`.

## Admin API

| Method | Path                                  | Description                 |
|--------|---------------------------------------|-----------------------------|
| POST   | `/connect`                            | Start the FIX session       |
| POST   | `/disconnect`                         | Stop the FIX session        |
| GET    | `/subscriptions`                      | List subscriptions          |
| POST   | `/subscriptions`                      | Create a subscription       |
| DELETE | `/subscriptions/{instrument_id}`      | Remove a subscription       |
| GET    | `/status`                             | Connector state + counts    |
| GET    | `/status/last-price/{instrument_id}`  | Last known price            |
| GET    | `/healthz`                            | Liveness probe              |

See `openapi.yaml` for the full schema.

## Run

```bash
export FIX_SENDER_COMP_ID=CLIENT1
export FIX_TARGET_COMP_ID=LP
export FIX_HOST=fix.lp.example.com
export FIX_PORT=9876

go run ./cmd/connector
```

Then, for example:

```bash
curl -X POST localhost:8080/connect
curl -X POST localhost:8080/subscriptions \
  -H 'content-type: application/json' \
  -d '{"instrument_id":"EUR/USD","market_depth":1}'
curl localhost:8080/status
curl localhost:8080/status/last-price/EUR%2FUSD
```

## Test

```bash
go test ./...
```
