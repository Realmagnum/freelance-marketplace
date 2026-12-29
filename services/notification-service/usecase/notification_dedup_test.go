package usecase

import (
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/notification-service/domain"
)

func TestHandleMatchFound_DuplicateDedup(t *testing.T) {
	dedup := &fakeDedupStore{processed: map[string]bool{}}
	uc := NewNotificationUseCase(&fakeIDGen{}, dedup)

	event := domain.MatchFoundEvent{MatchID: "match-1", TaskID: "task-1", WorkerID: "w1"}

	first := uc.HandleMatchFound(event)
	if !first {
		t.Fatalf("expected first event to be processed")
	}

	second := uc.HandleMatchFound(event)
	if second {
		t.Fatalf("expected duplicate to be deduplicated")
	}
}

type fakeDedupStore struct {
	processed map[string]bool
}

func (f *fakeDedupStore) MarkProcessed(key string) bool {
	if f.processed[key] {
		return false
	}
	f.processed[key] = true
	return true
}

type fakeIDGen struct{}

func (f *fakeIDGen) NextID() string { return "notif-1" }
