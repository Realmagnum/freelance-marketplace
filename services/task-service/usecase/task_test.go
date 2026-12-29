package usecase

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/task-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/task-service/repository"
)

func TestReassignTaskLimitAndEvents(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	uc := NewTaskUseCase(repo)

	task, err := uc.AssignWorker("task-1", "w1")
	if err != nil {
		t.Fatalf("AssignWorker unexpected error: %v", err)
	}
	if task.AssignedWorkerID != "w1" || task.ReassignmentCount != 0 {
		t.Fatalf("unexpected task after assign: %+v", task)
	}
	if events := repo.PollEvents(); len(events) != 0 {
		t.Fatalf("AssignWorker should not emit event, got %d", len(events))
	}

	for i := int32(1); i <= domain.MaxReassignments; i++ {
		task, err = uc.ReassignTask("task-1", "w2")
		if err != nil {
			t.Fatalf("ReassignTask #%d unexpected error: %v", i, err)
		}
		if task.ReassignmentCount != i || task.AssignedWorkerID != "w2" || task.Status != domain.TaskStatusAssigned {
			t.Fatalf("unexpected task after reassign #%d: %+v", i, task)
		}
	}

	events := repo.PollEvents()
	if len(events) != int(domain.MaxReassignments) {
		t.Fatalf("got %d outbox events, want %d", len(events), domain.MaxReassignments)
	}
	for i, ev := range events {
		if ev.Subject != natsSubjectTaskReassigned {
			t.Fatalf("event %d subject = %q, want %q", i, ev.Subject, natsSubjectTaskReassigned)
		}
		var payload struct {
			EventID           string `json:"event_id"`
			TaskID            string `json:"task_id"`
			ClientID          string `json:"client_id"`
			WorkerID          string `json:"worker_id"`
			ReassignmentCount int32  `json:"reassignment_count"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			t.Fatalf("unmarshal event %d: %v", i, err)
		}
		wantCount := int32(i + 1)
		if payload.TaskID != "task-1" || payload.ClientID != "client-1" || payload.WorkerID != "w2" || payload.ReassignmentCount != wantCount {
			t.Fatalf("unexpected payload %d: %+v", i, payload)
		}
		if want := fmt.Sprintf("task.reassigned:task-1:%d", wantCount); payload.EventID != want {
			t.Fatalf("event_id = %q, want %q", payload.EventID, want)
		}
	}

	var limitErr *domain.ErrReassignmentLimitExceeded
	if _, err := uc.ReassignTask("task-1", "w3"); !errors.As(err, &limitErr) {
		t.Fatalf("ReassignTask beyond limit error = %v, want ErrReassignmentLimitExceeded", err)
	}
	if len(repo.PollEvents()) != int(domain.MaxReassignments) {
		t.Fatal("failed reassignment should not add outbox event")
	}
}

func TestFailTaskEmitsEventAndBecomesTerminal(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	uc := NewTaskUseCase(repo)

	task, err := uc.FailTask("task-2", "no candidates")
	if err != nil {
		t.Fatalf("FailTask unexpected error: %v", err)
	}
	if task.Status != domain.TaskStatusFailed || task.AssignedWorkerID != "" {
		t.Fatalf("unexpected failed task: %+v", task)
	}

	events := repo.PollEvents()
	if len(events) != 1 || events[0].Subject != natsSubjectTaskFailed {
		t.Fatalf("unexpected outbox events: %+v", events)
	}
	var payload struct {
		EventID  string `json:"event_id"`
		TaskID   string `json:"task_id"`
		ClientID string `json:"client_id"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal(events[0].Payload, &payload); err != nil {
		t.Fatalf("unmarshal task.failed: %v", err)
	}
	if payload.EventID != "task.failed:task-2" || payload.TaskID != "task-2" || payload.ClientID != "client-1" || payload.Reason != "no candidates" {
		t.Fatalf("unexpected task.failed payload: %+v", payload)
	}

	var invalid *domain.ErrInvalidStatus
	if _, err := uc.ReassignTask("task-2", "w1"); !errors.As(err, &invalid) {
		t.Fatalf("ReassignTask on failed task error = %v, want ErrInvalidStatus", err)
	}
	if _, err := uc.FailTask("task-2", "again"); !errors.As(err, &invalid) {
		t.Fatalf("second FailTask error = %v, want ErrInvalidStatus", err)
	}
	if len(repo.PollEvents()) != 1 {
		t.Fatal("terminal task should not emit more events")
	}
}

func TestReassignMissingTaskReturnsNotFound(t *testing.T) {
	uc := NewTaskUseCase(repository.NewMemoryTaskRepository())
	if _, err := uc.ReassignTask("missing", "w1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}
