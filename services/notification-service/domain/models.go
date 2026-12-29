package domain

const (
	NotificationTypeOffer          = "offer"
	NotificationTypeTaskReassigned = "task_reassigned"
	NotificationTypeTaskFailed     = "task_failed"
)

type MatchFoundEvent struct {
	TaskID            string
	WorkerID          string
	WorkerName        string
	MatchID           string
	OfferID           string
	IsReassignment    bool
	ReassignmentCount int32
}

type TaskReassignedEvent struct {
	EventID           string
	TaskID            string
	ClientID          string
	WorkerID          string
	OfferID           string
	ReassignmentCount int32
}

type TaskFailedEvent struct {
	EventID           string
	TaskID            string
	ClientID          string
	WorkerID          string
	Reason            string
	ReassignmentCount int32
}

type NotificationRecord struct {
	ID                string
	Type              string
	RecipientID       string
	TaskID            string
	WorkerID          string
	WorkerName        string
	OfferID           string
	MatchID           string
	ReassignmentCount int32
	Reason            string
	Title             string
	Message           string
}
