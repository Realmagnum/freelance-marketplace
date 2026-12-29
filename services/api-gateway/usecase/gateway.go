package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sskorolev/freelance-marketplace/services/api-gateway/domain"
)

type TaskProvider interface {
	CreateTask(ctx context.Context, params domain.CreateTaskParams) (string, error)
	GetTask(ctx context.Context, taskID string) (*domain.Task, error)
	ListTasks(ctx context.Context, clientID string) ([]domain.Task, error)
}

type OfferMatcher interface {
	RejectOffer(ctx context.Context, taskID, workerID, reason string) (string, error)
}

type GatewayUseCase struct {
	tasks   TaskProvider
	matcher OfferMatcher
}

func NewGatewayUseCase(tasks TaskProvider, matcher OfferMatcher) *GatewayUseCase {
	return &GatewayUseCase{tasks: tasks, matcher: matcher}
}

func (uc *GatewayUseCase) CreateTask(ctx context.Context, params domain.CreateTaskParams) (string, error) {
	return uc.tasks.CreateTask(ctx, params)
}

func (uc *GatewayUseCase) GetTask(ctx context.Context, taskID string) (*domain.Task, error) {
	return uc.tasks.GetTask(ctx, taskID)
}

func (uc *GatewayUseCase) ListTasks(ctx context.Context, clientID string) ([]domain.Task, error) {
	return uc.tasks.ListTasks(ctx, clientID)
}

func (uc *GatewayUseCase) RejectOffer(ctx context.Context, params domain.RejectOfferParams) (string, error) {
	if strings.TrimSpace(params.TaskID) == "" || strings.TrimSpace(params.WorkerID) == "" {
		return "", fmt.Errorf("%w: task_id and worker_id are required", domain.ErrInvalidArgument)
	}
	if uc.matcher == nil {
		return "", errors.New("matching service is not configured")
	}
	return uc.matcher.RejectOffer(ctx, params.TaskID, params.WorkerID, params.Reason)
}
