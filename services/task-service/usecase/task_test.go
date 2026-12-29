package usecase_test

import (
	"encoding/json"
	"errors"
	"testing"

	georepo "github.com/sskorolev/freelance-marketplace/services/geo-service/repository"
	"github.com/sskorolev/freelance-marketplace/services/task-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/task-service/repository"
	"github.com/sskorolev/freelance-marketplace/services/task-service/usecase"
)

func drainOutbox(repo *repository.MemoryTaskRepository) []domain.OutboxEvent {
	events := repo.PollEvents()
	for _, e := range events {
		repo.MarkPublished(e.ID)
	}
	return events
}

// Covers EC-TS-001: exact recursion boundary allows reassignments 1, 2, 3 and marks Failed on 4th rejection (count stays 3).
func TestRejectOffer_ExactThreeReassignmentLimit(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	uc := usecase.NewTaskUseCase(repo)

	taskID, err := uc.CreateTask("Need Go engineer", "client-1", "moscow")
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	drainOutbox(repo)

	workers := []string{"w3", "w1", "w5", "w8"}
	for attempt := int32(0); attempt < 4; attempt++ {
		w := workers[attempt]
		uc.HandleMatchFound(domain.MatchFoundEvent{
			MatchID:  "match-" + string(rune('a'+attempt)),
			TaskID:   taskID,
			ClientID: "client-1",
			WorkerID: w,
			Attempt:  attempt,
		})

		task, err := uc.GetTask(taskID)
		if err != nil {
			t.Fatalf("GetTask failed: %v", err)
		}
		if task.Status != domain.TaskStatusAssigned || task.AssignedWorkerID != w {
			t.Fatalf("attempt %d: got status=%s worker=%s, want assigned/%s", attempt, task.Status, task.AssignedWorkerID, w)
		}

		res, err := uc.RejectOffer(taskID, w, "busy")
		if err != nil {
			t.Fatalf("RejectOffer attempt %d failed: %v", attempt, err)
		}

		events := drainOutbox(repo)
		if len(events) != 1 {
			t.Fatalf("attempt %d: expected 1 outbox event, got %d", attempt, len(events))
		}

		if attempt < 3 {
			wantCount := attempt + 1
			if !res.ReassignmentTriggered {
				t.Errorf("rejection #%d: expected ReassignmentTriggered=true", wantCount)
			}
			if res.Status != domain.TaskStatusOpen || res.ReassignmentCount != wantCount {
				t.Errorf("rejection #%d: got status=%s count=%d, want open/%d", wantCount, res.Status, res.ReassignmentCount, wantCount)
			}
			if events[0].Subject != usecase.NATSSubjectOfferRejected {
				t.Errorf("rejection #%d: got outbox subject %q, want %q", wantCount, events[0].Subject, usecase.NATSSubjectOfferRejected)
			}
			var payload struct {
				TaskID            string   `json:"task_id"`
				RejectedWorkerID  string   `json:"rejected_worker_id"`
				RejectedWorkerIDs []string `json:"rejected_worker_ids"`
				ReassignmentCount int32    `json:"reassignment_count"`
			}
			if err := json.Unmarshal(events[0].Payload, &payload); err != nil {
				t.Fatalf("unmarshal offer.rejected: %v", err)
			}
			if payload.ReassignmentCount != wantCount || payload.RejectedWorkerID != w || len(payload.RejectedWorkerIDs) != int(wantCount) {
				t.Errorf("unexpected payload on rejection #%d: %+v", wantCount, payload)
			}
		} else {
			// 4th rejection: max 3 reassignments already reached -> Failed
			if res.ReassignmentTriggered {
				t.Errorf("4th rejection: expected ReassignmentTriggered=false")
			}
			if res.Status != domain.TaskStatusFailed || res.ReassignmentCount != domain.MaxReassignments {
				t.Errorf("4th rejection: got status=%s count=%d, want failed/%d", res.Status, res.ReassignmentCount, domain.MaxReassignments)
			}
			if events[0].Subject != usecase.NATSSubjectTaskFailed {
				t.Errorf("4th rejection: got outbox subject %q, want %q", events[0].Subject, usecase.NATSSubjectTaskFailed)
			}
			var payload struct {
				TaskID            string   `json:"task_id"`
				ClientID          string   `json:"client_id"`
				Reason            string   `json:"reason"`
				ReassignmentCount int32    `json:"reassignment_count"`
				RejectedWorkerIDs []string `json:"rejected_worker_ids"`
			}
			if err := json.Unmarshal(events[0].Payload, &payload); err != nil {
				t.Fatalf("unmarshal task.failed: %v", err)
			}
			if payload.Reason != domain.FailureReasonMaxReassignments || payload.ReassignmentCount != 3 || len(payload.RejectedWorkerIDs) != 4 {
				t.Errorf("unexpected task.failed payload: %+v", payload)
			}
		}
	}
}

// Covers EC-TS-002: late/replayed match.found or match.failed cannot overwrite terminal failed state or newer attempt.
func TestTerminalAndOrderingGuards(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	uc := usecase.NewTaskUseCase(repo)

	taskID, _ := uc.CreateTask("Need Go engineer", "client-1", "moscow")
	drainOutbox(repo)

	// Assign w1 at attempt 0, reject -> attempt 1 (open)
	uc.HandleMatchFound(domain.MatchFoundEvent{MatchID: "m-0", TaskID: taskID, WorkerID: "w1", Attempt: 0})
	if _, err := uc.RejectOffer(taskID, "w1", "busy"); err != nil {
		t.Fatalf("RejectOffer: %v", err)
	}
	drainOutbox(repo)

	// Stale match.found from attempt 0 MUST be ignored
	uc.HandleMatchFound(domain.MatchFoundEvent{MatchID: "m-0-late", TaskID: taskID, WorkerID: "w2", Attempt: 0})
	task, _ := uc.GetTask(taskID)
	if task.Status != domain.TaskStatusOpen || task.AssignedWorkerID != "" {
		t.Fatalf("stale attempt 0 overwrote task: status=%s worker=%s", task.Status, task.AssignedWorkerID)
	}

	// Match attempting to re-assign already rejected worker w1 MUST be ignored
	uc.HandleMatchFound(domain.MatchFoundEvent{MatchID: "m-1-bad", TaskID: taskID, WorkerID: "w1", Attempt: 1})
	task, _ = uc.GetTask(taskID)
	if task.Status != domain.TaskStatusOpen {
		t.Fatalf("already rejected worker was re-assigned")
	}

	// Terminal failure via match.failed
	uc.HandleMatchFailed(domain.MatchFailedEvent{MatchID: "m-1-fail", TaskID: taskID, Attempt: 1, Reason: "no_eligible_candidates"})
	events := drainOutbox(repo)
	if len(events) != 1 || events[0].Subject != usecase.NATSSubjectTaskFailed {
		t.Fatalf("expected 1 task.failed outbox event, got %+v", events)
	}

	// Late match.found after terminal failed MUST NOT resurrect task
	uc.HandleMatchFound(domain.MatchFoundEvent{MatchID: "m-1-late", TaskID: taskID, WorkerID: "w5", Attempt: 1})
	task, _ = uc.GetTask(taskID)
	if task.Status != domain.TaskStatusFailed || task.AssignedWorkerID != "" {
		t.Fatalf("late match.found resurrected failed task: status=%s worker=%s", task.Status, task.AssignedWorkerID)
	}

	// Duplicate/late match.failed after terminal failed MUST NOT emit second task.failed
	uc.HandleMatchFailed(domain.MatchFailedEvent{MatchID: "m-1-fail-2", TaskID: taskID, Attempt: 1, Reason: "dup"})
	if extra := drainOutbox(repo); len(extra) != 0 {
		t.Fatalf("expected 0 extra outbox events after terminal failed, got %d", len(extra))
	}
}

// Covers EC-TS-003: ownership check and duplicate rejection protection.
func TestRejectOffer_OwnershipAndDuplicateProtection(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	uc := usecase.NewTaskUseCase(repo)

	taskID, _ := uc.CreateTask("Need Go engineer", "client-1", "moscow")
	drainOutbox(repo)

	// Rejecting before any offer is assigned -> ErrInvalidStatus
	_, err := uc.RejectOffer(taskID, "w1", "no offer")
	var invalidSt *domain.ErrInvalidStatus
	if !errors.As(err, &invalidSt) {
		t.Fatalf("expected ErrInvalidStatus for unassigned task, got %v", err)
	}

	uc.HandleMatchFound(domain.MatchFoundEvent{MatchID: "m-0", TaskID: taskID, WorkerID: "w1", Attempt: 0})

	// Non-assigned worker -> ErrWorkerMismatch
	_, err = uc.RejectOffer(taskID, "w2", "spoof")
	var mismatch *domain.ErrWorkerMismatch
	if !errors.As(err, &mismatch) {
		t.Fatalf("expected ErrWorkerMismatch, got %v", err)
	}
	if events := drainOutbox(repo); len(events) != 0 {
		t.Fatalf("unexpected outbox events on failed ownership check: %d", len(events))
	}

	// First valid rejection succeeds
	res, err := uc.RejectOffer(taskID, "w1", "busy")
	if err != nil || res.ReassignmentCount != 1 {
		t.Fatalf("first RejectOffer failed: res=%+v err=%v", res, err)
	}
	drainOutbox(repo)

	// Duplicate retry from w1 -> ErrInvalidStatus, count stays 1, 0 events emitted
	_, err = uc.RejectOffer(taskID, "w1", "busy retry")
	if !errors.As(err, &invalidSt) {
		t.Fatalf("expected ErrInvalidStatus on duplicate rejection, got %v", err)
	}
	task, _ := uc.GetTask(taskID)
	if task.ReassignmentCount != 1 {
		t.Fatalf("duplicate rejection incremented count to %d, want 1", task.ReassignmentCount)
	}
	if events := drainOutbox(repo); len(events) != 0 {
		t.Fatalf("duplicate rejection emitted %d outbox events", len(events))
	}

	// Missing task -> ErrNotFound
	_, err = uc.RejectOffer("task-9999", "w1", "missing")
	var notFound *domain.ErrNotFound
	if !errors.As(err, &notFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

// Covers EC-TS-004: match.failed on attempt #0 (initial match dead-end) marks task failed and enqueues task.failed.
func TestHandleMatchFailed_AttemptZeroDeadEnd(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	uc := usecase.NewTaskUseCase(repo)

	taskID, _ := uc.CreateTask("Need COBOL developer", "client-9", "moscow")
	drainOutbox(repo)

	uc.HandleMatchFailed(domain.MatchFailedEvent{
		MatchID:  "match-0",
		TaskID:   taskID,
		ClientID: "client-9",
		Attempt:  0,
		Reason:   "no_eligible_candidates",
	})

	task, _ := uc.GetTask(taskID)
	if task.Status != domain.TaskStatusFailed {
		t.Fatalf("expected status=failed on attempt 0 match.failed, got %s", task.Status)
	}
	events := drainOutbox(repo)
	if len(events) != 1 || events[0].Subject != usecase.NATSSubjectTaskFailed {
		t.Fatalf("expected 1 task.failed outbox event, got %+v", events)
	}
}

// Covers EC-TS-005: seed tasks use canonical city IDs aligned with geo-service.
func TestSeedTasksCanonicalCities(t *testing.T) {
	taskRepo := repository.NewMemoryTaskRepository()
	geoRepo := georepo.NewMemoryRepo()

	tasks, err := taskRepo.List("")
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(tasks) == 0 {
		t.Fatalf("expected seeded tasks")
	}
	for _, tk := range tasks {
		city, err := geoRepo.GetCity(tk.City)
		if err != nil {
			t.Errorf("seed task %s has city %q not found in geo-service: %v", tk.ID, tk.City, err)
			continue
		}
		if city.ID != tk.City {
			t.Errorf("seed task %s city %q is not canonical ID %q", tk.ID, tk.City, city.ID)
		}
	}
}
