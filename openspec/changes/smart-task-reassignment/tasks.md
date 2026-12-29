# Tasks

## 1. Protobuf contracts and generation

- [ ] 1.1 Extend `proto/task/v1/task.proto` with `AssignWorker`, `ReassignTask`, `FailTask` RPCs and request/response messages; extend `proto/matching/v1/matching.proto` with `offer_id`, `is_reassignment`, `reassignment_count` and `RejectOffer`; extend `proto/geo/v1/geo.proto` with `ResolveCity`; extend `proto/api-gateway/v1/gateway.proto` with `RejectOffer`; verify with `cd proto; buf lint`.
- [ ] 1.2 Run `cd proto; buf generate` and verify generated code compiles (`go build ./...`) and new messages/RPCs appear under `gen/`.

## 2. geo-service city resolution

- [ ] 2.1 Implement `FindCityByName` repository lookup and `ResolveCity` usecase/handler; verify response for `Moscow`/`moscow` resolves to `moscow` and unknown city returns not-found (`services/geo-service/usecase/geo_test.go`).
- [ ] 2.2 Verify `GetDistancesBatch` returns distances for multiple worker cities in one call and test passes (`go test ./services/geo-service/...`).

## 3. task-service reassignment lifecycle

- [ ] 3.1 Add domain transitions `Reassign` and `Fail` with max-3 guard and terminal `failed` status; verify transitions and limit in `services/task-service/domain/models_test.go`.
- [ ] 3.2 Add `AssignWorker`, `ReassignTask`, `FailTask` usecases/repository/handler and outbox events `task.reassigned`/`task.failed` with deterministic event ids; verify outbox payloads, count increment, limit rejection, and terminal guard (`services/task-service/usecase/task_test.go`).

## 4. matching-service reassignment engine

- [ ] 4.1 Carry `city_id` from worker-facade response into matching `WorkerInfo`; verify mapping in `services/matching-service/gateway/worker_facade_test.go`.
- [ ] 4.2 Add geo and task gRPC clients (`ResolveCity`, `GetDistancesBatch`, `ReassignTask`, `FailTask`) and wire env addresses in `services/matching-service/main.go`; verify build and fake-driven gateway tests.
- [ ] 4.3 Implement ranking with rating desc, distance asc tie-break (unresolved `+Inf`), worker_id asc; cache ranked list; verify EC-001/EC-002/EC-003 in `services/matching-service/usecase/matching_test.go`.
- [ ] 4.4 Implement `RejectOffer` RPC + `offer.rejected` outbox event, subscriber dedup (`event_id`), state guard, candidate exclusion, re-offer with new `offer_id`, and limit/no-candidate fail path; verify EC-004/005/006/008/009 and subscriber dedup EC-007 in matching tests.
- [ ] 4.5 Update `match.found` emission payload with `offer_id`, `is_reassignment`, `reassignment_count`; verify event payload in matching usecase tests.

## 5. notification-service client notifications

- [ ] 5.1 Extend match-found handling with `offer_id` dedup fallback and record offers; verify duplicate match event yields one offer (`services/notification-service/usecase/notification_test.go`).
- [ ] 5.2 Add `task.reassigned` and `task.failed` subscribers/handlers with event_id dedup writing client notifications; verify client notification content, failure reason, and duplicate suppression (EC-011/012/013).

## 6. api-gateway rejection endpoint

- [ ] 6.1 Add matching-service client (`MATCHING_SERVICE_ADDR`) and `POST /api/v1/offers/reject` handler plus `GatewayService.RejectOffer`; update `docs/api-gateway.yaml`; verify 202 success and 400 validation (`services/api-gateway/handler/http_test.go`).
- [ ] 6.2 Wire gateway client in `services/api-gateway/main.go` and verify `go build ./...`.

## 7. Integration, docs, and verification gates

- [ ] 7.1 Update `service-map.yaml` for all 12 services (events, dedup keys, dependencies, edge_cases test paths) and verify `npm run validate:arch:design` and `npm run render:arch`.
- [ ] 7.2 Run `go test ./...` and verify all unit tests pass including every EC-001..EC-016 test path.
- [ ] 7.3 Update `.project/state.json` and `.project/board.md` with verification evidence; verify `npm run validate:arch`, `npm run validate:state`, `npm run openspec:validate` pass.

## Workflow follow-up

- Archive the OpenSpec change after review requirements are satisfied.
