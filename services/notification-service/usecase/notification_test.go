package usecase_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/notification-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/notification-service/repository"
	"github.com/sskorolev/freelance-marketplace/services/notification-service/usecase"
)

type flakyDelivery struct {
	failRemaining int
	delivered     []domain.Notification
}

func (f *flakyDelivery) Deliver(n domain.Notification) error {
	if f.failRemaining > 0 {
		f.failRemaining--
		return errors.New("transient delivery failure")
	}
	f.delivered = append(f.delivered, n)
	return nil
}

// Covers EC-NS-001: reassignment match.found sends offer to new worker AND task_reassigned to client.
func TestHandleMatchFound_ReassignmentNotifiesWorkerAndClient(t *testing.T) {
	repo := repository.NewMemoryNotificationRepository()
	uc := usecase.NewNotificationUseCase(repo, repo)

	err := uc.HandleMatchFound(domain.MatchFoundEvent{
		MatchID:          "match-2",
		TaskID:           "task-1",
		ClientID:         "client-1",
		WorkerID:         "w1",
		WorkerName:       "Алексей Петров",
		Attempt:          1,
		IsReassignment:   true,
		PreviousWorkerID: "w3",
	})
	if err != nil {
		t.Fatalf("HandleMatchFound failed: %v", err)
	}

	workerNotifs := repo.ListByRecipient("w1")
	if len(workerNotifs) != 1 || workerNotifs[0].Type != domain.NotificationTypeOffer {
		t.Fatalf("expected 1 offer notification for w1, got %+v", workerNotifs)
	}

	clientNotifs := repo.ListByRecipient("client-1")
	if len(clientNotifs) != 1 || clientNotifs[0].Type != domain.NotificationTypeTaskReassigned {
		t.Fatalf("expected 1 task_reassigned notification for client-1, got %+v", clientNotifs)
	}
	if !strings.Contains(clientNotifs[0].Body, "w3") || !strings.Contains(clientNotifs[0].Body, "w1") {
		t.Errorf("client notification body should mention previous and new workers: %q", clientNotifs[0].Body)
	}
}

// Covers EC-NS-002: initial match.found (attempt 0) sends only freelancer offer without client reassignment alert.
func TestHandleMatchFound_InitialMatchNotifiesOnlyWorker(t *testing.T) {
	repo := repository.NewMemoryNotificationRepository()
	uc := usecase.NewNotificationUseCase(repo, repo)

	err := uc.HandleMatchFound(domain.MatchFoundEvent{
		MatchID:        "match-1",
		TaskID:         "task-1",
		ClientID:       "client-1",
		WorkerID:       "w3",
		WorkerName:     "Дмитрий Сидоров",
		Attempt:        0,
		IsReassignment: false,
	})
	if err != nil {
		t.Fatalf("HandleMatchFound failed: %v", err)
	}

	if got := len(repo.ListByRecipient("w3")); got != 1 {
		t.Fatalf("expected 1 offer notification for w3, got %d", got)
	}
	if got := len(repo.ListByRecipient("client-1")); got != 0 {
		t.Fatalf("expected 0 client reassignment notifications on initial match, got %d", got)
	}
}

// Covers EC-NS-003: replay deduplicated while distinct attempt match_ids are delivered.
func TestDedupAcrossReplaysAndDistinctAttempts(t *testing.T) {
	repo := repository.NewMemoryNotificationRepository()
	uc := usecase.NewNotificationUseCase(repo, repo)

	ev1 := domain.MatchFoundEvent{
		MatchID: "match-2", TaskID: "task-1", ClientID: "client-1",
		WorkerID: "w1", Attempt: 1, IsReassignment: true, PreviousWorkerID: "w3",
	}
	_ = uc.HandleMatchFound(ev1)
	_ = uc.HandleMatchFound(ev1) // duplicate replay

	if got := len(repo.ListByRecipient("client-1")); got != 1 {
		t.Fatalf("expected 1 client notification after duplicate replay, got %d", got)
	}

	// Attempt 2 with distinct match_id must NOT be deduplicated
	ev2 := domain.MatchFoundEvent{
		MatchID: "match-3", TaskID: "task-1", ClientID: "client-1",
		WorkerID: "w5", Attempt: 2, IsReassignment: true, PreviousWorkerID: "w1",
	}
	_ = uc.HandleMatchFound(ev2)

	if got := len(repo.ListByRecipient("client-1")); got != 2 {
		t.Fatalf("expected 2 client notifications across attempts 1 and 2, got %d", got)
	}
}

// Covers EC-NS-004: transient delivery error releases dedup key so redelivery succeeds.
func TestTransientDeliveryErrorReleasesDedupForRetry(t *testing.T) {
	repo := repository.NewMemoryNotificationRepository()
	delivery := &flakyDelivery{failRemaining: 1}
	uc := usecase.NewNotificationUseCaseWithDelivery(repo, repo, delivery)

	ev := domain.MatchFoundEvent{
		MatchID: "match-2", TaskID: "task-1", ClientID: "client-1",
		WorkerID: "w1", Attempt: 1, IsReassignment: true, PreviousWorkerID: "w3",
	}

	if err := uc.HandleMatchFound(ev); err == nil {
		t.Fatalf("expected transient error on first delivery")
	}
	if got := len(repo.ListNotifications()); got != 0 {
		t.Fatalf("expected 0 committed notifications on failed delivery, got %d", got)
	}

	// Retry succeeds
	if err := uc.HandleMatchFound(ev); err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if got := len(repo.ListNotifications()); got != 2 {
		t.Fatalf("expected 2 committed notifications after retry, got %d", got)
	}

	// Subsequent replay is deduplicated
	if err := uc.HandleMatchFound(ev); err != nil {
		t.Fatalf("expected duplicate replay to return nil, got %v", err)
	}
	if got := len(repo.ListNotifications()); got != 2 {
		t.Fatalf("expected 2 notifications after duplicate replay, got %d", got)
	}
}

// Covers EC-NS-005: task.failed notifies client with reason and reassignment count, deduplicated by task_id.
func TestHandleTaskFailed_NotifiesClient(t *testing.T) {
	repo := repository.NewMemoryNotificationRepository()
	uc := usecase.NewNotificationUseCase(repo, repo)

	ev := domain.TaskFailedEvent{
		EventID:           "evt-9",
		TaskID:            "task-1",
		ClientID:          "client-1",
		Reason:            "max_reassignments_exceeded",
		ReassignmentCount: 3,
		RejectedWorkerIDs: []string{"w3", "w1", "w5", "w8"},
	}

	if err := uc.HandleTaskFailed(ev); err != nil {
		t.Fatalf("HandleTaskFailed failed: %v", err)
	}
	// Duplicate replay
	if err := uc.HandleTaskFailed(ev); err != nil {
		t.Fatalf("HandleTaskFailed replay failed: %v", err)
	}

	notifs := repo.ListByRecipient("client-1")
	if len(notifs) != 1 {
		t.Fatalf("expected 1 task_failed notification, got %d", len(notifs))
	}
	if notifs[0].Type != domain.NotificationTypeTaskFailed {
		t.Errorf("got type %q, want %q", notifs[0].Type, domain.NotificationTypeTaskFailed)
	}
	if !strings.Contains(notifs[0].Body, "max_reassignments_exceeded") || !strings.Contains(notifs[0].Body, "3") {
		t.Errorf("unexpected failure notification body: %q", notifs[0].Body)
	}
}
