# Change: smart-task-reassignment

## Why

Today, when a freelancer declines a task offer in `freelance-marketplace`, there is no offer rejection endpoint, `task-service` does not track `match.found` assignments or rejections, and tasks stall indefinitely without automated re-matching. Implementing **Smart Task Reassignment** ensures rejected offers automatically flow to the next best eligible freelancer (breaking identical rating ties by physical distance), keeps clients informed of reassignments and failures, and enforces a strict 3-reassignment recursion cap before transitioning exhausted tasks to `failed`.

## What Changes

- **`offer-rejection`**: Expose authenticated `POST /api/v1/tasks/{task_id}/reject` (HTTP) and `RejectOffer` (gRPC on `api-gateway` & `task-service`), plus `GET /health` on `api-gateway`, thread `reassignment_count` & `rejected_worker_ids`, subscribe `task-service` to `match.found` and `match.failed`, enforce worker ownership, terminal-state guards, and the strict maximum of 3 reassignments (4th rejection transitions task to `failed` and emits `task.failed` via outbox).
- **`smart-rematching`**: Subscribe `matching-service` to `task.offer.rejected` with per-attempt deduplication (`task_id:attempt`), exclude all `rejected_worker_ids`, reuse cached immutable `SkillAnalyzer` requirements from attempt #0 across retries, emit `match.found` (carrying `attempt`, `is_reassignment`, `previous_worker_id`, `client_id`) or `match.failed` (on zero eligible candidates) via outbox, and preserve retryable `pending` state on transient downstream RPC failures.
- **`geo-distance-tiebreaking`**: Thread `city_id` and `city_name` from `worker-facade` into `matching-service`, wire `GeoService` client (`GEO_SERVICE_ADDR`), break identical candidate ratings via a single `GeoService.GetDistancesBatch` call (no N+1 `GetDistance` loop), normalize canonical city IDs and display-name aliases in `geo-service` & `task-service` seeds, and assign safe worst-case fallback (`distance_known = false`, never `0 km`) on missing or unresolvable cities.
- **`stakeholder-notifications`**: Extend `notification-service` to send both a worker offer and a client `task_reassigned` notification on reassignment `match.found` events (`attempt > 0` / `is_reassignment = true`), subscribe to `task.failed` to send client `task_failed` notifications, record notifications in `MemoryNotificationRepository`, and use retryable atomic deduplication (`TryBegin` / `Commit` / `Release`).

## Non-Goals

- Building a Web/SPA frontend or desktop UI (`surface: "api-only"`).
- Migrating in-memory stores to PostgreSQL or changing NATS deployment topology.
- Modifying closed worker-domain services (`worker-profile`, `portfolio-service`, `verification-service`), `worker-facade`, `review-service`, `skill-analyzer`, or `config-service`.
- Implementing offer-acceptance workflows or manual client freelancer selection.

## Impact

- Affected specs: `offer-rejection`, `smart-rematching`, `geo-distance-tiebreaking`, `stakeholder-notifications`
- Affected services: `api-gateway`, `task-service`, `matching-service`, `geo-service`, `notification-service`
- Unchanged sync neighbors: `skill-analyzer`, `worker-facade`, `review-service`
- Security / Threat impact (`SECURITY.md`):
  - `POST /api/v1/tasks/{task_id}/reject` enforces `Authorization: Bearer <jwt>` (`sub` claim) and returns `401` when unauthenticated and `403` when body `worker_id` conflicts with `sub` or caller is not the task's `assigned_worker_id`.
  - Recursion cap (`max = 3`) enforced in `task-service` and defended in depth in `matching-service` prevents infinite event amplification loops.
  - Closed-service `NetworkPolicy` respected: `matching-service` obtains worker `city_id` exclusively through `worker-facade`.
