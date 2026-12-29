# Design — Smart Task Reassignment

## Mermaid workflow
```mermaid
sequenceDiagram
  participant TS as task-service
  participant MS as matching-service
  participant GS as geo-service
  participant NS as notification-service
  participant CL as client

  CL->>TS: RejectTaskOffer(task_id, worker_id)
  alt ReassignmentCount >= 3
    TS-->>TS: task.status = failed
    TS--xMS: (no event)
  else
    TS->>TS: ReassignmentCount++
    TS->>+MS: task.reassignment_requested.v1 (outbox)
    MS->>MS: CreatePendingIfAbsent(task_id)
    MS->>GS: GetDistance(task_city, worker_city)
    MS->>MS: rank by rating desc, distance asc tie-break
    alt no candidates
      MS-->>TS: (task failed via separate path)
    else
      MS->>+NS: match.found (outbox)
      NS->>NS: dedup by match_id
      NS->>CL: task.reassigned notification
    end
  end
```

## Contracts
- `proto/task/v1/task.proto`: add `rpc RejectTaskOffer(RejectTaskOfferRequest) returns (RejectTaskOfferResponse)`; request carries `task_id`, `worker_id`; idempotency via `X-Idempotency-Key`.
- `proto/matching/v1/matching.proto`: add `double distance_km = 4;` to `MatchCandidate` (observability only).
- NATS: new subject `task.reassignment_requested.v1` (task-service outbox → matching-service subscriber).

## State ownership
- `Task.ReassignmentCount` and `Task.Status` — task-service only.
- `MatchResult` — matching-service only.
- Notification dedup — notification-service only.

## Terminal guards
- If `Task.Status != "open"` or `ReassignmentCount >= 3` → set `failed`, emit no event.
- Late duplicate `task.reassignment_requested.v1` for the same `task_id` → `CreatePendingIfAbsent` returns existing match; subscriber skips.

## Ranking algorithm
1. Fetch candidates via `WorkerFacade.SearchBySkills` (limit 10).
2. Fetch rating per candidate via `ReviewService`.
3. If ratings are exactly equal, call `GeoService.GetDistance(task_city, worker_city)`; smaller distance wins.
4. If geo returns error, keep original order (rating-only) — no retry storm.

## Edge cases
- EC-001: count==3 → failed, no event.
- EC-002: identical ratings → distance tie-break.
- EC-003: geo error → rating-only fallback.
- EC-004: duplicate event dedup by task_id.
- EC-005: no candidates → failed immediately.
- EC-006: NATS down → outbox retains.
