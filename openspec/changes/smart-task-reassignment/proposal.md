# Proposal: Smart Task Reassignment

## Why
Currently, when a freelancer receives a task offer, there is no `RejectOffer` flow, no automated re-matching, no geo-distance tie-breaker when ratings are equal, no client notification on reassignment, and no recursion limit (max 3 reassignments) leading to a terminal `failed` status.

## What Changes
- **Proto & Gateway (`api-gateway`, `task-service`)**: Add `RejectOffer` RPC to `GatewayService` and `TaskService`.
- **Task State & Recursion Limit (`task-service`)**: Track `rejected_worker_ids` and `reassignment_count`. On `RejectOffer`, if `reassignment_count < 3`, increment `reassignment_count` and emit `offer.rejected` via outbox; if `reassignment_count >= 3`, transition task to `failed` and emit `task.failed`.
- **Geo Tie-Breaker & Re-Matching (`matching-service`)**: Subscribe to `offer.rejected`, exclude `rejected_worker_ids`, fetch distances via `geo-service.GetDistancesBatch`, sort candidates by `rating` DESC then `distance_km` ASC, and emit `match.found` (or `matching.failed` if no eligible candidates remain).
- **Client Notification (`notification-service`)**: Subscribe to `offer.rejected` and `task.failed` to notify the client of reassignment or terminal failure, in addition to sending the new offer on `match.found`.
