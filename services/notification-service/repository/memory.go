package repository

import (
	"fmt"
	"sync"

	"github.com/sskorolev/freelance-marketplace/services/notification-service/domain"
)

type MemoryNotificationRepository struct {
	mu            sync.Mutex
	seq           int
	processed     map[string]bool
	notifications []domain.NotificationRecord
}

func NewMemoryNotificationRepository() *MemoryNotificationRepository {
	return &MemoryNotificationRepository{
		processed: make(map[string]bool),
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

	if r.processed[dedupKey] {
		return false
	}
	r.processed[dedupKey] = true
	return true
}

func (r *MemoryNotificationRepository) RecordNotification(record domain.NotificationRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notifications = append(r.notifications, record)
}

func (r *MemoryNotificationRepository) ListNotifications() []domain.NotificationRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]domain.NotificationRecord(nil), r.notifications...)
}
