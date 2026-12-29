package infra

import (
	"encoding/json"
	"log"

	"github.com/nats-io/nats.go"
	"github.com/sskorolev/freelance-marketplace/services/notification-service/domain"
)

const (
	natsSubjectMatchFound     = "match.found"
	natsSubjectTaskReassigned = "task.reassigned"
	natsSubjectTaskFailed     = "task.failed"
)

type natsMatchFoundPayload struct {
	TaskID            string `json:"task_id"`
	WorkerID          string `json:"worker_id"`
	WorkerName        string `json:"worker_name"`
	MatchID           string `json:"match_id"`
	OfferID           string `json:"offer_id"`
	IsReassignment    bool   `json:"is_reassignment"`
	ReassignmentCount int32  `json:"reassignment_count"`
}

type natsTaskReassignedPayload struct {
	EventID           string `json:"event_id"`
	TaskID            string `json:"task_id"`
	ClientID          string `json:"client_id"`
	WorkerID          string `json:"worker_id"`
	OfferID           string `json:"offer_id"`
	ReassignmentCount int32  `json:"reassignment_count"`
}

type natsTaskFailedPayload struct {
	EventID           string `json:"event_id"`
	TaskID            string `json:"task_id"`
	ClientID          string `json:"client_id"`
	WorkerID          string `json:"worker_id"`
	Reason            string `json:"reason"`
	ReassignmentCount int32  `json:"reassignment_count"`
}

type MatchFoundHandler interface {
	HandleMatchFound(event domain.MatchFoundEvent)
}

type TaskReassignedHandler interface {
	HandleTaskReassigned(event domain.TaskReassignedEvent)
}

type TaskFailedHandler interface {
	HandleTaskFailed(event domain.TaskFailedEvent)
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
			log.Printf("failed to unmarshal match.found: %v", err)
			return
		}
		handler.HandleMatchFound(domain.MatchFoundEvent{
			TaskID:            payload.TaskID,
			WorkerID:          payload.WorkerID,
			WorkerName:        payload.WorkerName,
			MatchID:           payload.MatchID,
			OfferID:           payload.OfferID,
			IsReassignment:    payload.IsReassignment,
			ReassignmentCount: payload.ReassignmentCount,
		})
	})
	if err != nil {
		return err
	}
	log.Printf("subscribed to NATS subject %s", natsSubjectMatchFound)
	return nil
}

func (s *NATSSubscriber) SubscribeTaskReassigned(handler TaskReassignedHandler) error {
	_, err := s.nc.Subscribe(natsSubjectTaskReassigned, func(msg *nats.Msg) {
		var payload natsTaskReassignedPayload
		if err := json.Unmarshal(msg.Data, &payload); err != nil {
			log.Printf("failed to unmarshal task.reassigned: %v", err)
			return
		}
		handler.HandleTaskReassigned(domain.TaskReassignedEvent{
			EventID:           payload.EventID,
			TaskID:            payload.TaskID,
			ClientID:          payload.ClientID,
			WorkerID:          payload.WorkerID,
			OfferID:           payload.OfferID,
			ReassignmentCount: payload.ReassignmentCount,
		})
	})
	if err != nil {
		return err
	}
	log.Printf("subscribed to NATS subject %s", natsSubjectTaskReassigned)
	return nil
}

func (s *NATSSubscriber) SubscribeTaskFailed(handler TaskFailedHandler) error {
	_, err := s.nc.Subscribe(natsSubjectTaskFailed, func(msg *nats.Msg) {
		var payload natsTaskFailedPayload
		if err := json.Unmarshal(msg.Data, &payload); err != nil {
			log.Printf("failed to unmarshal task.failed: %v", err)
			return
		}
		handler.HandleTaskFailed(domain.TaskFailedEvent{
			EventID:           payload.EventID,
			TaskID:            payload.TaskID,
			ClientID:          payload.ClientID,
			WorkerID:          payload.WorkerID,
			Reason:            payload.Reason,
			ReassignmentCount: payload.ReassignmentCount,
		})
	})
	if err != nil {
		return err
	}
	log.Printf("subscribed to NATS subject %s", natsSubjectTaskFailed)
	return nil
}
