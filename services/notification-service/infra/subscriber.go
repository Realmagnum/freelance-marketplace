package infra

import (
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"
	"github.com/sskorolev/freelance-marketplace/services/notification-service/domain"
)

const (
	natsSubjectMatchFound = "match.found"
	natsSubjectTaskFailed = "task.failed"
)

type natsMatchFoundPayload struct {
	MatchID          string `json:"match_id"`
	TaskID           string `json:"task_id"`
	ClientID         string `json:"client_id"`
	WorkerID         string `json:"worker_id"`
	WorkerName       string `json:"worker_name"`
	Attempt          int32  `json:"attempt"`
	IsReassignment   bool   `json:"is_reassignment"`
	PreviousWorkerID string `json:"previous_worker_id"`
}

type natsTaskFailedPayload struct {
	EventID           string   `json:"event_id"`
	TaskID            string   `json:"task_id"`
	ClientID          string   `json:"client_id"`
	Reason            string   `json:"reason"`
	ReassignmentCount int32    `json:"reassignment_count"`
	RejectedWorkerIDs []string `json:"rejected_worker_ids"`
}

type MatchFoundHandler interface {
	HandleMatchFound(event domain.MatchFoundEvent) error
}

type TaskFailedHandler interface {
	HandleTaskFailed(event domain.TaskFailedEvent) error
}

type NATSSubscriber struct {
	nc *nats.Conn
}

func NewNATSSubscriber(nc *nats.Conn) *NATSSubscriber {
	return &NATSSubscriber{nc: nc}
}

func (s *NATSSubscriber) SubscribeMatchFound(handler MatchFoundHandler) error {
	_, err := s.nc.Subscribe(natsSubjectMatchFound, func(msg *nats.Msg) {
		var payload natsMatchFoundPayload
		if err := json.Unmarshal(msg.Data, &payload); err != nil {
			log.Printf("failed to unmarshal %s: %v", natsSubjectMatchFound, err)
			return
		}
		if err := handler.HandleMatchFound(domain.MatchFoundEvent{
			MatchID:          payload.MatchID,
			TaskID:           payload.TaskID,
			ClientID:         payload.ClientID,
			WorkerID:         payload.WorkerID,
			WorkerName:       payload.WorkerName,
			Attempt:          payload.Attempt,
			IsReassignment:   payload.IsReassignment,
			PreviousWorkerID: payload.PreviousWorkerID,
		}); err != nil {
			log.Printf("failed to handle %s for task %s: %v", natsSubjectMatchFound, payload.TaskID, err)
		}
	})
	if err != nil {
		return err
	}
	log.Printf("subscribed to NATS subject %s", natsSubjectMatchFound)
	return nil
}

func (s *NATSSubscriber) SubscribeTaskFailed(handler TaskFailedHandler) error {
	_, err := s.nc.Subscribe(natsSubjectTaskFailed, func(msg *nats.Msg) {
		var payload natsTaskFailedPayload
		if err := json.Unmarshal(msg.Data, &payload); err != nil {
			log.Printf("failed to unmarshal %s: %v", natsSubjectTaskFailed, err)
			return
		}
		if err := handler.HandleTaskFailed(domain.TaskFailedEvent{
			EventID:           payload.EventID,
			TaskID:            payload.TaskID,
			ClientID:          payload.ClientID,
			Reason:            payload.Reason,
			ReassignmentCount: payload.ReassignmentCount,
			RejectedWorkerIDs: payload.RejectedWorkerIDs,
		}); err != nil {
			log.Printf("failed to handle %s for task %s: %v", natsSubjectTaskFailed, payload.TaskID, err)
		}
	})
	if err != nil {
		return err
	}
	log.Printf("subscribed to NATS subject %s", natsSubjectTaskFailed)
	return nil
}
