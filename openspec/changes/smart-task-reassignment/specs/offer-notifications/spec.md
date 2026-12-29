# Spec Delta

## Purpose

Delivers task offers to freelancers and keeps clients informed about reassignments and terminal task failure through idempotent event-driven notifications.

## ADDED Requirements

### Requirement: Offer delivered to selected freelancer
Each time a match is found or a reassignment selects a new worker, the system SHALL deliver an offer notification to that worker containing the task identifier, worker identifier, and unique offer identifier.

#### Scenario: New offer after reassignment
- **WHEN** matching-service selects a new worker during reassignment
- **THEN** notification-service delivers an offer to the new worker with a new offer identifier distinct from the previous offer

#### Scenario: Duplicate match event does not duplicate offer
- **WHEN** the same `match.found` event is delivered more than once with the same offer identifier
- **THEN** only one offer notification is delivered

### Requirement: Client notified on reassignment
The client who owns a task SHALL receive a notification whenever the task is reassigned to a new freelancer.

#### Scenario: Reassignment notification sent
- **WHEN** task-service completes a reassignment and emits `task.reassigned`
- **THEN** notification-service sends a client notification identifying the task and the new assigned worker

#### Scenario: Duplicate reassignment event ignored
- **WHEN** the same `task.reassigned` event identifier is delivered more than once
- **THEN** the client receives only one notification

### Requirement: Client notified on terminal failure
The client SHALL receive a failure notification when the task reaches terminal status `failed`.

#### Scenario: Task failure notification sent
- **WHEN** task-service marks a task `failed` and emits `task.failed`
- **THEN** notification-service sends a client notification stating the task failed and including the reason

#### Scenario: Duplicate failure event ignored
- **WHEN** the same `task.failed` event identifier is delivered more than once
- **THEN** the client receives only one failure notification
