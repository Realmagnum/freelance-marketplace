# Capability: smart-rematching

## ADDED Requirements

### Requirement: Event-Driven Re-Matching on Offer Rejection

`matching-service` SHALL subscribe to `task.offer.rejected`, exclude all previously rejected freelancers (`rejected_worker_ids`), rank remaining candidates, and atomically publish `match.found` (with `attempt`, `is_reassignment=true`, `previous_worker_id`, `client_id`) or `match.failed` via its outbox.

#### Scenario: Next best eligible freelancer selected on rejection

- **WHEN** `task.offer.rejected` arrives for `task-1` with `reassignment_count = 1` and `rejected_worker_ids = ["w3"]`
- **THEN** `matching-service` excludes `w3`, selects the highest-ranked remaining candidate, and atomically enqueues `match.found` with `attempt = 1`, `is_reassignment = true`, and `previous_worker_id = "w3"`

#### Scenario: Zero eligible candidates emits match.failed

- **WHEN** all matching freelancers are in `rejected_worker_ids` (or zero candidates exist on attempt #0 or reassignment #1..#3)
- **THEN** `matching-service` marks the match attempt `"failed"` and atomically enqueues `match.failed` with reason `"no_eligible_candidates"`

### Requirement: Cached Immutable Skill Analysis Across Retries

`matching-service` SHALL cache the deterministic `SkillAnalyzerService.AnalyzeText` output per `task_id` on attempt #0 and reuse it across reassignment attempts #1..#3 without redundant upstream RPC calls.

#### Scenario: SkillAnalyzer invoked once across initial match and 3 reassignments

- **WHEN** a task completes initial matching on `task.created` and subsequently receives 3 `task.offer.rejected` events
- **THEN** `matching-service` calls `SkillAnalyzerService.AnalyzeText` exactly once (on attempt #0) and reuses cached requirements for attempts #1, #2, and #3

### Requirement: Composite Per-Attempt Deduplication and Retryability

`matching-service` SHALL key match attempts by composite `(task_id, attempt)` so distinct reassignments proceed independently, replays of finalized attempts are ignored, and transient downstream RPC errors keep the attempt `pending` for retry.

#### Scenario: Transient RPC error remains retryable

- **WHEN** `worker-facade` or `review-service` returns a transient error on attempt #1
- **THEN** `matching-service` leaves attempt #1 in `"pending"` without emitting `match.found` or `match.failed`, and a redelivered `task.offer.rejected` for attempt #1 retries and completes

#### Scenario: Defense-in-depth blocks attempts above limit 3

- **WHEN** `task.offer.rejected` arrives with `reassignment_count > 3`
- **THEN** `matching-service` refuses to invoke downstream RPCs and emits `match.failed` with reason `"max_reassignments_exceeded"`
