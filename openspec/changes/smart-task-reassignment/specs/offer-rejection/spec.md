# Capability: offer-rejection

## ADDED Requirements

### Requirement: Authenticated Offer Rejection Entry Point

The system SHALL expose `POST /api/v1/tasks/{task_id}/reject` on `api-gateway` (and `RejectOffer` on `GatewayService` and `TaskService`) enforcing Bearer JWT `sub` authentication and server-side assigned-worker ownership per `SECURITY.md`.

#### Scenario: Missing or invalid Bearer token returns 401

- **WHEN** a caller sends `POST /api/v1/tasks/task-1/reject` without a valid `Authorization: Bearer <jwt>` token
- **THEN** `api-gateway` MUST return HTTP `401 Unauthorized` without calling `task-service`

#### Scenario: Spoofed or non-assigned worker returns 403

- **WHEN** an authenticated caller sends a rejection where body `worker_id` differs from JWT `sub`, OR `sub` does not match the task's `assigned_worker_id`
- **THEN** the system MUST reject the request with HTTP `403 Forbidden` (gRPC `PermissionDenied`) and leave task state unchanged

### Requirement: Strict 3-Reassignment Recursion Limit

`task-service` SHALL be the sole system-of-record for `Task` state, allowing at most 3 reassignments (`reassignment_count` transitions `0 -> 1 -> 2 -> 3`), and SHALL atomically transition the task to `"failed"` (`TaskStatusFailed`) with a `task.failed` outbox event on the 4th rejection per `PRODUCT.md`.

#### Scenario: Reassignments 1 through 3 trigger automated re-matching

- **WHEN** the assigned freelancer rejects an offer on a task whose `reassignment_count` is `0`, `1`, or `2`
- **THEN** `task-service` atomically appends the freelancer to `rejected_worker_ids`, increments `reassignment_count`, clears `assigned_worker_id`, sets `status` to `"open"`, and writes a `task.offer.rejected` event to its outbox

#### Scenario: Rejection #4 transitions task to Failed

- **WHEN** the assigned freelancer rejects an offer on a task whose `reassignment_count` is already `3`
- **THEN** `task-service` keeps `reassignment_count` at `3`, sets `status` to `"failed"`, clears `assigned_worker_id`, writes a `task.failed` outbox event with reason `"max_reassignments_exceeded"`, and does NOT emit `task.offer.rejected`

### Requirement: Terminal State and Monotonic Ordering Guards

`task-service` SHALL consume `match.found` and `match.failed` with deduplication and monotonic attempt guards so late or replayed events never overwrite `"failed"` tasks or newer reassignment attempts.

#### Scenario: Late match.found ignored after task failed

- **WHEN** a delayed or replayed `match.found` event arrives for a task already in `"failed"` status
- **THEN** `task-service` MUST ignore the event and preserve `"failed"` status

#### Scenario: Dead-end match.failed transitions task to Failed

- **WHEN** `match.failed` arrives matching the task's current `reassignment_count` while `status` is `"open"`
- **THEN** `task-service` atomically sets `status` to `"failed"` and writes a `task.failed` event to its outbox
