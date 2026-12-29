package domain

type Task struct {
	ID                string
	Description       string
	Status            string
	AssignedWorkerID  string
	ReassignmentCount int32
}

type CreateTaskParams struct {
	Description string
	ClientID    string
	City        string
}

type RejectOfferParams struct {
	TaskID   string
	WorkerID string
	Reason   string
}

type RejectOfferResult struct {
	TaskID                string
	Status                string
	ReassignmentCount     int32
	ReassignmentTriggered bool
}
