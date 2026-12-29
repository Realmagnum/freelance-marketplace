package infra

import (
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"
	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
)

const (
	natsSubjectTaskCreated   = "task.created"
	natsSubjectOfferRejected = "task.offer.rejected"
)

type natsTaskCreatedPayload struct {
	TaskID      string `json:"task_id"`
	Description string `json:"description"`
	ClientID    string `json:"client_id"`
	City        string `json:"city"`
}

type natsOfferRejectedPayload struct {
	EventID           string   `json:"event_id"`
	TaskID            string   `json:"task_id"`
	ClientID          string   `json:"client_id"`
	Description       string   `json:"description"`
	City              string   `json:"city"`
	RejectedWorkerID  string   `json:"rejected_worker_id"`
	RejectedWorkerIDs []string `json:"rejected_worker_ids"`
	ReassignmentCount int32    `json:"reassignment_count"`
	Reason            string   `json:"reason"`
}

type TaskCreatedHandler interface {
	ProcessTaskCreated(event domain.TaskCreatedEvent)
}

type OfferRejectedHandler interface {
	ProcessOfferRejected(event domain.OfferRejectedEvent)
}

type NATSSubscriber struct {
	nc *nats.Conn
}

func NewNATSSubscriber(nc *nats.Conn) *NATSSubscriber {
	return &NATSSubscriber{nc: nc}
}

func (s *NATSSubscriber) SubscribeTaskCreated(handler TaskCreatedHandler) error {
	_, err := s.nc.Subscribe(natsSubjectTaskCreated, func(msg *nats.Msg) {
		var payload natsTaskCreatedPayload
		if err := json.Unmarshal(msg.Data, &payload); err != nil {
			log.Printf("failed to unmarshal %s: %v", natsSubjectTaskCreated, err)
			return
		}
		handler.ProcessTaskCreated(domain.TaskCreatedEvent{
			TaskID:      payload.TaskID,
			Description: payload.Description,
			ClientID:    payload.ClientID,
			City:        payload.City,
		})
	})
	if err != nil {
		return err
	}
	log.Printf("subscribed to NATS subject %s", natsSubjectTaskCreated)
	return nil
}

func (s *NATSSubscriber) SubscribeOfferRejected(handler OfferRejectedHandler) error {
	_, err := s.nc.Subscribe(natsSubjectOfferRejected, func(msg *nats.Msg) {
		var payload natsOfferRejectedPayload
		if err := json.Unmarshal(msg.Data, &payload); err != nil {
			log.Printf("failed to unmarshal %s: %v", natsSubjectOfferRejected, err)
			return
		}
		handler.ProcessOfferRejected(domain.OfferRejectedEvent{
			EventID:           payload.EventID,
			TaskID:            payload.TaskID,
			ClientID:          payload.ClientID,
			Description:       payload.Description,
			City:              payload.City,
			RejectedWorkerID:  payload.RejectedWorkerID,
			RejectedWorkerIDs: payload.RejectedWorkerIDs,
			ReassignmentCount: payload.ReassignmentCount,
			Reason:            payload.Reason,
		})
	})
	if err != nil {
		return err
	}
	log.Printf("subscribed to NATS subject %s", natsSubjectOfferRejected)
	return nil
}

func ParseMatchFoundEvent(data []byte) (domain.MatchFoundEvent, error) {
	var raw struct {
		MatchID          string `json:"match_id"`
		TaskID           string `json:"task_id"`
		ClientID         string `json:"client_id"`
		WorkerID         string `json:"worker_id"`
		WorkerName       string `json:"worker_name"`
		Attempt          int32  `json:"attempt"`
		IsReassignment   bool   `json:"is_reassignment"`
		PreviousWorkerID string `json:"previous_worker_id"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return domain.MatchFoundEvent{}, err
	}
	return domain.MatchFoundEvent{
		MatchID:          raw.MatchID,
		TaskID:           raw.TaskID,
		ClientID:         raw.ClientID,
		WorkerID:         raw.WorkerID,
		WorkerName:       raw.WorkerName,
		Attempt:          raw.Attempt,
		IsReassignment:   raw.IsReassignment,
		PreviousWorkerID: raw.PreviousWorkerID,
	}, nil
}
