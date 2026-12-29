# SECURITY.md — Smart Task Reassignment

## Trusted identity
- All gRPC calls are intra-cluster; no new public HTTP routes are added (api-gateway unchanged).
- NATS events are trusted at the service boundary; dedup keys (`match_id`, `task_id`) are enforced by consumers.

## State ownership
- `task-service` is the system-of-record for `Task` status and `ReassignmentCount`. No other service mutates task state.
- `matching-service` owns `MatchResult` lifecycle; `notification-service` owns notification dedup.

## Data handling
- No secrets or tokens are introduced. `.env` and `.ssh/` remain out of Git.
- Geo coordinates are treated as non-sensitive operational data.

## Failure modes
- If geo-service is unavailable, matching degrades to rating-only ordering (no distance tie-break) — no retry loops.
- If NATS is unavailable, outbox events persist in-memory; services start without NATS (existing behaviour).

## Audit
- Every reassignment emits exactly one `task.reassignment_requested.v1` (outbox) and one `match.found` (outbox).
- Client notification is emitted per `match.found` with dedup by `match_id`.
