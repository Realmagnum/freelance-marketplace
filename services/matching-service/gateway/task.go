package gateway

import (
	"context"

	taskv1 "github.com/sskorolev/freelance-marketplace/gen/task/v1"
)

type TaskGateway struct {
	client taskv1.TaskServiceClient
}

func NewTaskGateway(client taskv1.TaskServiceClient) *TaskGateway {
	return &TaskGateway{client: client}
}

func (g *TaskGateway) AssignWorker(ctx context.Context, taskID, workerID string) error {
	_, err := g.client.AssignWorker(ctx, &taskv1.AssignWorkerRequest{
		TaskId:   taskID,
		WorkerId: workerID,
	})
	return err
}

func (g *TaskGateway) ReassignTask(ctx context.Context, taskID, workerID string) error {
	_, err := g.client.ReassignTask(ctx, &taskv1.ReassignTaskRequest{
		TaskId:   taskID,
		WorkerId: workerID,
	})
	return err
}

func (g *TaskGateway) FailTask(ctx context.Context, taskID, reason string) error {
	_, err := g.client.FailTask(ctx, &taskv1.FailTaskRequest{
		TaskId: taskID,
		Reason: reason,
	})
	return err
}
