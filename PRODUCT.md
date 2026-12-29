# PRODUCT.md — Smart Task Reassignment

## Summary
When a freelancer rejects a task offer, the system automatically identifies the next best freelancer and triggers a new offer. A maximum of 3 reassignments is allowed; if all fail, the task status is updated to `failed`. The client receives a notification on every reassignment.

## Scope
- **task-service**: owns `Task` state machine (`open → assigned → failed`), `ReassignmentCount`, and the `task.reassignment_requested.v1` event.
- **matching-service**: consumes `task.reassignment_requested.v1`, ranks candidates by rating (desc) then physical distance (asc) as tie-breaker, emits `match.found` with the next-best worker.
- **notification-service**: consumes `match.found` (existing) and deduplicates by `match_id`; sends offer to worker and a `task.reassigned` notification to the client.
- **geo-service**: provides `GetDistance(city_from, city_to)` used by matching for the tie-breaker.

## Out of scope
- UI changes, persistence migrations, auth changes.

## Invariants
- Reassignment recursion limit: exactly 3 attempts (inclusive). The 4th rejection transitions task to `failed`.
- Distance tie-breaker applies only when ratings are exactly equal (`rating_i == rating_j`).
- Client notification is mandatory on every reassignment (deduplicated by `match_id`).
- No cross-service DB writes; all inter-service communication is via NATS events or gRPC.

## Edge cases (bindings)
- EC-001: rejection when `ReassignmentCount == 3` → task becomes `failed`, no new match event.
- EC-002: multiple candidates with identical rating → nearest by Haversine distance wins.
- EC-003: geo-service returns error → fallback: keep original rating-only order (no distance tie-break).
- EC-004: duplicate `task.reassignment_requested.v1` (same `task_id`) → dedup by `match_id` idempotency in matching repo.
- EC-005: no candidates returned → task becomes `failed` immediately.
- EC-006: NATS unavailable → outbox retains events; no lost notifications.

## Acceptance
- `go build ./...` exit 0
- `go test ./...` exit 0 (new tests for EC-001..EC-006)
- `npm run validate:arch` exit 0
- `npm run openspec:validate` exit 0
- `npm run validate:state` exit 0
