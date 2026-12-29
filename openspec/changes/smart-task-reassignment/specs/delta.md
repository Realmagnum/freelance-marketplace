# Delta specs — Smart Task Reassignment

## task-service
- New RPC `RejectTaskOffer` (proto/task/v1/task.proto).
- New usecase method `RejectTaskOffer(taskID, workerID string) (reassigned bool, err error)`.
- Repo: `IncrementReassignmentCount(taskID string) (int32, error)` and `SetStatusFailed(taskID string) error`.
- Outbox: publish `task.reassignment_requested.v1` with payload `{task_id, description, city, reassignment_count}` only when `reassigned == true`.

## matching-service
- New subscriber `task.reassignment_requested.v1` → `MatchingUseCase.ProcessTaskReassignment(taskID, description, city)`.
- `ProcessTaskReassignment` reuses `CreatePendingIfAbsent` + ranking with distance tie-break.
- `RankCandidates(workers []domain.WorkerInfo, taskCity string) ([]domain.MatchCandidate, error)` — injectable `DistanceProvider`.
- `MatchCandidate.DistanceKm float64` added (proto field `distance_km`).

## notification-service
- No code change. Existing `HandleMatchFound` dedups by `match_id` and sends offer; client notification is emitted there (title "Task reassigned").

## geo-service
- No code change. `GetDistance` is already gRPC.

## Tests
- `services/task-service/usecase/task_reject_test.go`: EC-001, EC-004, EC-005, terminal guard.
- `services/matching-service/usecase/matching_rank_test.go`: EC-002, EC-003.
- `services/matching-service/usecase/matching_reassign_test.go`: EC-004, EC-005.
