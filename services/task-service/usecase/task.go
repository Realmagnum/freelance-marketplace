package usecase

import (
	"encoding/json"
	"log"

	"github.com/sskorolev/freelance-marketplace/services/task-service/domain"
)

const natsSubjectTaskCreated = "task.created"

type TaskRepository interface {
	NextID() string
	CreateWithEvent(task *domain.Task, subject string, payload []byte) error
	GetByID(id string) (*domain.Task, error)
	List(clientID string) ([]domain.Task, error)
	IncrementReassignmentCount(taskID string) (int32, error)
	SetStatusFailed(taskID string) error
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

func (uc *TaskUseCase) RejectTaskOffer(taskID, workerID string) (bool, error) {
	task, err := uc.repo.GetByID(taskID)
	if err != nil {
		return false, err
	}
	if task.Status != domain.TaskStatusOpen {
		return false, &domain.ErrInvalidStatus{From: task.Status, To: domain.TaskStatusAssigned}
	}

	count, err := uc.repo.IncrementReassignmentCount(taskID)
	if err != nil {
		return false, err
	}

	const maxReassignments = 3
	if count > maxReassignments {
		if err := uc.repo.SetStatusFailed(taskID); err != nil {
			return false, err
		}
		return false, nil
	}

	payload, err := json.Marshal(struct {
		TaskID      string `json:"task_id"`
		Description string `json:"description"`
		City        string `json:"city"`
		Count       int32  `json:"reassignment_count"`
	}{
		TaskID:      task.ID,
		Description: task.Description,
		City:        task.City,
		Count:       count,
	})
	if err != nil {
		return false, err
	}

	subject := "task.reassignment_requested.v1"
	if err := uc.repo.CreateWithEvent(task, subject, payload); err != nil {
		return false, err
	}
	return true, nil
}
