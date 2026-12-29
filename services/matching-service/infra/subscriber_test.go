package infra

import (
	"context"
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/matching-service/repository"
	"github.com/sskorolev/freelance-marketplace/services/matching-service/usecase"
)

type staticAnalyzer struct{}

func (staticAnalyzer) AnalyzeText(context.Context, string) (domain.AnalysisResult, error) {
	return domain.AnalysisResult{Requirements: []string{"go"}}, nil
}

type staticSearcher struct{ workers []domain.WorkerInfo }

func (s staticSearcher) SearchBySkills(context.Context, []string, int) ([]domain.WorkerInfo, error) {
	return s.workers, nil
}

type staticRatings struct{}

func (staticRatings) GetAverageRating(_ context.Context, workerID string) (float64, error) {
	if workerID == "w1" {
		return 5, nil
	}
	return 4, nil
}

type recordingTasks struct{ reassignCalls []string }

func (r *recordingTasks) AssignWorker(context.Context, string, string) error { return nil }
func (r *recordingTasks) ReassignTask(_ context.Context, taskID, workerID string) error {
	r.reassignCalls = append(r.reassignCalls, taskID+"->"+workerID)
	return nil
}
func (r *recordingTasks) FailTask(context.Context, string, string) error { return nil }

func TestDispatchOfferRejectedDuplicateEventIsProcessedOnce(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	tasks := &recordingTasks{}
	uc := usecase.NewMatchingUseCase(
		repo,
		staticAnalyzer{},
		staticSearcher{workers: []domain.WorkerInfo{
			{ID: "w1", Name: "First"},
			{ID: "w2", Name: "Second"},
			{ID: "w3", Name: "Third"},
		}},
		staticRatings{},
		nil,
		tasks,
	)

	uc.ProcessTaskCreated("task-dup", "fix go app", "")
	eventID, err := uc.RejectOffer("task-dup", "w1", "busy")
	if err != nil {
		t.Fatalf("RejectOffer: %v", err)
	}

	var rejectPayload []byte
	for _, e := range repo.PollEvents() {
		if e.Subject == "offer.rejected" {
			rejectPayload = e.Payload
		}
	}
	if len(rejectPayload) == 0 {
		t.Fatalf("no offer.rejected outbox event found")
	}

	parsed, err := ParseOfferRejectedEvent(rejectPayload)
	if err != nil {
		t.Fatalf("ParseOfferRejectedEvent: %v", err)
	}
	if parsed.EventID != eventID || parsed.TaskID != "task-dup" || parsed.WorkerID != "w1" {
		t.Fatalf("unexpected parsed event: %+v", parsed)
	}

	dispatchOfferRejected(rejectPayload, uc)
	dispatchOfferRejected(rejectPayload, uc)

	result, err := repo.GetByTaskID("task-dup")
	if err != nil {
		t.Fatalf("GetByTaskID: %v", err)
	}
	if result.CurrentWorkerID != "w2" || result.ReassignmentCount != 1 {
		t.Fatalf("duplicate event advanced state: worker=%q count=%d", result.CurrentWorkerID, result.ReassignmentCount)
	}
	if len(tasks.reassignCalls) != 1 || tasks.reassignCalls[0] != "task-dup->w2" {
		t.Fatalf("reassign calls = %v, want exactly one", tasks.reassignCalls)
	}
	matchEvents := 0
	for _, e := range repo.PollEvents() {
		if e.Subject == "match.found" {
			matchEvents++
		}
	}
	if matchEvents != 2 {
		t.Fatalf("match.found events = %d, want 2 (initial + single reassignment)", matchEvents)
	}
}

func TestDispatchOfferRejectedMalformedPayloadDoesNotPanic(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	uc := usecase.NewMatchingUseCase(repo, staticAnalyzer{}, staticSearcher{}, staticRatings{}, nil, &recordingTasks{})
	dispatchOfferRejected([]byte("{not-json"), uc)
	if events := repo.PollEvents(); len(events) != 0 {
		t.Fatalf("malformed payload produced events: %v", events)
	}
}
