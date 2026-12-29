# Architecture — Freelance Marketplace (Go microservices)

## Topology

12 Go microservices in one module, gRPC between services, NATS for async domain events, HTTP entry via `api-gateway`. Storage is in-memory per service (logical DB-per-service in `service-map.yaml`).

## Smart Task Reassignment — bounded contexts

| Service | Owns | Changes for this feature |
|---------|------|--------------------------|
| `task-service` | Task aggregate: status, assigned_worker_id, reassignment_count | New `AssignWorker`, `ReassignTask`, `FailTask` RPCs; domain transitions with max 3 reassignments; outbox events `task.reassigned`, `task.failed` |
| `matching-service` | MatchResult: cached ranked candidates, current offer, rejected workers | Consumes `offer.rejected`; `RejectOffer` RPC publishes rejection event via outbox; distance tie-break via `geo-service` batch RPC; re-offers next candidate or triggers failure |
| `notification-service` | Notification records, dedup store | Consumes `match.found` (offer), `task.reassigned` (client notification), `task.failed` (client failure notification) with dedup keys |
| `geo-service` | City/region coordinates, Haversine distance | New `ResolveCity` RPC for canonical city id resolution from task city name; existing `GetDistancesBatch` used for tie-break |
| `worker-facade` | Aggregated worker view | `SearchBySkills` already returns `city_id`; matching-service now carries it into `WorkerInfo` |
| `api-gateway` | HTTP/gRPC edge | New `POST /api/v1/offers/reject` and `GatewayService.RejectOffer` forwarding to matching-service |

## Event contracts

| Subject | Publisher | Consumers | Dedup key |
|---------|-----------|-----------|-----------|
| `task.created` | task-service (outbox) | matching-service | `task_id` |
| `offer.rejected` | matching-service (outbox) | matching-service | `event_id` |
| `match.found` | matching-service (outbox) | notification-service | `offer_id` (fallback `match_id`, `task_id`) |
| `task.reassigned` | task-service (outbox) | notification-service | `event_id` |
| `task.failed` | task-service (outbox) | notification-service | `event_id` |

## Reassignment workflow

See `docs/workflows/smart-task-reassignment.mmd` and the sequence diagram in `openspec/changes/smart-task-reassignment/design.md`.

1. Worker calls `POST /api/v1/offers/reject` -> api-gateway -> matching-service `RejectOffer`.
2. matching-service writes `offer.rejected` to its outbox; outbox publisher broadcasts to NATS.
3. matching-service consumes `offer.rejected` (dedup `event_id`), verifies worker is the current offer holder, and applies terminal guard.
4. If `reassignment_count >= 3` or no remaining non-rejected candidate: calls `task-service.FailTask` -> task status `failed` + `task.failed` event; marks match failed.
5. Otherwise picks next best candidate from cached ranked list (rating desc, distance asc for equal ratings, worker_id asc), calls `task-service.ReassignTask` (increments count, persists assigned worker, emits `task.reassigned`), updates match state atomically with new `match.found` outbox event (unique `offer_id`).
6. notification-service consumes `match.found` (offer to new freelancer), `task.reassigned` (client notification), `task.failed` (client terminal notification), each deduplicated.

## Ranking

Initial match caches candidates with average rating, then resolves task city id via `geo-service.ResolveCity` and requests all worker-to-task distances in one `GetDistancesBatch` RPC (no per-worker sync loop). Sorting: rating descending; for equal ratings distance ascending; unresolved distance is `+Inf`; final tie-break worker_id ascending. The ranked list is immutable and reused across reassignments without repeated upstream RPCs.
