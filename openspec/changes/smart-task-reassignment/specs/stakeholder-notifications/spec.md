# Capability: stakeholder-notifications

## ADDED Requirements

### Requirement: Client Notification on Task Reassignment

When `notification-service` consumes a `match.found` event representing a reassignment (`is_reassignment = true` / `attempt > 0`), it SHALL deliver an offer to the newly selected freelancer AND deliver a `task_reassigned` notification to the task's client (`client_id`).

#### Scenario: Reassignment notifies both new freelancer and client

- **WHEN** `match.found` arrives with `task_id = "task-1"`, `client_id = "client-1"`, `worker_id = "w1"`, `previous_worker_id = "w3"`, `attempt = 1`, `is_reassignment = true`
- **THEN** `notification-service` delivers an offer notification to `w1` and a `task_reassigned` notification to `client-1`

#### Scenario: Initial match sends only freelancer offer

- **WHEN** `match.found` arrives with `attempt = 0` and `is_reassignment = false`
- **THEN** `notification-service` delivers an offer notification to the matched freelancer and does NOT send a `task_reassigned` notification to the client

### Requirement: Client Notification on Terminal Task Failure

`notification-service` SHALL subscribe to `task.failed` and deliver a `task_failed` notification to the task's `client_id` explaining the failure reason and reassignment count.

#### Scenario: Client notified when task fails after 3 reassignments or candidate exhaustion

- **WHEN** `task.failed` arrives with `task_id = "task-1"`, `client_id = "client-1"`, `reason = "max_reassignments_exceeded"`, `reassignment_count = 3`
- **THEN** `notification-service` delivers a `task_failed` notification to `client-1`

### Requirement: Atomic Retryable Consumer Deduplication

`notification-service` SHALL deduplicate `match.found` by `match.found:<match_id>` (fallback `task_id:attempt`) and `task.failed` by `task.failed:<task_id>`, releasing the in-progress lock if delivery encounters a transient error so redelivery succeeds.

#### Scenario: Duplicate event ignored and transient error retried

- **WHEN** delivery fails transiently on first receipt of `match.found` and succeeds on retry, followed by a third duplicate replay
- **THEN** the retry delivers the notifications once and the third duplicate replay is ignored
