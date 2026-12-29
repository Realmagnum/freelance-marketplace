package usecase

import (
	"fmt"
	"log"

	"github.com/sskorolev/freelance-marketplace/services/notification-service/domain"
)

type IDGenerator interface {
	NextID() string
}

type DedupStore interface {
	MarkProcessed(dedupKey string) bool
}

type NotificationRecorder interface {
	RecordNotification(record domain.NotificationRecord)
}

type NotificationUseCase struct {
	ids      IDGenerator
	dedup    DedupStore
	recorder NotificationRecorder
}

func NewNotificationUseCase(ids IDGenerator, dedup DedupStore, recorder NotificationRecorder) *NotificationUseCase {
	return &NotificationUseCase{ids: ids, dedup: dedup, recorder: recorder}
}

func (uc *NotificationUseCase) SendOffer(workerID, taskID, message string) (string, bool) {
	notifID := uc.ids.NextID()
	log.Printf("SendOffer: sending offer to worker %s for task %s (message: %s)", workerID, taskID, message)
	uc.record(domain.NotificationRecord{
		ID:          notifID,
		Type:        domain.NotificationTypeOffer,
		RecipientID: workerID,
		TaskID:      taskID,
		Title:       "New task offer",
		Message:     message,
	})
	return notifID, true
}

func (uc *NotificationUseCase) SendNotification(notifType, recipientID, title string) (string, bool) {
	notifID := uc.ids.NextID()
	log.Printf("SendNotification: type=%s, recipient=%s, title=%s", notifType, recipientID, title)
	uc.record(domain.NotificationRecord{
		ID:          notifID,
		Type:        notifType,
		RecipientID: recipientID,
		Title:       title,
	})
	return notifID, true
}

func (uc *NotificationUseCase) HandleMatchFound(event domain.MatchFoundEvent) {
	dedupKey := event.OfferID
	if dedupKey == "" {
		dedupKey = event.MatchID
	}
	if dedupKey == "" {
		dedupKey = event.TaskID
	}

	if !uc.dedup.MarkProcessed(dedupKey) {
		log.Printf("duplicate match.found for %s, skipping", dedupKey)
		return
	}

	notifID := uc.ids.NextID()
	title := "New task offer"
	if event.IsReassignment {
		title = "New task offer after reassignment"
	}
	log.Printf("Sending offer %s to worker %s for task %s (reassignment=%v count=%d)",
		notifID, event.WorkerID, event.TaskID, event.IsReassignment, event.ReassignmentCount)
	uc.record(domain.NotificationRecord{
		ID:                notifID,
		Type:              domain.NotificationTypeOffer,
		RecipientID:       event.WorkerID,
		TaskID:            event.TaskID,
		WorkerID:          event.WorkerID,
		WorkerName:        event.WorkerName,
		OfferID:           event.OfferID,
		MatchID:           event.MatchID,
		ReassignmentCount: event.ReassignmentCount,
		Title:             title,
		Message:           fmt.Sprintf("You have a new offer for task %s", event.TaskID),
	})
}

func (uc *NotificationUseCase) HandleTaskReassigned(event domain.TaskReassignedEvent) {
	dedupKey := event.EventID
	if dedupKey == "" {
		dedupKey = fmt.Sprintf("task.reassigned:%s:%d", event.TaskID, event.ReassignmentCount)
	}
	if !uc.dedup.MarkProcessed(dedupKey) {
		log.Printf("duplicate task.reassigned for %s, skipping", dedupKey)
		return
	}

	notifID := uc.ids.NextID()
	log.Printf("Notifying client %s: task %s reassigned to worker %s (notification %s)",
		event.ClientID, event.TaskID, event.WorkerID, notifID)
	uc.record(domain.NotificationRecord{
		ID:                notifID,
		Type:              domain.NotificationTypeTaskReassigned,
		RecipientID:       event.ClientID,
		TaskID:            event.TaskID,
		WorkerID:          event.WorkerID,
		OfferID:           event.OfferID,
		ReassignmentCount: event.ReassignmentCount,
		Title:             "Task reassigned",
		Message:           fmt.Sprintf("Task %s was reassigned to another freelancer", event.TaskID),
	})
}

func (uc *NotificationUseCase) HandleTaskFailed(event domain.TaskFailedEvent) {
	dedupKey := event.EventID
	if dedupKey == "" {
		dedupKey = fmt.Sprintf("task.failed:%s", event.TaskID)
	}
	if !uc.dedup.MarkProcessed(dedupKey) {
		log.Printf("duplicate task.failed for %s, skipping", dedupKey)
		return
	}

	notifID := uc.ids.NextID()
	log.Printf("Notifying client %s: task %s failed (reason: %s, notification %s)",
		event.ClientID, event.TaskID, event.Reason, notifID)
	uc.record(domain.NotificationRecord{
		ID:                notifID,
		Type:              domain.NotificationTypeTaskFailed,
		RecipientID:       event.ClientID,
		TaskID:            event.TaskID,
		WorkerID:          event.WorkerID,
		Reason:            event.Reason,
		ReassignmentCount: event.ReassignmentCount,
		Title:             "Task failed",
		Message:           fmt.Sprintf("Task %s failed: %s", event.TaskID, event.Reason),
	})
}

func (uc *NotificationUseCase) record(record domain.NotificationRecord) {
	if uc.recorder != nil {
		uc.recorder.RecordNotification(record)
	}
}
