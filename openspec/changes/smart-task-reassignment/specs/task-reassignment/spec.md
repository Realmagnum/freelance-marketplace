# Spec Delta

## Purpose

Automates re-matching of a task when its current offer is rejected, ranks candidates deterministically with physical distance as a rating tie-breaker, and stops after a bounded number of reassignments by marking the task failed.

## ADDED Requirements

### Requirement: Rejection starts re-matching
When the current offer holder rejects an offer, the system SHALL emit a rejection event and start an automated re-matching flow for that task.

#### Scenario: Current worker rejection triggers next offer
- **WHEN** the currently offered worker calls `POST /api/v1/offers/reject` with a valid `task_id` and `worker_id`
- **THEN** the rejection is accepted (`202`) and the task is offered to the next eligible candidate without manual intervention

#### Scenario: Rejection request validation
- **WHEN** a rejection request omits `task_id` or `worker_id` or contains malformed JSON
- **THEN** the API responds with `400` and no rejection event is emitted

### Requirement: Deterministic distance tie-break ranking
Candidates SHALL be ordered by average rating descending; when two candidates have equal average ratings, the candidate physically closer to the task city SHALL rank first. If distance is equal or unavailable, ordering SHALL fall back to worker identifier ascending.

#### Scenario: Equal rating prefers closer worker
- **WHEN** two eligible candidates have the same average rating and one is closer to the task city
- **THEN** the closer candidate is selected first

#### Scenario: Different rating beats distance
- **WHEN** one candidate has a higher average rating than another even though the lower-rated candidate is closer
- **THEN** the higher-rated candidate is selected first

#### Scenario: Unknown distance ranks last among equals
- **WHEN** two equally rated candidates are compared and one has no resolvable city distance
- **THEN** the candidate with a known distance ranks first and unresolved distance is never treated as zero

### Requirement: Rejected worker is excluded
A worker who rejects an offer SHALL NOT be offered the same task again.

#### Scenario: Re-offer skips rejecting worker
- **WHEN** a rejection event is processed for a task
- **THEN** the rejecting worker is removed from the eligible candidate set before the next candidate is selected

### Requirement: Bounded reassignments and terminal failure
The system SHALL allow at most 3 reassignments per task. When the reassignment limit is reached or no eligible candidate remains, the task SHALL transition to terminal status `failed` and no further offers SHALL be made.

#### Scenario: Limit reached on subsequent rejection
- **WHEN** a task already has 3 reassignments and the current offer is rejected
- **THEN** the task status becomes `failed` and no new match offer is emitted

#### Scenario: No remaining candidate
- **WHEN** a rejection is processed and the candidate list has no eligible worker remaining
- **THEN** the task status becomes `failed` and no further offer is emitted

#### Scenario: Failed task stays terminal
- **WHEN** a late or duplicate rejection event arrives for a task that is already `failed`
- **THEN** the event is ignored and the task status remains `failed`

### Requirement: Reassignment state transition
Each successful reassignment SHALL increment the task's reassignment count, replace the assigned worker with the selected next candidate, and preserve the task as assigned to that candidate.

#### Scenario: Reassignment updates task state
- **WHEN** a next candidate is selected after a valid rejection
- **THEN** the task's `reassignment_count` increases by one, `assigned_worker_id` becomes the next candidate, and the task status remains `assigned`

### Requirement: Idempotent rejection processing
Duplicate or stale rejection events SHALL NOT produce duplicate reassignments or duplicate offers.

#### Scenario: Duplicate rejection event ignored
- **WHEN** the same rejection event identifier is processed more than once
- **THEN** only the first processing produces a state change and subsequent deliveries are ignored

#### Scenario: Rejection from non-current worker ignored
- **WHEN** a rejection arrives with a `worker_id` that is not the current offer holder for the task
- **THEN** the rejection is ignored and no reassignment or failure occurs
