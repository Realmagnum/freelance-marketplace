package usecase

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/matching-service/repository"
)

type fakeAnalyzer struct {
	result domain.AnalysisResult
	err    error
}

func (f *fakeAnalyzer) AnalyzeText(context.Context, string) (domain.AnalysisResult, error) {
	return f.result, f.err
}

type fakeSearcher struct {
	workers []domain.WorkerInfo
}

func (f *fakeSearcher) SearchBySkills(context.Context, []string, int) ([]domain.WorkerInfo, error) {
	return f.workers, nil
}

type fakeRatings struct {
	ratings map[string]float64
}

func (f *fakeRatings) GetAverageRating(_ context.Context, workerID string) (float64, error) {
	r, ok := f.ratings[workerID]
	if !ok {
		return 0, fmt.Errorf("no rating for %s", workerID)
	}
	return r, nil
}

type fakeGeo struct {
	cityIDs    map[string]string
	distances  map[string]float64
	batchCalls int
	batches    [][]domain.CityPair
}

func (f *fakeGeo) ResolveCity(_ context.Context, name string) (string, error) {
	id, ok := f.cityIDs[name]
	if !ok {
		return "", fmt.Errorf("unknown city %q", name)
	}
	return id, nil
}

func (f *fakeGeo) GetDistancesBatch(_ context.Context, pairs []domain.CityPair) ([]float64, error) {
	f.batchCalls++
	f.batches = append(f.batches, append([]domain.CityPair(nil), pairs...))
	out := make([]float64, len(pairs))
	for i, p := range pairs {
		d, ok := f.distances[p.FromID+"|"+p.ToID]
		if !ok {
			out[i] = math.NaN()
			continue
		}
		out[i] = d
	}
	return out, nil
}

type fakeTasks struct {
	assignCalls   []string
	reassignCalls []string
	failCalls     []string
	failReasons   []string
}

func (f *fakeTasks) AssignWorker(_ context.Context, taskID, workerID string) error {
	f.assignCalls = append(f.assignCalls, taskID+"->"+workerID)
	return nil
}

func (f *fakeTasks) ReassignTask(_ context.Context, taskID, workerID string) error {
	f.reassignCalls = append(f.reassignCalls, taskID+"->"+workerID)
	return nil
}

func (f *fakeTasks) FailTask(_ context.Context, taskID, reason string) error {
	f.failCalls = append(f.failCalls, taskID)
	f.failReasons = append(f.failReasons, reason)
	return nil
}

func workersOf(ids ...string) []domain.WorkerInfo {
	workers := make([]domain.WorkerInfo, 0, len(ids))
	for _, id := range ids {
		workers = append(workers, domain.WorkerInfo{ID: id, Name: "Name " + id})
	}
	return workers
}

func ratingsOf(ids ...string) map[string]float64 {
	ratings := make(map[string]float64, len(ids))
	for i, id := range ids {
		ratings[id] = float64(len(ids) - i)
	}
	return ratings
}

func newTestUC(repo *repository.MemoryMatchRepository, workers []domain.WorkerInfo, ratings map[string]float64, geo GeoProvider, tasks TaskLifecycle) *MatchingUseCase {
	return NewMatchingUseCase(
		repo,
		&fakeAnalyzer{result: domain.AnalysisResult{Requirements: []string{"go"}}},
		&fakeSearcher{workers: workers},
		&fakeRatings{ratings: ratings},
		geo,
		tasks,
	)
}

func eventsBySubject(repo *repository.MemoryMatchRepository, subject string) []domain.OutboxEvent {
	var result []domain.OutboxEvent
	for _, e := range repo.PollEvents() {
		if e.Subject == subject {
			result = append(result, e)
		}
	}
	return result
}

func decodePayload(t *testing.T, payload []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(payload, &m); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	return m
}

func TestRankingHigherRatingThenCloserDistance(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	tasks := &fakeTasks{}
	workers := []domain.WorkerInfo{
		{ID: "w1", Name: "Alice", CityID: "c1"},
		{ID: "w2", Name: "Bob", CityID: "c2"},
		{ID: "w3", Name: "Cara", CityID: "c3"},
	}
	geo := &fakeGeo{
		cityIDs: map[string]string{"Moscow": "tc"},
		distances: map[string]float64{
			"c1|tc": 10,
			"c2|tc": 1,
			"c3|tc": 2,
		},
	}
	uc := newTestUC(repo, workers, map[string]float64{"w1": 4.9, "w2": 4.5, "w3": 4.9}, geo, tasks)

	uc.ProcessTaskCreated("task-1", "fix go app", "Moscow")

	result, err := repo.GetByTaskID("task-1")
	if err != nil {
		t.Fatalf("GetByTaskID: %v", err)
	}
	if got, want := []string{result.Candidates[0].WorkerID, result.Candidates[1].WorkerID, result.Candidates[2].WorkerID}, []string{"w3", "w1", "w2"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("candidate order = %v, want %v", got, want)
	}
	if result.CurrentWorkerID != "w3" || result.CurrentOfferID != "task-1:w3:0" {
		t.Fatalf("offer = worker %q offer %q", result.CurrentWorkerID, result.CurrentOfferID)
	}
	if geo.batchCalls != 1 {
		t.Fatalf("GetDistancesBatch calls = %d, want 1", geo.batchCalls)
	}
	if len(tasks.assignCalls) != 1 || tasks.assignCalls[0] != "task-1->w3" {
		t.Fatalf("assign calls = %v", tasks.assignCalls)
	}
	events := eventsBySubject(repo, natsSubjectMatchFound)
	if len(events) != 1 {
		t.Fatalf("match.found events = %d, want 1", len(events))
	}
	payload := decodePayload(t, events[0].Payload)
	if payload["task_id"] != "task-1" || payload["worker_id"] != "w3" || payload["worker_name"] != "Cara" ||
		payload["match_id"] != result.MatchID || payload["offer_id"] != "task-1:w3:0" ||
		payload["is_reassignment"] != false || payload["reassignment_count"] != float64(0) {
		t.Fatalf("unexpected match.found payload: %v", payload)
	}
}

func TestRankingEqualRatingEqualDistanceTieBreakWorkerID(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	workers := []domain.WorkerInfo{
		{ID: "w-b", Name: "B", CityID: "cb"},
		{ID: "w-a", Name: "A", CityID: "ca"},
	}
	geo := &fakeGeo{
		cityIDs:   map[string]string{"Moscow": "tc"},
		distances: map[string]float64{"cb|tc": 3, "ca|tc": 3},
	}
	uc := newTestUC(repo, workers, map[string]float64{"w-a": 5, "w-b": 5}, geo, &fakeTasks{})

	uc.ProcessTaskCreated("task-tie", "fix go app", "Moscow")

	result, _ := repo.GetByTaskID("task-tie")
	if result.Candidates[0].WorkerID != "w-a" {
		t.Fatalf("first candidate = %s, want w-a", result.Candidates[0].WorkerID)
	}
	for _, c := range result.Candidates {
		if c.DistanceKm != 3 {
			t.Fatalf("candidate %s distance = %v, want 3", c.WorkerID, c.DistanceKm)
		}
	}
}

func TestRankingUnresolvedDistanceNeverTreatedAsZero(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	workers := []domain.WorkerInfo{
		{ID: "a", Name: "NoCity"},
		{ID: "m", Name: "UnknownDistance", CityID: "cm"},
		{ID: "z", Name: "KnownDistance", CityID: "cz"},
	}
	geo := &fakeGeo{
		cityIDs:   map[string]string{"Moscow": "tc"},
		distances: map[string]float64{"cz|tc": 5},
	}
	uc := newTestUC(repo, workers, map[string]float64{"a": 4.8, "m": 4.8, "z": 4.8}, geo, &fakeTasks{})

	uc.ProcessTaskCreated("task-unknown", "fix go app", "Moscow")

	result, _ := repo.GetByTaskID("task-unknown")
	got := []string{result.Candidates[0].WorkerID, result.Candidates[1].WorkerID, result.Candidates[2].WorkerID}
	want := []string{"z", "a", "m"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("candidate order = %v, want %v", got, want)
	}
	if result.Candidates[0].DistanceKm != 5 {
		t.Fatalf("known candidate distance = %v, want 5", result.Candidates[0].DistanceKm)
	}
	for _, c := range result.Candidates[1:] {
		if !math.IsInf(c.DistanceKm, 1) {
			t.Fatalf("unresolved candidate %s distance = %v, want +Inf", c.WorkerID, c.DistanceKm)
		}
	}
	if len(geo.batches) != 1 || len(geo.batches[0]) != 2 {
		t.Fatalf("pairs sent = %v, want only candidates with resolved city", geo.batches)
	}
	for _, p := range geo.batches[0] {
		if p.FromID == "" {
			t.Fatalf("empty city pair sent: %v", p)
		}
	}
}

func TestRankingUnknownTaskCityKeepsAllDistancesUnknown(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	workers := []domain.WorkerInfo{
		{ID: "b", Name: "B", CityID: "cb"},
		{ID: "a", Name: "A", CityID: "ca"},
	}
	geo := &fakeGeo{cityIDs: map[string]string{}, distances: map[string]float64{}}
	uc := newTestUC(repo, workers, map[string]float64{"a": 5, "b": 5}, geo, &fakeTasks{})

	uc.ProcessTaskCreated("task-atlantis", "fix go app", "Atlantis")

	result, _ := repo.GetByTaskID("task-atlantis")
	if result.Candidates[0].WorkerID != "a" {
		t.Fatalf("first candidate = %s, want a (worker id tie-break)", result.Candidates[0].WorkerID)
	}
	if geo.batchCalls != 0 {
		t.Fatalf("GetDistancesBatch calls = %d, want 0", geo.batchCalls)
	}
	for _, c := range result.Candidates {
		if !math.IsInf(c.DistanceKm, 1) {
			t.Fatalf("candidate %s distance = %v, want +Inf", c.WorkerID, c.DistanceKm)
		}
	}
}

func TestRejectionSelectsNextUnusedCandidate(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	tasks := &fakeTasks{}
	uc := newTestUC(repo, workersOf("w1", "w2", "w3"), ratingsOf("w1", "w2", "w3"), nil, tasks)

	uc.ProcessTaskCreated("task-1", "fix go app", "")
	eventID, err := uc.RejectOffer("task-1", "w1", "busy")
	if err != nil {
		t.Fatalf("RejectOffer: %v", err)
	}
	if eventID != "offer.rejected:task-1:w1" {
		t.Fatalf("eventID = %q", eventID)
	}
	rejectEvents := eventsBySubject(repo, natsSubjectRejected)
	if len(rejectEvents) != 1 {
		t.Fatalf("offer.rejected outbox events = %d, want 1", len(rejectEvents))
	}
	rejectPayload := decodePayload(t, rejectEvents[0].Payload)
	if rejectPayload["event_id"] != eventID || rejectPayload["task_id"] != "task-1" || rejectPayload["worker_id"] != "w1" || rejectPayload["reason"] != "busy" {
		t.Fatalf("unexpected offer.rejected payload: %v", rejectPayload)
	}

	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: eventID, TaskID: "task-1", WorkerID: "w1", Reason: "busy"})

	result, _ := repo.GetByTaskID("task-1")
	if result.CurrentWorkerID != "w2" || result.CurrentOfferID != "task-1:w2:1" || result.ReassignmentCount != 1 {
		t.Fatalf("after rejection: worker=%q offer=%q count=%d", result.CurrentWorkerID, result.CurrentOfferID, result.ReassignmentCount)
	}
	if result.Status != domain.MatchStatusCompleted {
		t.Fatalf("status = %q, want completed", result.Status)
	}
	if !result.RejectedWorkers["w1"] || result.RejectedWorkers["w2"] {
		t.Fatalf("rejected workers = %v", result.RejectedWorkers)
	}
	if len(tasks.reassignCalls) != 1 || tasks.reassignCalls[0] != "task-1->w2" {
		t.Fatalf("reassign calls = %v", tasks.reassignCalls)
	}
	if len(tasks.failCalls) != 0 {
		t.Fatalf("unexpected fail calls: %v", tasks.failCalls)
	}
	events := eventsBySubject(repo, natsSubjectMatchFound)
	if len(events) != 2 {
		t.Fatalf("match.found events = %d, want 2", len(events))
	}
	second := decodePayload(t, events[1].Payload)
	if second["worker_id"] != "w2" || second["worker_name"] != "Name w2" || second["offer_id"] != "task-1:w2:1" ||
		second["is_reassignment"] != true || second["reassignment_count"] != float64(1) || second["task_id"] != "task-1" {
		t.Fatalf("unexpected reassignment payload: %v", second)
	}
	if !repo.IsEventProcessed(eventID) {
		t.Fatalf("event %s not marked processed", eventID)
	}
}

func TestRejectionAtMaxReassignmentsFailsTask(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	tasks := &fakeTasks{}
	uc := newTestUC(repo, workersOf("w1", "w2", "w3", "w4", "w5"), ratingsOf("w1", "w2", "w3", "w4", "w5"), nil, tasks)

	uc.ProcessTaskCreated("task-max", "fix go app", "")
	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: "e1", TaskID: "task-max", WorkerID: "w1"})
	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: "e2", TaskID: "task-max", WorkerID: "w2"})
	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: "e3", TaskID: "task-max", WorkerID: "w3"})

	result, _ := repo.GetByTaskID("task-max")
	if result.ReassignmentCount != 3 || result.CurrentWorkerID != "w4" {
		t.Fatalf("after 3 reassignments: count=%d worker=%q", result.ReassignmentCount, result.CurrentWorkerID)
	}

	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: "e4", TaskID: "task-max", WorkerID: "w4"})

	result, _ = repo.GetByTaskID("task-max")
	if result.Status != domain.MatchStatusFailed || !result.IsTerminal() {
		t.Fatalf("status = %q, want failed", result.Status)
	}
	if result.CurrentWorkerID != "" || result.CurrentOfferID != "" {
		t.Fatalf("terminal match still has offer worker=%q offer=%q", result.CurrentWorkerID, result.CurrentOfferID)
	}
	if len(tasks.failCalls) != 1 || tasks.failCalls[0] != "task-max" {
		t.Fatalf("fail calls = %v", tasks.failCalls)
	}
	if tasks.failReasons[0] != failureReasonLimit {
		t.Fatalf("fail reason = %q, want %q", tasks.failReasons[0], failureReasonLimit)
	}
	if len(tasks.reassignCalls) != 3 {
		t.Fatalf("reassign calls = %d, want 3", len(tasks.reassignCalls))
	}
	if events := eventsBySubject(repo, natsSubjectMatchFound); len(events) != 4 {
		t.Fatalf("match.found events = %d, want 4 (initial + 3 reassignments, none after fail)", len(events))
	}
}

func TestRejectionWithNoCandidatesLeftFailsTask(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	tasks := &fakeTasks{}
	uc := newTestUC(repo, workersOf("w1", "w2"), ratingsOf("w1", "w2"), nil, tasks)

	uc.ProcessTaskCreated("task-2", "fix go app", "")
	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: "e1", TaskID: "task-2", WorkerID: "w1"})

	result, _ := repo.GetByTaskID("task-2")
	if result.CurrentWorkerID != "w2" || result.ReassignmentCount != 1 {
		t.Fatalf("expected reassignment to w2, got worker=%q count=%d", result.CurrentWorkerID, result.ReassignmentCount)
	}

	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: "e2", TaskID: "task-2", WorkerID: "w2"})

	result, _ = repo.GetByTaskID("task-2")
	if result.Status != domain.MatchStatusFailed {
		t.Fatalf("status = %q, want failed", result.Status)
	}
	if len(tasks.failCalls) != 1 || tasks.failReasons[0] != failureReasonEmpty {
		t.Fatalf("fail calls=%v reasons=%v", tasks.failCalls, tasks.failReasons)
	}
	if len(tasks.reassignCalls) != 1 {
		t.Fatalf("reassign calls = %v, want only first reassignment", tasks.reassignCalls)
	}
	if events := eventsBySubject(repo, natsSubjectMatchFound); len(events) != 2 {
		t.Fatalf("match.found events = %d, want 2", len(events))
	}
}

func TestRejectionStaleWorkerIsIgnored(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	tasks := &fakeTasks{}
	uc := newTestUC(repo, workersOf("w1", "w2", "w3"), ratingsOf("w1", "w2", "w3"), nil, tasks)

	uc.ProcessTaskCreated("task-stale", "fix go app", "")
	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: "e1", TaskID: "task-stale", WorkerID: "w1"})
	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: "e1-retry-by-stale-worker", TaskID: "task-stale", WorkerID: "w1"})

	result, _ := repo.GetByTaskID("task-stale")
	if result.CurrentWorkerID != "w2" || result.ReassignmentCount != 1 {
		t.Fatalf("stale rejection advanced state: worker=%q count=%d", result.CurrentWorkerID, result.ReassignmentCount)
	}
	if len(tasks.reassignCalls) != 1 {
		t.Fatalf("reassign calls = %v, want 1", tasks.reassignCalls)
	}
	if len(tasks.failCalls) != 0 {
		t.Fatalf("unexpected fail calls: %v", tasks.failCalls)
	}
	if events := eventsBySubject(repo, natsSubjectMatchFound); len(events) != 2 {
		t.Fatalf("match.found events = %d, want 2", len(events))
	}
}

func TestRejectionAfterTerminalFailureIsIgnored(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	tasks := &fakeTasks{}
	uc := newTestUC(repo, workersOf("w1", "w2"), ratingsOf("w1", "w2"), nil, tasks)

	uc.ProcessTaskCreated("task-dead", "fix go app", "")
	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: "e1", TaskID: "task-dead", WorkerID: "w1"})
	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: "e2", TaskID: "task-dead", WorkerID: "w2"})
	uc.HandleOfferRejected(domain.OfferRejectedEvent{EventID: "e3-late", TaskID: "task-dead", WorkerID: "w2"})

	result, _ := repo.GetByTaskID("task-dead")
	if result.Status != domain.MatchStatusFailed {
		t.Fatalf("status = %q, want failed", result.Status)
	}
	if len(tasks.failCalls) != 1 {
		t.Fatalf("fail calls = %v, want 1", tasks.failCalls)
	}
	if len(tasks.reassignCalls) != 1 {
		t.Fatalf("reassign calls = %v, want 1", tasks.reassignCalls)
	}
	if events := eventsBySubject(repo, natsSubjectMatchFound); len(events) != 2 {
		t.Fatalf("match.found events = %d, want 2", len(events))
	}
}

func TestRejectOfferRequiresIDsAndEnqueuesEvent(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	uc := newTestUC(repo, nil, nil, nil, nil)

	if _, err := uc.RejectOffer("", "w1", "x"); err == nil {
		t.Fatalf("expected error for missing task_id")
	}
	if _, err := uc.RejectOffer("t1", "", "x"); err == nil {
		t.Fatalf("expected error for missing worker_id")
	}
	if events := eventsBySubject(repo, natsSubjectRejected); len(events) != 0 {
		t.Fatalf("invalid rejection should not enqueue event, got %d", len(events))
	}

	eventID, err := uc.RejectOffer("t1", "w1", "not interested")
	if err != nil {
		t.Fatalf("RejectOffer: %v", err)
	}
	if eventID != "offer.rejected:t1:w1" {
		t.Fatalf("eventID = %q", eventID)
	}
	events := eventsBySubject(repo, natsSubjectRejected)
	if len(events) != 1 {
		t.Fatalf("offer.rejected events = %d, want 1", len(events))
	}
	payload := decodePayload(t, events[0].Payload)
	if payload["event_id"] != "offer.rejected:t1:w1" || payload["reason"] != "not interested" {
		t.Fatalf("unexpected payload: %v", payload)
	}
}
