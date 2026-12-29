# Design: Smart Task Reassignment

## 11-Dimension Clarify Gate
1. **Public entry point**: `api-gateway.GatewayService/RejectOffer` -> `task-service.TaskService/RejectOffer`.
2. **State owner**: `task-service` owns `Task` (`status`, `assigned_worker_id`, `reassignment_count`, `rejected_worker_ids`).
3. **Trusted identity source**: `RejectOfferRequest.worker_id` validated against `task.AssignedWorkerID`.
4. **Event ordering & terminal guards**: `failed` is terminal; late/replayed events cannot overwrite `failed`.
5. **Delivery & deduplication**: NATS consumers deduplicate by `(task_id, reassignment_count)` with `on_duplicate: skip`.
6. **Numeric limits**: `reassignment_count < 3` before increment (allows 3 reassignments: 1, 2, 3; 4th rejection marks `failed`).
7. **Join keys & fallback**: `city` string for `geo-service.GetDistancesBatch`; on geo lookup error, fallback distance is `math.MaxFloat64` (never `0`).
8. **Terminal branches**: (a) `reassignment_count >= 3` -> `task.failed`; (b) 0 eligible candidates in `matching-service` -> `matching.failed` -> `task.failed`.
9. **Atomic write path**: Outbox pattern in `task-service` and `matching-service`.
10. **RPC fan-out**: `geo-service.GetDistancesBatch` used for all candidates in one RPC.
11. **Cached immutable inputs**: `matching-service` caches `skill-analyzer` requirements per `task_id` across reassignments.

## Workflow Diagram

```mermaid
sequenceDiagram
    participant F as Freelancer
    participant GW as api-gateway
    participant TS as task-service
    participant MS as matching-service
    participant GS as geo-service
    participant NS as notification-service
    participant C as Client

    F->>GW: RejectOffer(task_id, worker_id, reason)
    GW->>TS: RejectOffer(task_id, worker_id, reason)
    alt reassignment_count < 3
        TS->>TS: Increment reassignment_count, add worker_id to rejected_worker_ids
        TS-->>MS: NATS offer.rejected(task_id, reassignment_count, rejected_worker_ids, city, client_id)
        TS-->>NS: NATS offer.rejected(task_id, client_id, reassignment_count)
        NS->>C: SendNotification("Task reassignment in progress")
        MS->>GS: GetDistancesBatch(task.city, candidate.cities)
        MS->>MS: Filter rejected_worker_ids, sort by rating DESC, distance ASC
        alt eligible candidate found
            MS-->>NS: NATS match.found(task_id, best_worker_id, reassignment_count)
            MS-->>TS: NATS match.found(task_id, best_worker_id)
            NS->>F: SendOffer(best_worker_id, task_id)
        else no eligible candidates
            MS-->>TS: NATS matching.failed(task_id)
            TS->>TS: Set status = "failed"
            TS-->>NS: NATS task.failed(task_id, client_id)
            NS->>C: SendNotification("Task failed: no available freelancers")
        end
    else reassignment_count >= 3
        TS->>TS: Set status = "failed"
        TS-->>NS: NATS task.failed(task_id, client_id)
        NS->>C: SendNotification("Task failed after 3 reassignments")
    end
```

## Edge Cases (`edge_cases[]`)
- `EC-1`: Tie-breaker sorts identical-rating candidates by `distance_km` ascending (`services/matching-service/usecase/matching_test.go`).
- `EC-2`: Geo-service error falls back to `math.MaxFloat64` without failing matching (`services/matching-service/usecase/matching_test.go`).
- `EC-3`: Previously rejected workers are excluded from re-matching (`services/matching-service/usecase/matching_test.go`).
- `EC-4`: `RejectOffer` increments `reassignment_count` up to 3 and emits `offer.rejected`; 4th rejection sets status to `failed` (`services/task-service/usecase/task_test.go`).
- `EC-5`: `notification-service` sends client notification on `offer.rejected` and `task.failed` with deduplication (`services/notification-service/usecase/notification_test.go`).
