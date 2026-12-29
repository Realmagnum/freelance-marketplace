package usecase

import (
	"fmt"
	"log"

	"github.com/sskorolev/freelance-marketplace/services/notification-service/domain"
)

type IDGenerator interface {
	NextID() string
}

type NotificationStore interface {
	TryBegin(dedupKey string) bool
	Commit(dedupKey string, records ...domain.Notification)
	Release(dedupKey string)
	Save(record domain.Notification)
}

type DeliveryChannel interface {
	Deliver(n domain.Notification) error
}

type logDeliveryChannel struct{}

func (logDeliveryChannel) Deliver(n domain.Notification) error {
	log.Printf("notification delivered: id=%s type=%s recipient=%s task=%s title=%q body=%q",
		n.ID, n.Type, n.RecipientID, n.TaskID, n.Title, n.Body)
	return nil
}

type NotificationUseCase struct {
	ids      IDGenerator
	store    NotificationStore
	delivery DeliveryChannel
}

func NewNotificationUseCase(ids IDGenerator, store NotificationStore) *NotificationUseCase {
	return NewNotificationUseCaseWithDelivery(ids, store, logDeliveryChannel{})
}

func NewNotificationUseCaseWithDelivery(ids IDGenerator, store NotificationStore, delivery DeliveryChannel) *NotificationUseCase {
	if delivery == nil {
		delivery = logDeliveryChannel{}
	}
	return &NotificationUseCase{
		ids:      ids,
		store:    store,
		delivery: delivery,
	}
}

func (uc *NotificationUseCase) SendOffer(workerID, taskID, message string) (string, bool) {
	notifID := uc.ids.NextID()
	n := domain.Notification{
		ID:          notifID,
		RecipientID: workerID,
		Type:        domain.NotificationTypeOffer,
		TaskID:      taskID,
		Title:       "New Task Offer",
		Body:        message,
	}
	if err := uc.delivery.Deliver(n); err != nil {
		log.Printf("SendOffer delivery error for worker %s task %s: %v", workerID, taskID, err)
		return notifID, false
	}
	uc.store.Save(n)
	return notifID, true
}

func (uc *NotificationUseCase) SendNotification(notifType, recipientID, title string) (string, bool) {
	notifID := uc.ids.NextID()
	n := domain.Notification{
		ID:          notifID,
		RecipientID: recipientID,
		Type:        notifType,
		Title:       title,
	}
	if err := uc.delivery.Deliver(n); err != nil {
		log.Printf("SendNotification delivery error for recipient %s: %v", recipientID, err)
		return notifID, false
	}
	uc.store.Save(n)
	return notifID, true
}

func (uc *NotificationUseCase) HandleMatchFound(event domain.MatchFoundEvent) error {
	dedupKey := matchFoundDedupKey(event)
	if !uc.store.TryBegin(dedupKey) {
		log.Printf("duplicate match.found for %s, skipping", dedupKey)
		return nil
	}

	batch := make([]domain.Notification, 0, 2)
	batch = append(batch, domain.Notification{
		ID:          uc.ids.NextID(),
		RecipientID: event.WorkerID,
		Type:        domain.NotificationTypeOffer,
		TaskID:      event.TaskID,
		Title:       "New Task Offer",
		Body:        fmt.Sprintf("You have been offered task %s (attempt %d).", event.TaskID, event.Attempt),
	})

	if (event.IsReassignment || event.Attempt > 0) && event.ClientID != "" {
		batch = append(batch, domain.Notification{
			ID:          uc.ids.NextID(),
			RecipientID: event.ClientID,
			Type:        domain.NotificationTypeTaskReassigned,
			TaskID:      event.TaskID,
			Title:       "Task Reassigned",
			Body: fmt.Sprintf(
				"Task %s was rejected by freelancer %s and reassigned to %s (%s) (reassignment %d).",
				event.TaskID, event.PreviousWorkerID, event.WorkerID, event.WorkerName, event.Attempt,
			),
		})
	}

	for _, n := range batch {
		if err := uc.delivery.Deliver(n); err != nil {
			uc.store.Release(dedupKey)
			log.Printf("transient delivery error for %s: %v (dedup key released for retry)", dedupKey, err)
			return err
		}
	}

	uc.store.Commit(dedupKey, batch...)
	return nil
}

func (uc *NotificationUseCase) HandleTaskFailed(event domain.TaskFailedEvent) error {
	dedupKey := "task.failed:" + event.TaskID
	if !uc.store.TryBegin(dedupKey) {
		log.Printf("duplicate task.failed for %s, skipping", dedupKey)
		return nil
	}

	if event.ClientID == "" {
		uc.store.Commit(dedupKey)
		return nil
	}

	n := domain.Notification{
		ID:          uc.ids.NextID(),
		RecipientID: event.ClientID,
		Type:        domain.NotificationTypeTaskFailed,
		TaskID:      event.TaskID,
		Title:       "Task Failed",
		Body: fmt.Sprintf(
			"Task %s failed after %d reassignment(s): %s.",
			event.TaskID, event.ReassignmentCount, event.Reason,
		),
	}

	if err := uc.delivery.Deliver(n); err != nil {
		uc.store.Release(dedupKey)
		log.Printf("transient delivery error for %s: %v (dedup key released for retry)", dedupKey, err)
		return err
	}

	uc.store.Commit(dedupKey, n)
	return nil
}

func matchFoundDedupKey(event domain.MatchFoundEvent) string {
	if event.MatchID != "" {
		return "match.found:" + event.MatchID
	}
	return fmt.Sprintf("match.found:%s:%d", event.TaskID, event.Attempt)
}
