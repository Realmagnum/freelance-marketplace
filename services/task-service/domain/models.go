package domain

import "fmt"

const (
	TaskStatusOpen     = "open"
	TaskStatusAssigned = "assigned"
	TaskStatusFailed   = "failed"

	MaxReassignments int32 = 3

	FailureReasonMaxReassignments = "max_reassignments_exceeded"
)

type ErrInvalidStatus struct {
	From string
	To   string
}

func (e *ErrInvalidStatus) Error() string {
	return fmt.Sprintf("invalid task status transition from %q to %q", e.From, e.To)
}

type ErrNotFound struct {
	TaskID string
}

func (e *ErrNotFound) Error() string {
	return fmt.Sprintf("task %s not found", e.TaskID)
}

type ErrWorkerMismatch struct {
	TaskID   string
	Expected string
	Actual   string
}

func (e *ErrWorkerMismatch) Error() string {
	return fmt.Sprintf("worker %q is not assigned to task %s", e.Actual, e.TaskID)
}

type ErrInvalidArgument struct {
	Message string
}

func (e *ErrInvalidArgument) Error() string {
	return e.Message
}

type Task struct {
	ID                string
	Description       string
	ClientID          string
	City              string
	Status            string
	AssignedWorkerID  string
	ReassignmentCount int32
	RejectedWorkerIDs []string
}

func (t *Task) IsOpen() bool {
	return t.Status == TaskStatusOpen
}

func (t *Task) IsFailed() bool {
	return t.Status == TaskStatusFailed
}

func (t *Task) HasRejected(workerID string) bool {
	for _, id := range t.RejectedWorkerIDs {
		if id == workerID {
			return true
		}
	}
	return false
}

func (t *Task) Assign() error {
	if t.Status != TaskStatusOpen {
		return &ErrInvalidStatus{From: t.Status, To: TaskStatusAssigned}
	}
	t.Status = TaskStatusAssigned
	return nil
}

type RejectOfferResult struct {
	TaskID                string
	Status                string
	ReassignmentCount     int32
	ReassignmentTriggered bool
}

type TaskCreatedEvent struct {
	TaskID      string
	Description string
	ClientID    string
	City        string
}

type OfferRejectedEvent struct {
	EventID           string
	TaskID            string
	ClientID          string
	Description       string
	City              string
	RejectedWorkerID  string
	RejectedWorkerIDs []string
	ReassignmentCount int32
	Reason            string
}

type TaskFailedEvent struct {
	EventID           string
	TaskID            string
	ClientID          string
	Reason            string
	ReassignmentCount int32
	RejectedWorkerIDs []string
}

type MatchFoundEvent struct {
	MatchID          string
	TaskID           string
	ClientID         string
	WorkerID         string
	WorkerName       string
	Attempt          int32
	IsReassignment   bool
	PreviousWorkerID string
}

type MatchFailedEvent struct {
	MatchID  string
	TaskID   string
	ClientID string
	Attempt  int32
	Reason   string
}

type OutboxEventBuilder func(task Task, eventID string) (subject string, payload []byte, err error)

type OutboxEvent struct {
	ID        string
	Subject   string
	Payload   []byte
	Published bool
}
