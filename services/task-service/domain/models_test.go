package domain

import (
	"errors"
	"testing"
)

func TestTaskAssignWorkerAndReassignLimit(t *testing.T) {
	task := &Task{ID: "task-1", Status: TaskStatusOpen}
	if err := task.AssignWorker("w1"); err != nil {
		t.Fatalf("AssignWorker unexpected error: %v", err)
	}
	if task.Status != TaskStatusAssigned || task.AssignedWorkerID != "w1" {
		t.Fatalf("unexpected task after assign: %+v", task)
	}
	if err := task.AssignWorker("w1"); err != nil {
		t.Fatalf("idempotent AssignWorker unexpected error: %v", err)
	}

	for i := int32(1); i <= MaxReassignments; i++ {
		if err := task.Reassign("w2"); err != nil {
			t.Fatalf("Reassign #%d unexpected error: %v", i, err)
		}
		if task.ReassignmentCount != i {
			t.Fatalf("after Reassign #%d count = %d, want %d", i, task.ReassignmentCount, i)
		}
		if task.Status != TaskStatusAssigned || task.AssignedWorkerID != "w2" {
			t.Fatalf("unexpected task after reassign: %+v", task)
		}
	}

	var limitErr *ErrReassignmentLimitExceeded
	if err := task.Reassign("w3"); !errors.As(err, &limitErr) {
		t.Fatalf("Reassign beyond limit error = %v, want ErrReassignmentLimitExceeded", err)
	}
	if task.ReassignmentCount != MaxReassignments || task.AssignedWorkerID != "w2" {
		t.Fatalf("task mutated on failed reassign: %+v", task)
	}
}

func TestTaskFailIsTerminal(t *testing.T) {
	task := &Task{ID: "task-1", Status: TaskStatusAssigned, AssignedWorkerID: "w1"}
	if err := task.Fail(); err != nil {
		t.Fatalf("Fail unexpected error: %v", err)
	}
	if task.Status != TaskStatusFailed || !task.IsFailed() {
		t.Fatalf("task status = %q, want failed", task.Status)
	}

	var invalid *ErrInvalidStatus
	if err := task.Reassign("w2"); !errors.As(err, &invalid) {
		t.Fatalf("Reassign after fail error = %v, want ErrInvalidStatus", err)
	}
	if err := task.Fail(); !errors.As(err, &invalid) {
		t.Fatalf("second Fail error = %v, want ErrInvalidStatus", err)
	}
}
