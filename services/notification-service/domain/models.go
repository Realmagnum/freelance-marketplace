package domain

const (
	NotificationTypeOffer          = "task_offer"
	NotificationTypeTaskReassigned = "task_reassigned"
	NotificationTypeTaskFailed     = "task_failed"
)

type Notification struct {
	ID          string
	RecipientID string
	Type        string
	TaskID      string
	Title       string
	Body        string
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

type TaskFailedEvent struct {
	EventID           string
	TaskID            string
	ClientID          string
	Reason            string
	ReassignmentCount int32
	RejectedWorkerIDs []string
}
