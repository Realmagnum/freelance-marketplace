# Tech Stack (Brownfield Inventory)

## Adaptive Profile (`state.profile`)

- **mode:** `brownfield`
- **topology:** `microservices` (12 Go services total; 5 in-scope for Smart Task Reassignment)
- **surface:** `api-only` (HTTP + gRPC `api-gateway`, internal gRPC + NATS event bus)
- **stackPreset:** `go-grpc-nats`

## Existing Stack & Toolchain

- **Language:** Go (`go.mod` module `github.com/sskorolev/freelance-marketplace`, Go 1.25+)
- **Sync Transport:** gRPC (`google.golang.org/grpc`), Protobuf v3 (`proto/<svc>/v1/*.proto`), codegen via `buf generate` (`gen/`)
- **HTTP Gateway:** Go `net/http` on `api-gateway` (`:8080`, `/api/v1/tasks*`, `/health`)
- **Async Event Bus:** NATS (`github.com/nats-io/nats.go`) with per-service transactional outbox poller (`100ms`)
- **Storage:** Thread-safe in-memory repositories (`sync.Mutex` / `sync.RWMutex`) with isolated bounded-context ownership
- **Testing:** Go standard library `testing` + `net/http/httptest` + in-process mocks/integration harnesses (`go test ./...`)
- **Architecture & Spec Governance:** OpenSpec v2.4.2 (`openspec/`), deterministic validators (`validate:arch`, `validate:state`, `render:arch`)
