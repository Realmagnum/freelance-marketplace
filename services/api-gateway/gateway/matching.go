package gateway

import (
	"context"
	"fmt"

	matchingv1 "github.com/sskorolev/freelance-marketplace/gen/matching/v1"
)

type MatchingGateway struct {
	client matchingv1.MatchingServiceClient
}

func NewMatchingGateway(client matchingv1.MatchingServiceClient) *MatchingGateway {
	return &MatchingGateway{client: client}
}

func (g *MatchingGateway) RejectOffer(ctx context.Context, taskID, workerID, reason string) (string, error) {
	resp, err := g.client.RejectOffer(ctx, &matchingv1.RejectOfferRequest{
		TaskId:   taskID,
		WorkerId: workerID,
		Reason:   reason,
	})
	if err != nil {
		return "", err
	}
	if !resp.GetAccepted() {
		return "", fmt.Errorf("offer rejection was not accepted")
	}
	return resp.GetEventId(), nil
}
