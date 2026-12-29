package repository

import (
	"fmt"
	"sync"

	"github.com/sskorolev/freelance-marketplace/services/notification-service/domain"
)

type dedupState int

const (
	dedupInProgress dedupState = iota + 1
	dedupCommitted
)

type MemoryNotificationRepository struct {
	mu            sync.Mutex
	seq           int
	processed     map[string]dedupState
	notifications []domain.Notification
}

func NewMemoryNotificationRepository() *MemoryNotificationRepository {
	return &MemoryNotificationRepository{
		processed: make(map[string]dedupState),
	}
}

func (r *MemoryNotificationRepository) NextID() string {
	r.mu.Lock()
	r.seq++
	id := fmt.Sprintf("notif-%d", r.seq)
	r.mu.Unlock()
	return id
}

func (r *MemoryNotificationRepository) MarkProcessed(dedupKey string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.processed[dedupKey] != 0 {
		return false
	}
	r.processed[dedupKey] = dedupCommitted
	return true
}

func (r *MemoryNotificationRepository) TryBegin(dedupKey string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.processed[dedupKey] != 0 {
		return false
	}
	r.processed[dedupKey] = dedupInProgress
	return true
}

func (r *MemoryNotificationRepository) Commit(dedupKey string, records ...domain.Notification) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.processed[dedupKey] = dedupCommitted
	r.notifications = append(r.notifications, records...)
}

func (r *MemoryNotificationRepository) Release(dedupKey string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.processed[dedupKey] == dedupInProgress {
		delete(r.processed, dedupKey)
	}
}

func (r *MemoryNotificationRepository) Save(record domain.Notification) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.notifications = append(r.notifications, record)
}

func (r *MemoryNotificationRepository) ListNotifications() []domain.Notification {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make([]domain.Notification, len(r.notifications))
	copy(out, r.notifications)
	return out
}

func (r *MemoryNotificationRepository) ListByRecipient(recipientID string) []domain.Notification {
	r.mu.Lock()
	defer r.mu.Unlock()

	var out []domain.Notification
	for _, n := range r.notifications {
		if n.RecipientID == recipientID {
			out = append(out, n)
		}
	}
	return out
}
