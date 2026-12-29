package usecase

import (
	"fmt"
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/task-service/domain"
)

func TestRejectTaskOffer_ReassignmentCount_3_Fails_NoEvent(t *testing.T) {
	repo := &fakeTaskRepo{
		tasks: map[string]*domain.Task{
			"task-1": {ID: "task-1", Status: domain.TaskStatusOpen, ReassignmentCount: 3},
		},
	}
	uc := NewTaskUseCase(repo)
	reassigned, err := uc.RejectTaskOffer("task-1", "worker-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reassigned {
		t.Fatalf("expected reassigned=false at count 3")
	}
	task, _ := repo.GetByID("task-1")
	if task.Status != domain.TaskStatusFailed {
		t.Fatalf("expected status failed, got %s", task.Status)
	}
	if len(repo.events) != 0 {
		t.Fatalf("expected no outbox events, got %d", len(repo.events))
	}
}

func TestRejectTaskOffer_ReassignmentCount_2_EmitsEvent(t *testing.T) {
	repo := &fakeTaskRepo{
		tasks: map[string]*domain.Task{
			"task-2": {ID: "task-2", Status: domain.TaskStatusOpen, ReassignmentCount: 2},
		},
	}
	uc := NewTaskUseCase(repo)
	reassigned, err := uc.RejectTaskOffer("task-2", "worker-2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reassigned {
		t.Fatalf("expected reassigned=true")
	}
	task, _ := repo.GetByID("task-2")
	if task.ReassignmentCount != 3 {
		t.Fatalf("expected count 3, got %d", task.ReassignmentCount)
	}
	if len(repo.events) != 1 {
		t.Fatalf("expected 1 outbox event, got %d", len(repo.events))
	}
}

type fakeTaskRepo struct {
	tasks  map[string]*domain.Task
	events []string
}

func (r *fakeTaskRepo) NextID() string { return "task-99" }

func (r *fakeTaskRepo) CreateWithEvent(task *domain.Task, subject string, payload []byte) error {
	r.tasks[task.ID] = task
	r.events = append(r.events, subject)
	return nil
}

func (r *fakeTaskRepo) GetByID(id string) (*domain.Task, error) {
	t, ok := r.tasks[id]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return t, nil
}

func (r *fakeTaskRepo) List(clientID string) ([]domain.Task, error) { return nil, nil }

func (r *fakeTaskRepo) IncrementReassignmentCount(taskID string) (int32, error) {
	t, ok := r.tasks[taskID]
	if !ok {
		return 0, fmt.Errorf("not found")
	}
	t.ReassignmentCount++
	return t.ReassignmentCount, nil
}

func (r *fakeTaskRepo) SetStatusFailed(taskID string) error {
	t, ok := r.tasks[taskID]
	if !ok {
		return fmt.Errorf("not found")
	}
	t.Status = domain.TaskStatusFailed
	return nil
}
