# Requirements — Smart Task Reassignment

## 1. Feature Summary

When a freelancer rejects an active task offer, the marketplace automatically identifies the next best eligible freelancer and sends a new offer, using physical distance as a tie-breaker when ratings are identical, notifying the client of reassignments (and failures), and limiting reassignments to a maximum of 3 before marking the task `failed`.

## 2. Functional Requirements

1. **Offer Rejection Entry Point:**
   - Freelancers reject an assigned offer via `POST /api/v1/tasks/{task_id}/reject` (HTTP on `api-gateway`, authenticated with Bearer JWT `sub`) or `GatewayService.RejectOffer` / `TaskService.RejectOffer` (gRPC).
   - Only the currently assigned freelancer (`task.AssignedWorkerID == worker_id`) can reject an active offer (`status == "assigned"`).
2. **Automated Re-Matching Trigger:**
   - When `task.ReassignmentCount < 3`, `task-service` atomically records the rejecting freelancer in `rejected_worker_ids`, increments `reassignment_count`, resets `assigned_worker_id` and `status = "open"`, and enqueues `task.offer.rejected` in its outbox.
   - `matching-service` consumes `task.offer.rejected`, excludes all `rejected_worker_ids`, reuses cached `SkillAnalyzer` requirements from attempt #0 (falling back to live analysis on cache miss), and re-runs ranking.
3. **Rating + Geo Distance Tie-Breaker Ranking:**
   - Primary sort: `average_rating` descending (via `review-service`).
   - Tie-breaker (identical ratings within `1e-9`): physical Haversine distance (`km`) ascending between task city and freelancer city, resolved via a single batch RPC (`GeoService.GetDistancesBatch`) for unique `(task_city, worker_city)` pairs across tied groups.
   - Missing/unresolvable city fallback: `distance_known = false` (sorts strictly after any known distance, NEVER defaulting to `0 km`); final deterministic tie-breaker: `worker_id` ascending.
4. **Stakeholder Communication:**
   - On successful reassignment (`match.found` with `is_reassignment == true` / `attempt > 0`), `notification-service` sends an offer to the new freelancer AND sends a `task_reassigned` notification to the task's `client_id`.
   - On terminal task failure (`task.failed`), `notification-service` sends a `task_failed` notification to `client_id`.
5. **Recursion Limit (`max = 3`) & Terminal Failure Branches:**
   - Maximum **3** reassignments (`reassignment_count` in `{1, 2, 3}` after initial assignment `0`).
   - On the 4th rejection (`reassignment_count == 3`), `task-service` transitions `status` to `"failed"` (`TaskStatusFailed`), keeps `reassignment_count = 3`, and emits `task.failed` via outbox (no `task.offer.rejected` emitted).
   - If `matching-service` finds 0 eligible candidates on attempt #0 OR on reassignment #1..#3, it marks the attempt `"failed"` and emits `match.failed` via outbox; `task-service` transitions the task to `"failed"` and emits `task.failed` via outbox.
6. **Workflow Visualization:**
   - Mermaid sequence diagram and state diagram documenting sync vs async flows, batch RPCs, cached snapshots, and every terminal branch (embedded in `openspec/changes/smart-task-reassignment/design.md` and `docs/architecture.md`).

## 3. Autonomous Gate Decisions (Brownfield)

Recorded in `.project/board.md` and `.project/state.json` (no interactive operator):
- `requirements = true`: All 11 Clarify Gate dimensions closed against existing repo contracts and seed data.
- `techStack = true`: Preserve existing Go + gRPC/Protobuf (`buf`) + NATS + Clean Architecture stack (`profile: brownfield / microservices / api-only / go-grpc-nats`).
- `batchApprovals = true`: In-process verification (`deployTarget: null`, `baseUrl: null`), NATS broker already configured in `deploy/k8s/nats.yaml`, no external cloud deploy required.
