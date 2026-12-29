package domain

import "errors"

var ErrInvalidArgument = errors.New("invalid argument")

type Task struct {
	ID               string
	Description      string
	Status           string
	AssignedWorkerID string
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
