# Design — smart-task-reassignment

## Architecture decisions

Links: [docs/architecture.md](../../../docs/architecture.md) · [docs/architecture-map.html](../../../docs/architecture-map.html) · [PRODUCT.md](../../../PRODUCT.md) · [SECURITY.md](../../../SECURITY.md).

### 11-Dimension Clarify Gate Closure

| # | Dimension | Explicit Decision |
|---|-----------|-------------------|
| 1 | **Public entry point** | `POST /api/v1/tasks/{task_id}/reject` + `GET /health` on `api-gateway` HTTP (`:8080`), plus `GatewayService.RejectOffer` (`:50051`) delegating via gRPC to `TaskService.RejectOffer` (`:50052`). Thread `reassignment_count` through `GetTask` / `ListTasks` HTTP & gRPC. |
| 2 | **State owner (system-of-record)** | `task-service` is the sole owner and mutator of `Task` (`status`, `assigned_worker_id`, `reassignment_count`, `rejected_worker_ids`). `matching-service` owns `MatchResult` (per `(task_id, attempt)`). `notification-service` owns `Notification` delivery & dedup ledger. `geo-service` owns canonical `City`/`Region` dictionary. |
| 3 | **Trusted identity source** | `POST /api/v1/tasks/{task_id}/reject` requires `Authorization: Bearer <jwt>` (HS256 signed with `JWT_SECRET`); `worker_id` is extracted from `sub`. Missing/invalid token -> `401`. Conflicting body `worker_id` -> `403`. `task-service` verifies `task.AssignedWorkerID == worker_id` (`PermissionDenied` -> `403`). |
| 4 | **Event ordering & terminal guards** | `TaskStatusFailed = "failed"` is strictly terminal: late or replayed `match.found` / `match.failed` cannot resurrect a failed task. `task-service` ignores events where `event.Attempt != int(task.ReassignmentCount)` or `task.Status != TaskStatusOpen` or `event.WorkerID` is in `RejectedWorkerIDs`. |
| 5 | **Delivery & deduplication** | Every NATS consumer enforces composite `dedup_key`: `matching-service` (`task_id:attempt`), `task-service` (`match.found:<match_id>`, `match.failed:<match_id>`), `notification-service` (`match.found:<match_id>`, `task.failed:<task_id>`). Transient downstream errors keep `MatchResult` in `pending` (`matching-service`) or `Release(dedupKey)` (`notification-service`) so redelivery retries cleanly. |
| 6 | **Numeric limits (exact boundary)** | `MaxReassignments = 3`. Initial offer is `reassignment_count = 0`. Check `task.ReassignmentCount < 3` BEFORE increment: rejections 1, 2, 3 increment `0->1`, `1->2`, `2->3` and trigger re-matching. Rejection #4 sees `reassignment_count == 3` (`3 < 3` false), keeps count at `3`, marks `status = "failed"`, and emits `task.failed`. Defense-in-depth in `matching-service` rejects `attempt > 3`. |
| 7 | **Join keys & canonical dictionary** | `geo-service` canonical IDs are `moscow`, `spb`, `novosibirsk`, `kazan`, `ekaterinburg` (matching `worker-profile` `CityID` for `w1..w5`). Align `task-service` seeds to canonical IDs AND add case-insensitive display-name/Russian alias lookup in `geo-service` (`Moscow`/`Москва` -> `moscow`, `Saint Petersburg`/`Санкт-Петербург` -> `spb`, etc.). Missing or unknown worker city (`w6..w15`) uses `DistanceKnown: false` (never `0 km`), sorting strictly after any known distance. |
| 8 | **Terminal branches (including #1)** | (a) 0 eligible candidates on attempt #0 (initial match) -> `match.failed` -> `task.status = "failed"` + `task.failed` -> client notified. (b) 0 remaining candidates on reassignment #1..#3 -> `match.failed` -> `task.status = "failed"` + `task.failed` -> client notified. (c) Rejection #4 (`reassignment_count == 3`) -> `task.status = "failed"` + `task.failed` -> client notified. |
| 9 | **Atomic write path** | Every domain event (`task.created`, `task.offer.rejected`, `task.failed`, `match.found`, `match.failed`) is appended to the service's in-memory outbox under the same repository mutex transaction as the state mutation. Zero direct `nc.Publish()` in usecases. |
| 10 | **RPC fan-out & batch contracts** | `matching-service` invokes `GeoService.GetDistancesBatch` ONCE per match attempt (only when `>= 2` candidates share an identical rating within `1e-9`), passing deduplicated `(taskCity, workerCity)` pairs — never calling `GetDistance` in a loop. Worker `city_id` is read directly from `WorkerFacadeService.SearchBySkills` response without extra RPCs. |
| 11 | **Cached immutable inputs across retries** | `matching-service` caches `AnalysisResult` (from `SkillAnalyzerService.AnalyzeText`) keyed by `task_id` on attempt #0 and reuses the cached requirements on reassignment attempts #1..#3 (and transient retries), calling `SkillAnalyzer` at most once per task unless cold-started. |

## Event Topology & Ownership

| NATS Subject | Publisher | Write Path | Consumers | Consumer `dedup_key` | `on_duplicate` |
|---|---|---|---|---|---|
| `task.created` | `task-service` | `outbox` | `matching-service` | `task_id:0` | `ignore` (retry if `pending`) |
| `task.offer.rejected` | `task-service` | `outbox` | `matching-service` | `task_id:reassignment_count` | `ignore` (retry if `pending`) |
| `match.found` | `matching-service` | `outbox` | `task-service`, `notification-service` | `match.found:<match_id>` (fallback `task_id:attempt`) | `ignore` |
| `match.failed` | `matching-service` | `outbox` | `task-service` | `match.failed:<match_id>` (fallback `task_id:attempt`) | `ignore` |
| `task.failed` | `task-service` | `outbox` | `notification-service` | `task.failed:<task_id>` | `ignore` |

## Workflow Diagram (Mermaid)

```mermaid
sequenceDiagram
    autonumber
    participant W as Freelancer (JWT sub)
    participant GW as api-gateway
    participant TS as task-service
    participant NATS as NATS Event Bus
    participant MS as matching-service
    participant SA as skill-analyzer
    participant WF as worker-facade
    participant RS as review-service
    participant GEO as geo-service
    participant NS as notification-service

    Note over TS,NS: Attempt 0 — Initial Assignment
    TS->>NATS: [outbox] task.created (task_id, client_id, description, city)
    NATS-->>MS: task.created (dedup: task_id:0)
    MS->>SA: gRPC AnalyzeText(description) [persisted in task analysis cache]
    MS->>WF: gRPC SearchBySkills(requirements) -> workers (+city_id)
    MS->>RS: gRPC GetAverageRating(worker_id)
    opt Tied ratings (|r1 - r2| <= 1e-9)
        MS->>GEO: gRPC GetDistancesBatch(deduplicated city pairs) [1 batch RPC]
    end
    alt Eligible candidate found (W1)
        MS->>NATS: [outbox] match.found (match_id, attempt=0, is_reassignment=false, worker=W1, client_id)
        NATS-->>TS: match.found -> status=assigned, assigned_worker_id=W1
        NATS-->>NS: match.found -> offer to W1
    else No eligible candidates on attempt 0
        MS->>NATS: [outbox] match.failed (match_id, attempt=0, reason=no_eligible_candidates)
        NATS-->>TS: match.failed -> status=failed + [outbox] task.failed
        NATS-->>NS: task.failed -> notify client (task_failed)
    end

    Note over W,NS: Offer Rejection & Smart Reassignment (Attempts 1..3)
    W->>GW: POST /api/v1/tasks/{task_id}/reject (Authorization: Bearer JWT sub=W1)
    GW->>GW: Verify HS256 JWT sub; reject missing (401) or spoofed body worker_id (403)
    GW->>TS: gRPC RejectOffer(task_id, worker_id=W1, reason)

    alt task.reassignment_count < 3 (Reassignments #1, #2, #3)
        TS->>TS: Verify status==assigned & assigned_worker_id==W1; count++; status=open; append W1 to rejected_worker_ids
        TS->>NATS: [outbox] task.offer.rejected (attempt=count, rejected_worker_ids, client_id, description, city)
        TS-->>GW: 200 OK (status=open, reassignment_count=count, reassignment_triggered=true)
        NATS-->>MS: task.offer.rejected (dedup: task_id:count)
        Note right of MS: Cache HIT: reuse AnalysisResult from attempt 0 (0 SkillAnalyzer RPCs)
        MS->>WF: gRPC SearchBySkills(cached requirements)
        MS->>MS: Exclude all rejected_worker_ids
        MS->>RS: gRPC GetAverageRating(eligible workers)
        opt Tied ratings among remaining candidates
            MS->>GEO: gRPC GetDistancesBatch(unique city pairs) [unknown city -> DistanceKnown=false, never 0]
        end
        alt Next best candidate W2 found
            MS->>NATS: [outbox] match.found (attempt=count, is_reassignment=true, worker=W2, previous_worker_id=W1, client_id)
            NATS-->>TS: match.found -> status=assigned, assigned_worker_id=W2
            NATS-->>NS: match.found -> offer to W2 + notify client (task_reassigned)
        else No remaining eligible candidates (attempt #1..#3 dead-end)
            MS->>NATS: [outbox] match.failed (attempt=count, reason=no_eligible_candidates)
            NATS-->>TS: match.failed -> status=failed + [outbox] task.failed
            NATS-->>NS: task.failed -> notify client (task_failed)
        end
    else task.reassignment_count == 3 (4th Rejection — Recursion Limit Exceeded)
        TS->>TS: status=failed, assigned_worker_id="", reassignment_count stays 3
        TS->>NATS: [outbox] task.failed (reason=max_reassignments_exceeded, reassignment_count=3)
        TS-->>GW: 200 OK (status=failed, reassignment_count=3, reassignment_triggered=false)
        NATS-->>NS: task.failed (dedup: task.failed:task_id) -> notify client (task_failed)
    end
```

## Service decomposition

| Service | Bounded Context | Storage | Responsibility |
|---------|-----------------|---------|----------------|
| `api-gateway` | Gateway / Edge | Stateless | Public HTTP/gRPC entry point, JWT `sub` auth, `POST /api/v1/tasks/{id}/reject`, `GET /health` |
| `task-service` | Task Lifecycle | `task_store` (in-memory + outbox) | System-of-record for `Task`, `RejectOffer`, max-3 limit, `match.found`/`match.failed` consumer |
| `matching-service` | Candidate Matching | `matching_store` (in-memory + outbox + analysis cache) | Initial & reassignment matching, exclusion filtering, cached analysis, rating + batch geo ranking |
| `geo-service` | Geo Dictionary | `geo_store` (in-memory) | Canonical city/alias lookup and Haversine `GetDistancesBatch` |
| `notification-service` | Stakeholder Comms | `notification_store` (in-memory + retryable dedup) | Worker offers, client `task_reassigned` alerts, client `task_failed` alerts |

## Measurable targets (SLOs)

| Metric | Target | Verification command / tool |
|--------|--------|-----------------------------|
| API P95 latency (`api-gateway` in-process HTTP) | < 200 ms | Go `httptest` latency assertion in `services/api-gateway/handler/http_test.go` |
| Build & full test suite duration | < 300 s | `go build ./...` & `go test ./...` |
| Deterministic architecture & state gates | 0 blocking findings | `npm run validate:arch`, `npm run openspec:validate`, `npm run validate:state` |

## Security boundaries

- Bearer HS256 JWT authentication on `POST /api/v1/tasks/{task_id}/reject` with `401` on missing/invalid token and `403` on body `worker_id` spoofing or non-assigned worker.
- Closed services (`worker-profile`, `portfolio-service`, `verification-service`) remain strictly behind `worker-facade`.
- Strict `reassignment_count <= 3` cap prevents unbounded NATS event recursion.

## Risks & `edge_cases[]` Test Bindings

| Risk | Mitigation | `edge_cases[]` ID & Test Path |
|---|---|---|
| Off-by-one recursion limit (allowing 4th reassignment or failing on 3rd) | Check `< 3` before increment in `task-service` + defense-in-depth `> 3` check in `matching-service` | `EC-TS-001` (`services/task-service/usecase/task_test.go`), `EC-MS-007` (`services/matching-service/usecase/matching_test.go`) |
| Seed/display-name mismatch (`"Saint Petersburg"` vs `"spb"`) or unknown city defaulting to `0 km` | Align `task-service` seeds + alias lookup in `geo-service` + `DistanceKnown=false` fallback | `EC-TS-005`, `EC-GEO-001`, `EC-GEO-002`, `EC-MS-002` |
| N+1 `GetDistance` sync RPC storm on tied ratings | Single `GeoService.GetDistancesBatch` call for deduplicated city pairs in tied groups | `EC-MS-001` (`services/matching-service/usecase/matching_test.go`) |
| Redundant `SkillAnalyzer.AnalyzeText` calls on reassignments #1..#3 | Cache `AnalysisResult` per `task_id` on attempt #0 | `EC-MS-003` (`services/matching-service/usecase/matching_test.go`) |
| Silent dead-end when 0 eligible candidates remain on attempt #0 or #1..#3 | Emit `match.failed` -> `task.status=failed` + `task.failed` -> client alert | `EC-TS-004`, `EC-MS-005`, `EC-NS-005` |
| Zombie transition from late/replayed `match.found` after failure or newer attempt | Terminal `failed` guard + exact `attempt == reassignment_count` check + dedup | `EC-TS-002` (`services/task-service/usecase/task_test.go`) |
| Swallowed retries on transient RPC/delivery errors vs duplicate notifications on replay | Retryable `pending` state (`matching-service`) & `TryBegin`/`Commit`/`Release` (`notification-service`) | `EC-MS-006`, `EC-NS-003`, `EC-NS-004` |
| Spoofed or unauthenticated offer rejection | HS256 JWT `sub` check (`401`/`403`) + `AssignedWorkerID` ownership check (`403`) | `EC-GW-001`, `EC-GW-002`, `EC-GW-003`, `EC-TS-003` |
| Unwired NATS subscribers or `GEO_SERVICE_ADDR` missing in `main.go` | Wire all subscribers & clients in `main.go` + cross-service integration test | `EC-TS-006` (`services/task-service/integration_test.go`) |
