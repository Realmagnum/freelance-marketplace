package usecase

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/sskorolev/freelance-marketplace/services/task-service/domain"
)

const (
	natsSubjectTaskCreated    = "task.created"
	natsSubjectTaskReassigned = "task.reassigned"
	natsSubjectTaskFailed     = "task.failed"
)

type TaskRepository interface {
	NextID() string
	CreateWithEvent(task *domain.Task, subject string, payload []byte) error
	UpdateWithEvent(taskID string, mutate func(*domain.Task) error, subject string, payload func(*domain.Task) []byte) (*domain.Task, error)
	GetByID(id string) (*domain.Task, error)
	List(clientID string) ([]domain.Task, error)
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

	if err := uc.repo.CreateWithEvent(task, natsSubjectTaskCreated, payload); err != nil {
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

func (uc *TaskUseCase) AssignWorker(taskID, workerID string) (*domain.Task, error) {
	if taskID == "" || workerID == "" {
		return nil, fmt.Errorf("task_id and worker_id are required")
	}
	return uc.repo.UpdateWithEvent(taskID, func(t *domain.Task) error {
		return t.AssignWorker(workerID)
	}, "", nil)
}

func (uc *TaskUseCase) ReassignTask(taskID, workerID string) (*domain.Task, error) {
	if taskID == "" || workerID == "" {
		return nil, fmt.Errorf("task_id and worker_id are required")
	}
	return uc.repo.UpdateWithEvent(taskID, func(t *domain.Task) error {
		return t.Reassign(workerID)
	}, natsSubjectTaskReassigned, func(t *domain.Task) []byte {
		payload, err := json.Marshal(struct {
			EventID           string `json:"event_id"`
			TaskID            string `json:"task_id"`
			ClientID          string `json:"client_id"`
			WorkerID          string `json:"worker_id"`
			ReassignmentCount int32  `json:"reassignment_count"`
		}{
			EventID:           fmt.Sprintf("%s:%s:%d", natsSubjectTaskReassigned, t.ID, t.ReassignmentCount),
			TaskID:            t.ID,
			ClientID:          t.ClientID,
			WorkerID:          t.AssignedWorkerID,
			ReassignmentCount: t.ReassignmentCount,
		})
		if err != nil {
			log.Printf("task-service: failed to marshal task.reassigned: %v", err)
			return nil
		}
		return payload
	})
}

func (uc *TaskUseCase) FailTask(taskID, reason string) (*domain.Task, error) {
	if taskID == "" {
		return nil, fmt.Errorf("task_id is required")
	}
	return uc.repo.UpdateWithEvent(taskID, func(t *domain.Task) error {
		return t.Fail()
	}, natsSubjectTaskFailed, func(t *domain.Task) []byte {
		payload, err := json.Marshal(struct {
			EventID           string `json:"event_id"`
			TaskID            string `json:"task_id"`
			ClientID          string `json:"client_id"`
			Reason            string `json:"reason"`
			ReassignmentCount int32  `json:"reassignment_count"`
		}{
			EventID:           fmt.Sprintf("%s:%s", natsSubjectTaskFailed, t.ID),
			TaskID:            t.ID,
			ClientID:          t.ClientID,
			Reason:            reason,
			ReassignmentCount: t.ReassignmentCount,
		})
		if err != nil {
			log.Printf("task-service: failed to marshal task.failed: %v", err)
			return nil
		}
		return payload
	})
}
