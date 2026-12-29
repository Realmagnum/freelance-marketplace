# PRODUCT.md

## Product

Freelance Marketplace — Go microservices platform for task creation, freelancer matching, offer delivery, and notifications.

## Problem

When a freelancer rejects an offer, the task currently stays assigned to the rejecting freelancer with no next offer. Clients are not informed and tasks can become stuck.

## Feature: Smart Task Reassignment

### Invariants

1. **Rejection triggers re-matching.** A rejection of the current offer for a task MUST start an automated re-matching flow through the `offer.rejected` domain event.
2. **Ranking is deterministic.** Candidates are ranked by average rating descending. When ratings are equal, physical distance between freelancer city and task location ascending is the tie-breaker. Exact ties fall back to worker_id ascending.
3. **Bounded recursion.** At most 3 reassignments are allowed per task. Once the 3rd reassignment is also rejected, or no next candidate exists, the task MUST transition to terminal status `failed` (the task-service status value; rendered as "Failed" in user-facing text).
4. **Stakeholder communication.** The client MUST receive a notification for every completed reassignment (`task.reassigned`) and for terminal failure (`task.failed`). The newly selected freelancer receives the new offer (`match.found`).
5. **Rejected freelancers are excluded.** A worker who rejected an offer MUST NOT be offered the same task again.
6. **Idempotency.** Duplicate or stale rejection events and duplicate match/notification events MUST NOT create duplicate offers, duplicate reassignments, or duplicate client notifications.
7. **Data ownership.** `task-service` owns Task status, assigned worker, and reassignment counter. `matching-service` owns match/reassignment workflow state and candidate snapshots. `notification-service` owns delivery records and dedup state. `geo-service` owns city coordinates and distance calculation.

### Non-goals

- Real-time push channels, email/SMS transport, authentication provider integration.
- Changing the initial rating calculation in `review-service`.
- Re-matching after terminal `failed` status.

### Measurable targets

| Metric | Target |
|--------|--------|
| Rejection-to-new-offer API P95 | < 200 ms (in-process test measurement) |
| Recursion boundary | exactly 3 reassignments, failure on next rejection / no candidate |
| Duplicate side effects on replay | 0 |
