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

type NotificationUseCase struct {
	ids   IDGenerator
	dedup DedupStore
}

func NewNotificationUseCase(ids IDGenerator, dedup DedupStore) *NotificationUseCase {
	return &NotificationUseCase{ids: ids, dedup: dedup}
}

func (uc *NotificationUseCase) SendOffer(workerID, taskID, message string) (string, bool) {
	notifID := uc.ids.NextID()
	log.Printf("SendOffer: sending offer to worker %s for task %s (message: %s)", workerID, taskID, message)
	return notifID, true
}

func (uc *NotificationUseCase) SendNotification(notifType, recipientID, title string) (string, bool) {
	notifID := uc.ids.NextID()
	log.Printf("SendNotification: type=%s, recipient=%s, title=%s", notifType, recipientID, title)
	return notifID, true
}

func (uc *NotificationUseCase) HandleMatchFound(event domain.MatchFoundEvent) {
	dedupKey := event.MatchID
	if dedupKey == "" {
		dedupKey = event.TaskID
	}

	if !uc.dedup.MarkProcessed(dedupKey) {
		log.Printf("duplicate match.found for %s, skipping", dedupKey)
		return
	}

	log.Printf("Sending offer to worker %s for task %s", event.WorkerID, event.TaskID)
}

func (uc *NotificationUseCase) HandleOfferRejected(event domain.OfferRejectedEvent) {
	dedupKey := fmt.Sprintf("notify:reassign:%s:%d", event.TaskID, event.ReassignmentCount)
	if !uc.dedup.MarkProcessed(dedupKey) {
		log.Printf("duplicate offer.rejected for %s, skipping", dedupKey)
		return
	}

	uc.SendNotification("task_reassignment", event.ClientID, fmt.Sprintf("Task %s is being reassigned (attempt %d)", event.TaskID, event.ReassignmentCount))
}

func (uc *NotificationUseCase) HandleTaskFailed(event domain.TaskFailedEvent) {
	dedupKey := fmt.Sprintf("notify:failed:%s", event.TaskID)
	if !uc.dedup.MarkProcessed(dedupKey) {
		log.Printf("duplicate task.failed for %s, skipping", dedupKey)
		return
	}

	uc.SendNotification("task_failed", event.ClientID, fmt.Sprintf("Task %s failed: %s", event.TaskID, event.Reason))
}
