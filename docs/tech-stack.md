# Tech Stack — Freelance Marketplace

- Go 1.25+ monorepo (single `go.mod`), standard library tests.
- gRPC + protobuf via `buf generate` (`proto/` -> `gen/`).
- NATS event bus with transactional-style outbox publisher (in-memory store).
- HTTP edge via `api-gateway` (`net/http`).
- No additional third-party dependencies introduced by the Smart Task Reassignment feature.
