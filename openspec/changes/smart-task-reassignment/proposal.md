# OpenSpec change: smart-task-reassignment

## proposal.md
### Title
Smart Task Reassignment

### Goal
On freelancer rejection, automatically find the next-best freelancer (rating desc, distance asc tie-break) and trigger a new offer; cap at 3 reassignments then mark task `failed`; notify the client on each reassignment.

### Scope
- task-service: new `RejectTaskOffer` RPC + outbox event `task.reassignment_requested.v1`
- matching-service: consume reassignment event, distance tie-break via geo-service, emit `match.found`
- notification-service: existing `match.found` consumer already dedups by `match_id`; client notification is emitted there
- No UI changes.

### Non-goals
- Persistence migrations, auth, UI.

## design.md
### Workflow (Mermaid)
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

### Contracts
- New proto RPC `RejectTaskOffer` in `proto/task/v1/task.proto` (idempotency key: `X-Idempotency-Key`).
- New NATS subject `task.reassignment_requested.v1` (outbox in task-service; subscriber in matching-service).
- `MatchCandidate` gains optional `distance_km` (proto `matching/v1/matching.proto`) for observability.

### State
- `Task.ReassignmentCount` (int32) — owned by task-service.
- Terminal guard: a late `task.reassignment_requested.v1` for a `failed` task is ignored (status check before increment).

### Edge cases
- EC-001: count==3 → failed, no event.
- EC-002: identical ratings → distance tie-break.
- EC-003: geo error → rating-only fallback.
- EC-004: duplicate event dedup by task_id.
- EC-005: no candidates → failed immediately.
- EC-006: NATS down → outbox retains.

## specs/delta.md
- task-service: `RejectTaskOffer` usecase + repo method + outbox event.
- matching-service: subscriber for `task.reassignment_requested.v1`, `RankCandidates(workers, taskCity)` with distance tie-break.
- notification-service: no code change required (existing consumer handles `match.found`).

## tasks.md
- [x] Add `RejectTaskOffer` to task proto + generate
- [x] Implement `RejectTaskOffer` in task-service usecase/repo/handler
- [x] Add `task.reassignment_requested.v1` subscriber in matching-service
- [x] Implement distance tie-break ranking in matching-service
- [x] Write Go tests for EC-001..EC-006
- [x] Run buf generate, go build ./..., go test ./...
- [x] Run validate:arch, openspec:validate, validate:state
