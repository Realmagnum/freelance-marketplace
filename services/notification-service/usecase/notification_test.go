package usecase

import (
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/notification-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/notification-service/repository"
)

func newTestUseCase() (*NotificationUseCase, *repository.MemoryNotificationRepository) {
	repo := repository.NewMemoryNotificationRepository()
	return NewNotificationUseCase(repo, repo, repo), repo
}

func TestReassignmentNotifiesClientOnce(t *testing.T) {
	uc, repo := newTestUseCase()
	event := domain.TaskReassignedEvent{
		EventID:           "task.reassigned:task-1:1",
		TaskID:            "task-1",
		ClientID:          "client-1",
		WorkerID:          "worker-2",
		OfferID:           "task-1:worker-2:1",
		ReassignmentCount: 1,
	}

	uc.HandleTaskReassigned(event)
	uc.HandleTaskReassigned(event)

	records := repo.ListNotifications()
	if len(records) != 1 {
		t.Fatalf("notifications = %d, want 1", len(records))
	}
	rec := records[0]
	if rec.Type != domain.NotificationTypeTaskReassigned {
		t.Fatalf("type = %q, want %q", rec.Type, domain.NotificationTypeTaskReassigned)
	}
	if rec.RecipientID != "client-1" {
		t.Fatalf("recipient = %q, want client-1", rec.RecipientID)
	}
	if rec.TaskID != "task-1" || rec.WorkerID != "worker-2" {
		t.Fatalf("task/worker = %q/%q", rec.TaskID, rec.WorkerID)
	}
	if rec.ReassignmentCount != 1 {
		t.Fatalf("reassignment count = %d, want 1", rec.ReassignmentCount)
	}
	if rec.ID == "" {
		t.Fatalf("notification id is empty")
	}
}

func TestDuplicateMatchAndReassignmentEventsDoNotDuplicateNotifications(t *testing.T) {
	uc, repo := newTestUseCase()

	initial := domain.MatchFoundEvent{
		TaskID:     "task-1",
		WorkerID:   "worker-1",
		WorkerName: "Alice",
		MatchID:    "match-1",
		OfferID:    "task-1:worker-1:0",
	}
	uc.HandleMatchFound(initial)
	uc.HandleMatchFound(initial)

	reassignedOffer := domain.MatchFoundEvent{
		TaskID:            "task-1",
		WorkerID:          "worker-2",
		WorkerName:        "Bob",
		MatchID:           "match-1",
		OfferID:           "task-1:worker-2:1",
		IsReassignment:    true,
		ReassignmentCount: 1,
	}
	uc.HandleMatchFound(reassignedOffer)
	uc.HandleMatchFound(reassignedOffer)

	reassignedClient := domain.TaskReassignedEvent{
		EventID:           "task.reassigned:task-1:1",
		TaskID:            "task-1",
		ClientID:          "client-1",
		WorkerID:          "worker-2",
		OfferID:           "task-1:worker-2:1",
		ReassignmentCount: 1,
	}
	uc.HandleTaskReassigned(reassignedClient)
	uc.HandleTaskReassigned(reassignedClient)

	records := repo.ListNotifications()
	if len(records) != 3 {
		t.Fatalf("notifications = %d, want 3 (2 offers + 1 reassignment)", len(records))
	}

	offers := make([]domain.NotificationRecord, 0, 2)
	var clientNotification *domain.NotificationRecord
	for i := range records {
		r := records[i]
		switch r.Type {
		case domain.NotificationTypeOffer:
			offers = append(offers, r)
		case domain.NotificationTypeTaskReassigned:
			clientNotification = &records[i]
		default:
			t.Fatalf("unexpected notification type %q", r.Type)
		}
	}
	if len(offers) != 2 {
		t.Fatalf("offer notifications = %d, want 2", len(offers))
	}
	if offers[0].RecipientID != "worker-1" || offers[0].OfferID != "task-1:worker-1:0" || offers[0].WorkerID != "worker-1" {
		t.Fatalf("unexpected first offer: %+v", offers[0])
	}
	if offers[1].RecipientID != "worker-2" || offers[1].OfferID != "task-1:worker-2:1" || offers[1].ReassignmentCount != 1 {
		t.Fatalf("unexpected reassignment offer: %+v", offers[1])
	}
	if offers[0].OfferID == offers[1].OfferID {
		t.Fatalf("reassignment offer id must differ from initial offer id")
	}
	if clientNotification == nil || clientNotification.RecipientID != "client-1" {
		t.Fatalf("missing client reassignment notification: %+v", clientNotification)
	}
}

func TestTerminalFailureNotifiesClientOnceWithReason(t *testing.T) {
	uc, repo := newTestUseCase()
	event := domain.TaskFailedEvent{
		EventID:           "task.failed:task-9",
		TaskID:            "task-9",
		ClientID:          "client-9",
		WorkerID:          "worker-4",
		Reason:            "max reassignments reached",
		ReassignmentCount: 3,
	}

	uc.HandleTaskFailed(event)
	uc.HandleTaskFailed(event)

	records := repo.ListNotifications()
	if len(records) != 1 {
		t.Fatalf("notifications = %d, want 1", len(records))
	}
	rec := records[0]
	if rec.Type != domain.NotificationTypeTaskFailed {
		t.Fatalf("type = %q, want %q", rec.Type, domain.NotificationTypeTaskFailed)
	}
	if rec.RecipientID != "client-9" || rec.TaskID != "task-9" {
		t.Fatalf("recipient/task = %q/%q", rec.RecipientID, rec.TaskID)
	}
	if rec.Reason != "max reassignments reached" {
		t.Fatalf("reason = %q", rec.Reason)
	}
	if rec.ReassignmentCount != 3 {
		t.Fatalf("reassignment count = %d, want 3", rec.ReassignmentCount)
	}
}

func TestFallbackDedupKeysWhenOfferAndEventIDsMissing(t *testing.T) {
	uc, repo := newTestUseCase()

	uc.HandleMatchFound(domain.MatchFoundEvent{TaskID: "task-x", WorkerID: "w1", MatchID: "match-x"})
	uc.HandleMatchFound(domain.MatchFoundEvent{TaskID: "task-x", WorkerID: "w1", MatchID: "match-x"})
	uc.HandleTaskReassigned(domain.TaskReassignedEvent{TaskID: "task-x", ClientID: "c1", WorkerID: "w2", ReassignmentCount: 1})
	uc.HandleTaskReassigned(domain.TaskReassignedEvent{TaskID: "task-x", ClientID: "c1", WorkerID: "w2", ReassignmentCount: 1})
	uc.HandleTaskFailed(domain.TaskFailedEvent{TaskID: "task-x", ClientID: "c1", Reason: "no candidates remaining"})
	uc.HandleTaskFailed(domain.TaskFailedEvent{TaskID: "task-x", ClientID: "c1", Reason: "no candidates remaining"})

	if records := repo.ListNotifications(); len(records) != 3 {
		t.Fatalf("notifications = %d, want 3", len(records))
	}
}
