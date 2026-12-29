package domain

type MatchFoundEvent struct {
	TaskID     string
	WorkerID   string
	WorkerName string
	MatchID    string
}

type OfferRejectedEvent struct {
	TaskID            string
	ClientID          string
	WorkerID          string
	ReassignmentCount int32
}

type TaskFailedEvent struct {
	TaskID            string
	ClientID          string
	Reason            string
	ReassignmentCount int32
}
