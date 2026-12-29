# Tasks — smart-task-reassignment

Every task states its observable verification criteria (command, test, or artifact).

## Stage 1: Planning & Contracts (Read-Only on Go/Proto)
- [x] Author `PRODUCT.md`, `SECURITY.md`, `docs/requirements.md`, `docs/tech-stack.md`, `docs/architecture.md`, `docs/api-gateway/api.yaml` — verify files exist and cover all 11 Clarify Gate dimensions
- [x] Author `service-map.yaml` for `api-gateway`, `task-service`, `matching-service`, `geo-service`, `notification-service` — verify `npm run validate:arch:design && npm run render:arch` exit 0
- [x] Author OpenSpec change `openspec/changes/smart-task-reassignment/` (`proposal.md`, `design.md` with Mermaid diagram, delta `specs/`, `tasks.md`) — verify `npm run openspec:validate` exits 0

## Stage 2: Protobuf & Service Implementation
- [x] **Proto Contracts:** Update `proto/task/v1/task.proto`, `proto/api-gateway/v1/gateway.proto`, and `proto/matching/v1/matching.proto`; run `cd proto && buf lint && buf generate` — verify exit 0 and updated `gen/` stubs
- [x] **`geo-service`:** Add canonical city ID + case-insensitive English/Russian display-name alias resolution in `repository/memory.go`; add `services/geo-service/usecase/geo_test.go` covering `EC-GEO-001`, `EC-GEO-002` — verify `go test ./services/geo-service/...` exits 0
- [x] **`task-service`:** Add `RejectOffer` usecase/handler/repo, `MaxReassignments = 3` boundary, `RejectedWorkerIDs`, NATS subscribers for `match.found` & `match.failed` wired in `main.go`, outbox events `task.offer.rejected` & `task.failed`, canonical seed city IDs; add `services/task-service/usecase/task_test.go` covering `EC-TS-001..005` — verify `go test ./services/task-service/...` exits 0
- [x] **`matching-service`:** Thread `CityID`/`CityName` in `WorkerFacadeGateway`, add `GeoGateway` (`GetDistancesBatch`) wired via `GEO_SERVICE_ADDR` in `main.go`, subscribe to `task.offer.rejected` in `main.go`, add per-attempt `(task_id, attempt)` dedup with retryable `pending` state, cache immutable `AnalysisResult` per `task_id`, rank by rating desc + batch geo distance asc (`DistanceKnown=false` fallback, never `0`), emit `match.found` / `match.failed` via outbox; add `services/matching-service/usecase/matching_test.go` covering `EC-MS-001..007` — verify `go test ./services/matching-service/...` exits 0
- [x] **`notification-service`:** Record notifications in `MemoryNotificationRepository` with retryable dedup (`TryBegin`/`Commit`/`Release`), notify client (`task_reassigned`) on reassignment `match.found` (`is_reassignment=true`), subscribe to `task.failed` in `main.go` to notify client (`task_failed`); add `services/notification-service/usecase/notification_test.go` covering `EC-NS-001..005` — verify `go test ./services/notification-service/...` exits 0
- [x] **`api-gateway`:** Add HS256 Bearer JWT `sub` verifier, `POST /api/v1/tasks/{task_id}/reject`, `GET /health`, gRPC `RejectOffer`, error-code mapping (`400`/`401`/`403`/`404`/`409`), thread `reassignment_count` in `GetTask`/`ListTasks`; add `services/api-gateway/handler/http_test.go` covering `EC-GW-001..005` + P95 latency assertion — verify `go test ./services/api-gateway/...` exits 0
- [x] **Cross-Service Integration Test:** Add `services/task-service/integration_test.go` covering `EC-TS-006` (full seeded chain `w3 -> w1 vs w5 geo tie-break -> w5 -> w8 -> failed` + client notifications + 0 redundant `SkillAnalyzer` calls) — verify `go build ./... && go test ./... && npm run validate:arch` exit 0

## Stage 3: Independent Verification
- [x] Run fresh-context verification (`12-verifier` 5 Conformance Passes + `13-checker` policy/reasoning audit) — verify `go build ./...`, `go test ./...`, `npm run validate:arch`, `npm run openspec:validate`, and `npm run validate:state` all exit 0 and record `VERIFY`/`CHECK` in `.project/board.md`
