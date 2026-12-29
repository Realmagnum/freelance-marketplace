package domain

import (
	"errors"
	"fmt"
)

const (
	TaskStatusOpen     = "open"
	TaskStatusAssigned = "assigned"
	TaskStatusFailed   = "failed"

	MaxReassignments int32 = 3
)

var ErrNotFound = errors.New("task not found")

type ErrInvalidStatus struct {
	From string
	To   string
}

func (e *ErrInvalidStatus) Error() string {
	return fmt.Sprintf("invalid task status transition from %q to %q", e.From, e.To)
}

type ErrReassignmentLimitExceeded struct {
	TaskID string
	Count  int32
}

func (e *ErrReassignmentLimitExceeded) Error() string {
	return fmt.Sprintf("task %s reached max reassignments (%d)", e.TaskID, e.Count)
}

type Task struct {
	ID                string
	Description       string
	ClientID          string
	City              string
	Status            string
	AssignedWorkerID  string
	ReassignmentCount int32
}

func (t *Task) IsOpen() bool {
	return t.Status == TaskStatusOpen
}

func (t *Task) IsFailed() bool {
	return t.Status == TaskStatusFailed
}

func (t *Task) Assign() error {
	if t.Status != TaskStatusOpen {
		return &ErrInvalidStatus{From: t.Status, To: TaskStatusAssigned}
	}
	t.Status = TaskStatusAssigned
	return nil
}

func (t *Task) AssignWorker(workerID string) error {
	if t.Status == TaskStatusAssigned && t.AssignedWorkerID == workerID {
		return nil
	}
	if t.Status != TaskStatusOpen {
		return &ErrInvalidStatus{From: t.Status, To: TaskStatusAssigned}
	}
	t.Status = TaskStatusAssigned
	t.AssignedWorkerID = workerID
	return nil
}

func (t *Task) Reassign(workerID string) error {
	if t.Status == TaskStatusFailed {
		return &ErrInvalidStatus{From: t.Status, To: TaskStatusAssigned}
	}
	if t.ReassignmentCount >= MaxReassignments {
		return &ErrReassignmentLimitExceeded{TaskID: t.ID, Count: t.ReassignmentCount}
	}
	t.Status = TaskStatusAssigned
	t.AssignedWorkerID = workerID
	t.ReassignmentCount++
	return nil
}

func (t *Task) Fail() error {
	if t.Status == TaskStatusFailed {
		return &ErrInvalidStatus{From: t.Status, To: TaskStatusFailed}
	}
	t.Status = TaskStatusFailed
	t.AssignedWorkerID = ""
	return nil
}

type TaskCreatedEvent struct {
	TaskID      string
	Description string
	ClientID    string
	City        string
}

type OutboxEvent struct {
	ID        string
	Subject   string
	Payload   []byte
	Published bool
}
