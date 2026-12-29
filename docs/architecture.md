# Architecture — Freelance Marketplace (Smart Task Reassignment)

See also: [architecture-map.html](architecture-map.html) and [openspec/changes/smart-task-reassignment/design.md](../openspec/changes/smart-task-reassignment/design.md).

## 1. Bounded Contexts & Scope

The repository contains 12 Go microservices following Clean Architecture (`domain/`, `usecase/`, `gateway/`, `handler/`, `repository/`, `infra/`).

| Service | Scope | Role in Smart Task Reassignment |
|---|---|---|
| `api-gateway` | Modified | Exposes `POST /api/v1/tasks/{task_id}/reject` (Bearer JWT `sub`), `GET /health`, gRPC `RejectOffer`, and threads `reassignment_count` in task responses. |
| `task-service` | Modified | System-of-record for `Task` (`status`, `assigned_worker_id`, `reassignment_count`, `rejected_worker_ids`). Handles `RejectOffer`, subscribes to `match.found` and `match.failed`, publishes `task.created`, `task.offer.rejected`, and `task.failed` via outbox. |
| `matching-service` | Modified | Subscribes to `task.created` (attempt 0) and `task.offer.rejected` (attempts 1..3), caches `SkillAnalyzer` output per task, excludes `rejected_worker_ids`, calls `GeoService.GetDistancesBatch` once for tied-rating groups, publishes `match.found` or `match.failed` via outbox. |
| `geo-service` | Modified | Canonical city dictionary & Haversine distance calculator (`GetDistancesBatch`). Adds canonical alias resolution (`Moscow` -> `moscow`, `Saint Petersburg` -> `spb`, etc.) while keeping `NotFound` for unknown cities. |
| `notification-service` | Modified | Subscribes to `match.found` (sends worker offer + client `task_reassigned` notification when `is_reassignment=true`) and `task.failed` (sends client `task_failed` notification), with atomic retryable deduplication. |
| `skill-analyzer` | Unchanged neighbor | Called once on attempt #0 by `matching-service` (`AnalyzeText`); output cached across reassignments. |
| `worker-facade` | Unchanged neighbor | Called by `matching-service` (`SearchBySkills`); returns `Worker` with `city_id` and `city_name` while insulating closed services (`worker-profile`, `portfolio-service`, `verification-service`). |
| `review-service` | Unchanged neighbor | Called by `matching-service` (`GetAverageRating`). |
| `worker-profile`, `portfolio-service`, `verification-service`, `config-service` | Untouched | Closed behind `worker-facade` (`deploy/network-policies/closed-services.yaml`) or out of scope. |

## 2. Smart Task Reassignment Workflow (Mermaid)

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

    Note over TS,NS: Initial Assignment (Attempt 0)
    TS->>NATS: [outbox] task.created (task_id, client_id, description, city)
    NATS-->>MS: task.created (dedup: task_id:0)
    MS->>SA: gRPC AnalyzeText(description) [cached for task_id]
    MS->>WF: gRPC SearchBySkills(requirements) -> workers (+city_id)
    MS->>RS: gRPC GetAverageRating(worker_id)
    opt Tied top ratings
        MS->>GEO: gRPC GetDistancesBatch(unique city pairs) [1 batch RPC]
    end
    alt Eligible candidate found
        MS->>NATS: [outbox] match.found (attempt=0, is_reassignment=false)
        NATS-->>TS: match.found -> status=assigned, assigned_worker_id=W1
        NATS-->>NS: match.found -> SendOffer(W1)
    else No eligible candidates on attempt 0
        MS->>NATS: [outbox] match.failed (attempt=0, reason=no_eligible_candidates)
        NATS-->>TS: match.failed -> status=failed + [outbox] task.failed
        NATS-->>NS: task.failed -> Notify client (task_failed)
    end

    Note over W,NS: Offer Rejection & Smart Reassignment (Attempts 1..3)
    W->>GW: POST /api/v1/tasks/{id}/reject (Bearer JWT sub=W1)
    GW->>TS: gRPC RejectOffer(task_id, worker_id=W1, reason)

    alt reassignment_count < 3 (Reassignments #1, #2, #3)
        TS->>TS: Validate assigned_worker_id==W1; count++; status=open; append W1 to rejected_worker_ids
        TS->>NATS: [outbox] task.offer.rejected (attempt=count, rejected_worker_ids, client_id, city)
        TS-->>GW: 200 OK (status=open, reassignment_count=count, reassignment_triggered=true)
        NATS-->>MS: task.offer.rejected (dedup: task_id:attempt)
        Note right of MS: Reuse cached SkillAnalyzer output (0 upstream calls on cache hit)
        MS->>WF: gRPC SearchBySkills(cached requirements)
        MS->>MS: Filter out rejected_worker_ids
        MS->>RS: gRPC GetAverageRating(remaining workers)
        opt Tied ratings among remaining candidates
            MS->>GEO: gRPC GetDistancesBatch(unique city pairs) [unknown city -> worst-case, never 0]
        end
        alt Next best candidate W2 found
            MS->>NATS: [outbox] match.found (attempt=count, is_reassignment=true, worker=W2, prev=W1, client_id)
            NATS-->>TS: match.found -> status=assigned, assigned_worker_id=W2
            NATS-->>NS: match.found -> SendOffer(W2) + Notify client (task_reassigned)
        else No eligible candidates remaining (e.g. attempt #1..#3 dead-end)
            MS->>NATS: [outbox] match.failed (attempt=count, reason=no_eligible_candidates)
            NATS-->>TS: match.failed -> status=failed + [outbox] task.failed
            NATS-->>NS: task.failed -> Notify client (task_failed)
        end
    else reassignment_count == 3 (Rejection #4 — Limit Exceeded)
        TS->>TS: status=failed, assigned_worker_id="", count stays 3
        TS->>NATS: [outbox] task.failed (reason=max_reassignments_exceeded, reassignment_count=3)
        TS-->>GW: 200 OK (status=failed, reassignment_count=3, reassignment_triggered=false)
        NATS-->>NS: task.failed (dedup: task.failed:task_id) -> Notify client (task_failed)
    end
```

## 3. Task State Machine

```mermaid
stateDiagram-v2
    [*] --> open : CreateTask (count=0)
    open --> assigned : match.found (attempt == count)
    open --> failed : match.failed (no eligible candidates)
    assigned --> open : RejectOffer (count < 3) / count++ & emit task.offer.rejected
    assigned --> failed : RejectOffer (count == 3) / emit task.failed
    failed --> [*] : Terminal (late events ignored)
```
