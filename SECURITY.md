# Security & Trust Boundaries

## Service-to-Service & Gateway Boundaries
- **Public Entry Point (`api-gateway`)**: External clients and freelancers interact only through `api-gateway` (`GatewayService`). Internal services (`task-service`, `matching-service`, `geo-service`, `notification-service`) are not exposed directly.
- **Caller Identity**: `RejectOffer` validates that `worker_id` is non-empty and matches the currently assigned worker (or active offer) before mutating task state.
- **State Ownership**: Only `task-service` mutates `Task` status (`open`, `assigned`, `failed`) and `reassignment_count`. Terminal state `failed` cannot be overwritten by late or replayed events.
- **Event Deduplication**: Consumers (`matching-service`, `notification-service`) deduplicate NATS events by `(task_id, reassignment_count)` to prevent duplicate offers or notifications.
