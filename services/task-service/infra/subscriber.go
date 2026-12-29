package infra

import (
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"
	"github.com/sskorolev/freelance-marketplace/services/task-service/domain"
)

const (
	natsSubjectMatchFound  = "match.found"
	natsSubjectMatchFailed = "match.failed"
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

type natsMatchFailedPayload struct {
	MatchID  string `json:"match_id"`
	TaskID   string `json:"task_id"`
	ClientID string `json:"client_id"`
	Attempt  int32  `json:"attempt"`
	Reason   string `json:"reason"`
}

type MatchEventHandler interface {
	HandleMatchFound(event domain.MatchFoundEvent)
	HandleMatchFailed(event domain.MatchFailedEvent)
}

type NATSSubscriber struct {
	nc *nats.Conn
}

func NewNATSSubscriber(nc *nats.Conn) *NATSSubscriber {
	return &NATSSubscriber{nc: nc}
}

func (s *NATSSubscriber) SubscribeMatchFound(handler MatchEventHandler) error {
	_, err := s.nc.Subscribe(natsSubjectMatchFound, func(msg *nats.Msg) {
		var payload natsMatchFoundPayload
		if err := json.Unmarshal(msg.Data, &payload); err != nil {
			log.Printf("task-service: failed to unmarshal %s: %v", natsSubjectMatchFound, err)
			return
		}
		handler.HandleMatchFound(domain.MatchFoundEvent{
			MatchID:          payload.MatchID,
			TaskID:           payload.TaskID,
			ClientID:         payload.ClientID,
			WorkerID:         payload.WorkerID,
			WorkerName:       payload.WorkerName,
			Attempt:          payload.Attempt,
			IsReassignment:   payload.IsReassignment,
			PreviousWorkerID: payload.PreviousWorkerID,
		})
	})
	if err != nil {
		return err
	}
	log.Printf("task-service: subscribed to NATS subject %s", natsSubjectMatchFound)
	return nil
}

func (s *NATSSubscriber) SubscribeMatchFailed(handler MatchEventHandler) error {
	_, err := s.nc.Subscribe(natsSubjectMatchFailed, func(msg *nats.Msg) {
		var payload natsMatchFailedPayload
		if err := json.Unmarshal(msg.Data, &payload); err != nil {
			log.Printf("task-service: failed to unmarshal %s: %v", natsSubjectMatchFailed, err)
			return
		}
		handler.HandleMatchFailed(domain.MatchFailedEvent{
			MatchID:  payload.MatchID,
			TaskID:   payload.TaskID,
			ClientID: payload.ClientID,
			Attempt:  payload.Attempt,
			Reason:   payload.Reason,
		})
	})
	if err != nil {
		return err
	}
	log.Printf("task-service: subscribed to NATS subject %s", natsSubjectMatchFailed)
	return nil
}
