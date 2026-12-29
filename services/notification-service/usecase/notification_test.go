package usecase

import (
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/notification-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/notification-service/repository"
)

// EC-5: notification-service sends client notification on offer.rejected and task.failed with deduplication.
func TestNotificationClientReassignmentAndFailure(t *testing.T) {
	repo := repository.NewMemoryNotificationRepository()
	uc := NewNotificationUseCase(repo, repo)

	uc.HandleOfferRejected(domain.OfferRejectedEvent{
		TaskID:            "task-1",
		ClientID:          "client-1",
		WorkerID:          "w-1",
		ReassignmentCount: 1,
	})
	// Duplicate should be skipped without panic/error.
	uc.HandleOfferRejected(domain.OfferRejectedEvent{
		TaskID:            "task-1",
		ClientID:          "client-1",
		WorkerID:          "w-1",
		ReassignmentCount: 1,
	})

	if repo.MarkProcessed("notify:reassign:task-1:1") {
		t.Fatalf("expected dedup key notify:reassign:task-1:1 to be marked processed")
	}

	uc.HandleTaskFailed(domain.TaskFailedEvent{
		TaskID:            "task-1",
		ClientID:          "client-1",
		Reason:            "max reassignments exceeded",
		ReassignmentCount: 3,
	})
	if repo.MarkProcessed("notify:failed:task-1") {
		t.Fatalf("expected dedup key notify:failed:task-1 to be marked processed")
	}
}
