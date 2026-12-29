# Tasks: Smart Task Reassignment

- [ ] 1. Update `proto/task/v1/task.proto` and `proto/api-gateway/v1/gateway.proto` with `RejectOffer` RPC and run `buf generate`.
- [ ] 2. Implement `RejectOffer`, `rejected_worker_ids`, `reassignment_count` limit (max 3), and `task.failed` / `offer.rejected` outbox events in `services/task-service`.
- [ ] 3. Implement `geo-service` batch distance gateway, distance tie-breaker ranking, `offer.rejected` subscriber, and `matching.failed` event in `services/matching-service`.
- [ ] 4. Implement `offer.rejected` and `task.failed` client notification handlers with deduplication in `services/notification-service`.
- [ ] 5. Wire `RejectOffer` in `services/api-gateway`.
- [ ] 6. Write unit tests covering `EC-1` through `EC-5` and run `go build ./...`, `go test ./...`, `npm run validate:arch`, `npm run openspec:validate`, `npm run validate:state`.
