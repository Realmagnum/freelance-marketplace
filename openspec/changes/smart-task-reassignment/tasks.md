# Tasks — Smart Task Reassignment

- [x] Add `RejectTaskOffer` RPC to proto/task/v1/task.proto; run `buf generate`
- [x] Implement task-service `RejectTaskOffer` (usecase + repo + handler) with terminal guard and outbox event
- [x] Add `task.reassignment_requested.v1` subscriber in matching-service
- [x] Implement `RankCandidates` with distance tie-break (geo gateway) in matching-service
- [x] Add `distance_km` to matching proto `MatchCandidate`; regenerate
- [x] Write Go tests for EC-001..EC-006
- [x] `go build ./...` exit 0
- [x] `go test ./...` exit 0
- [x] `npm run validate:arch` exit 0
- [x] `npm run openspec:validate` exit 0
- [x] `npm run validate:state` exit 0
