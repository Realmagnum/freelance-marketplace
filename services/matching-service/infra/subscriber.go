package infra

import (
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"
	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
)

const (
	natsSubjectTaskCreated = "task.created"
	natsSubjectRejected    = "offer.rejected"
)

type natsTaskCreatedPayload struct {
	TaskID      string `json:"task_id"`
	Description string `json:"description"`
	ClientID    string `json:"client_id"`
	City        string `json:"city"`
}

type natsOfferRejectedPayload struct {
	EventID  string `json:"event_id"`
	TaskID   string `json:"task_id"`
	WorkerID string `json:"worker_id"`
	Reason   string `json:"reason"`
}

type TaskCreatedHandler interface {
	ProcessTaskCreated(taskID, description, city string)
}

type OfferRejectedHandler interface {
	HandleOfferRejected(event domain.OfferRejectedEvent)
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
			log.Printf("failed to unmarshal task.created: %v", err)
			return
		}
		handler.ProcessTaskCreated(payload.TaskID, payload.Description, payload.City)
	})
	if err != nil {
		return err
	}
	log.Printf("subscribed to NATS subject %s", natsSubjectTaskCreated)
	return nil
}

func (s *NATSSubscriber) SubscribeOfferRejected(handler OfferRejectedHandler) error {
	_, err := s.nc.Subscribe(natsSubjectRejected, func(msg *nats.Msg) {
		dispatchOfferRejected(msg.Data, handler)
	})
	if err != nil {
		return err
	}
	log.Printf("subscribed to NATS subject %s", natsSubjectRejected)
	return nil
}

func dispatchOfferRejected(data []byte, handler OfferRejectedHandler) {
	event, err := ParseOfferRejectedEvent(data)
	if err != nil {
		log.Printf("failed to unmarshal offer.rejected: %v", err)
		return
	}
	handler.HandleOfferRejected(event)
}

func ParseOfferRejectedEvent(data []byte) (domain.OfferRejectedEvent, error) {
	var raw natsOfferRejectedPayload
	if err := json.Unmarshal(data, &raw); err != nil {
		return domain.OfferRejectedEvent{}, err
	}
	return domain.OfferRejectedEvent{
		EventID:  raw.EventID,
		TaskID:   raw.TaskID,
		WorkerID: raw.WorkerID,
		Reason:   raw.Reason,
	}, nil
}

func ParseMatchFoundEvent(data []byte) (domain.MatchFoundEvent, error) {
	var raw struct {
		TaskID            string `json:"task_id"`
		WorkerID          string `json:"worker_id"`
		WorkerName        string `json:"worker_name"`
		MatchID           string `json:"match_id"`
		OfferID           string `json:"offer_id"`
		IsReassignment    bool   `json:"is_reassignment"`
		ReassignmentCount int32  `json:"reassignment_count"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return domain.MatchFoundEvent{}, err
	}
	return domain.MatchFoundEvent{
		TaskID:            raw.TaskID,
		WorkerID:          raw.WorkerID,
		WorkerName:        raw.WorkerName,
		MatchID:           raw.MatchID,
		OfferID:           raw.OfferID,
		IsReassignment:    raw.IsReassignment,
		ReassignmentCount: raw.ReassignmentCount,
	}, nil
}
