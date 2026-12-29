# Spec: Smart Task Reassignment

## ADDED Requirements

### Requirement: Offer Rejection & Reassignment Trigger
The system MUST allow an assigned freelancer to reject a task offer via `RejectOffer` and automatically trigger re-matching when `reassignment_count < 3`.

#### Scenario: Freelancer rejects offer within recursion limit
- **WHEN** `RejectOffer` is called for an assigned task with `reassignment_count < 3`
- **THEN** `task-service` increments `reassignment_count`, records `worker_id` in `rejected_worker_ids`, and publishes `offer.rejected`.

### Requirement: Recursion Limit & Terminal Failure
The system MUST enforce a maximum of 3 reassignments and transition the task to `failed` when exceeded.

#### Scenario: Fourth rejection exceeds recursion limit
- **WHEN** `RejectOffer` is called for a task with `reassignment_count == 3`
- **THEN** `task-service` sets `status = "failed"` and publishes `task.failed` without triggering re-matching.

### Requirement: Distance Tie-Breaker Ranking
`matching-service` MUST rank eligible (non-rejected) candidates by `average_rating` descending and use physical distance (`distance_km` ascending from `geo-service.GetDistancesBatch`) as a tie-breaker.

#### Scenario: Identical ratings broken by distance
- **WHEN** two candidates have identical `average_rating`
- **THEN** the candidate with smaller `distance_km` to the task city is ranked first.

### Requirement: Client Notification
`notification-service` MUST notify the client when a task is reassigned (`offer.rejected`) and when a task fails (`task.failed`).

#### Scenario: Client notified on reassignment
- **WHEN** `offer.rejected` is received by `notification-service`
- **THEN** a notification is sent to `client_id` informing them of the reassignment.
