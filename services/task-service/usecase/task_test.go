package usecase

import (
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/task-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/task-service/repository"
)

// EC-4: RejectOffer increments reassignment_count up to 3 and emits offer.rejected; 4th rejection sets status to failed.
func TestRejectOfferRecursionLimit(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	uc := NewTaskUseCase(repo)

	taskID, err := uc.CreateTask("Build API", "client-1", "Moscow")
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}

	for i := int32(1); i <= 3; i++ {
		accepted, status, count, err := uc.RejectOffer(taskID, "w-"+string(rune('0'+i)), "busy")
		if err != nil {
			t.Fatalf("RejectOffer #%d failed: %v", i, err)
		}
		if !accepted || status != domain.TaskStatusOpen || count != i {
			t.Fatalf("RejectOffer #%d: got accepted=%v status=%s count=%d", i, accepted, status, count)
		}
	}

	accepted, status, count, err := uc.RejectOffer(taskID, "w-4", "busy")
	if err != nil {
		t.Fatalf("RejectOffer #4 failed: %v", err)
	}
	if !accepted || status != domain.TaskStatusFailed || count != 3 {
		t.Fatalf("RejectOffer #4: expected failed with count=3, got accepted=%v status=%s count=%d", accepted, status, count)
	}

	// Terminal state guard: subsequent rejection must fail.
	_, _, _, err = uc.RejectOffer(taskID, "w-5", "late")
	if err == nil {
		t.Fatalf("expected error on rejection of failed task")
	}
}
