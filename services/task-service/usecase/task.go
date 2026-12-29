package usecase

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/sskorolev/freelance-marketplace/services/task-service/domain"
)

const (
	NATSSubjectTaskCreated   = "task.created"
	NATSSubjectOfferRejected = "task.offer.rejected"
	NATSSubjectTaskFailed    = "task.failed"
)

type TaskRepository interface {
	NextID() string
	CreateWithEvent(task *domain.Task, subject string, payload []byte) error
	GetByID(id string) (*domain.Task, error)
	List(clientID string) ([]domain.Task, error)
	RejectOfferAtomic(
		taskID, workerID string,
		maxReassignments int32,
		buildRejected domain.OutboxEventBuilder,
		buildFailed domain.OutboxEventBuilder,
	) (domain.RejectOfferResult, error)
	ApplyMatchFound(dedupKey string, event domain.MatchFoundEvent) (bool, string)
	ApplyMatchFailed(
		dedupKey string,
		event domain.MatchFailedEvent,
		buildFailed domain.OutboxEventBuilder,
	) (bool, string, error)
}

type TaskUseCase struct {
	repo TaskRepository
}

func NewTaskUseCase(repo TaskRepository) *TaskUseCase {
	return &TaskUseCase{repo: repo}
}

func (uc *TaskUseCase) CreateTask(description, clientID, city string) (string, error) {
	taskID := uc.repo.NextID()

	task := &domain.Task{
		ID:          taskID,
		Description: description,
		ClientID:    clientID,
		City:        city,
		Status:      domain.TaskStatusOpen,
	}

	payload, err := json.Marshal(struct {
		TaskID      string `json:"task_id"`
		Description string `json:"description"`
		ClientID    string `json:"client_id"`
		City        string `json:"city"`
	}{
		TaskID:      taskID,
		Description: description,
		ClientID:    clientID,
		City:        city,
	})
	if err != nil {
		return "", err
	}

	if err := uc.repo.CreateWithEvent(task, NATSSubjectTaskCreated, payload); err != nil {
		return "", err
	}

	log.Printf("created task %s with outbox event", taskID)
	return taskID, nil
}

func (uc *TaskUseCase) GetTask(id string) (*domain.Task, error) {
	return uc.repo.GetByID(id)
}

func (uc *TaskUseCase) ListTasks(clientID string) ([]domain.Task, error) {
	return uc.repo.List(clientID)
}

func (uc *TaskUseCase) RejectOffer(taskID, workerID, reason string) (domain.RejectOfferResult, error) {
	if taskID == "" {
		return domain.RejectOfferResult{}, &domain.ErrInvalidArgument{Message: "task_id is required"}
	}
	if workerID == "" {
		return domain.RejectOfferResult{}, &domain.ErrInvalidArgument{Message: "worker_id is required"}
	}

	buildRejected := func(task domain.Task, eventID string) (string, []byte, error) {
		payload, err := json.Marshal(struct {
			EventID           string   `json:"event_id"`
			TaskID            string   `json:"task_id"`
			ClientID          string   `json:"client_id"`
			Description       string   `json:"description"`
			City              string   `json:"city"`
			RejectedWorkerID  string   `json:"rejected_worker_id"`
			RejectedWorkerIDs []string `json:"rejected_worker_ids"`
			ReassignmentCount int32    `json:"reassignment_count"`
			Reason            string   `json:"reason"`
		}{
			EventID:           eventID,
			TaskID:            task.ID,
			ClientID:          task.ClientID,
			Description:       task.Description,
			City:              task.City,
			RejectedWorkerID:  workerID,
			RejectedWorkerIDs: task.RejectedWorkerIDs,
			ReassignmentCount: task.ReassignmentCount,
			Reason:            reason,
		})
		return NATSSubjectOfferRejected, payload, err
	}

	buildFailed := func(task domain.Task, eventID string) (string, []byte, error) {
		return marshalTaskFailedEvent(task, eventID, domain.FailureReasonMaxReassignments)
	}

	res, err := uc.repo.RejectOfferAtomic(taskID, workerID, domain.MaxReassignments, buildRejected, buildFailed)
	if err != nil {
		return domain.RejectOfferResult{}, err
	}

	if res.ReassignmentTriggered {
		log.Printf("offer rejected for task %s by worker %s -> reassignment %d/%d triggered",
			taskID, workerID, res.ReassignmentCount, domain.MaxReassignments)
	} else {
		log.Printf("offer rejected for task %s by worker %s -> max reassignments (%d) exceeded, status=failed",
			taskID, workerID, domain.MaxReassignments)
	}
	return res, nil
}

func (uc *TaskUseCase) HandleMatchFound(event domain.MatchFoundEvent) {
	dedupKey := matchFoundDedupKey(event)
	applied, skipReason := uc.repo.ApplyMatchFound(dedupKey, event)
	if !applied {
		log.Printf("ignored match.found for task %s (match_id=%s, attempt=%d): %s",
			event.TaskID, event.MatchID, event.Attempt, skipReason)
		return
	}
	log.Printf("assigned worker %s to task %s (attempt=%d)", event.WorkerID, event.TaskID, event.Attempt)
}

func (uc *TaskUseCase) HandleMatchFailed(event domain.MatchFailedEvent) {
	dedupKey := matchFailedDedupKey(event)
	failReason := event.Reason
	if failReason == "" {
		failReason = "matching_failed"
	}

	applied, skipReason, err := uc.repo.ApplyMatchFailed(dedupKey, event, func(task domain.Task, eventID string) (string, []byte, error) {
		return marshalTaskFailedEvent(task, eventID, failReason)
	})
	if err != nil {
		log.Printf("failed to apply match.failed for task %s: %v", event.TaskID, err)
		return
	}
	if !applied {
		log.Printf("ignored match.failed for task %s (match_id=%s, attempt=%d): %s",
			event.TaskID, event.MatchID, event.Attempt, skipReason)
		return
	}
	log.Printf("task %s marked failed after match.failed (attempt=%d, reason=%s)",
		event.TaskID, event.Attempt, failReason)
}

func marshalTaskFailedEvent(task domain.Task, eventID, reason string) (string, []byte, error) {
	payload, err := json.Marshal(struct {
		EventID           string   `json:"event_id"`
		TaskID            string   `json:"task_id"`
		ClientID          string   `json:"client_id"`
		Reason            string   `json:"reason"`
		ReassignmentCount int32    `json:"reassignment_count"`
		RejectedWorkerIDs []string `json:"rejected_worker_ids"`
	}{
		EventID:           eventID,
		TaskID:            task.ID,
		ClientID:          task.ClientID,
		Reason:            reason,
		ReassignmentCount: task.ReassignmentCount,
		RejectedWorkerIDs: task.RejectedWorkerIDs,
	})
	return NATSSubjectTaskFailed, payload, err
}

func matchFoundDedupKey(event domain.MatchFoundEvent) string {
	if event.MatchID != "" {
		return "match.found:" + event.MatchID
	}
	return fmt.Sprintf("match.found:%s:%d", event.TaskID, event.Attempt)
}

func matchFailedDedupKey(event domain.MatchFailedEvent) string {
	if event.MatchID != "" {
		return "match.failed:" + event.MatchID
	}
	return fmt.Sprintf("match.failed:%s:%d", event.TaskID, event.Attempt)
}
