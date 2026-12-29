package gateway

import (
	"context"
	"fmt"

	geov1 "github.com/sskorolev/freelance-marketplace/gen/geo/v1"
	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type GeoGateway struct {
	client geov1.GeoServiceClient
}

func NewGeoGateway(client geov1.GeoServiceClient) *GeoGateway {
	return &GeoGateway{client: client}
}

func (g *GeoGateway) GetDistancesBatch(ctx context.Context, pairs []domain.CityPair) ([]domain.DistanceResult, error) {
	if len(pairs) == 0 {
		return nil, nil
	}

	protoPairs := make([]*geov1.DistancePair, 0, len(pairs))
	for _, p := range pairs {
		protoPairs = append(protoPairs, &geov1.DistancePair{
			CityFrom: p.From,
			CityTo:   p.To,
		})
	}

	resp, err := g.client.GetDistancesBatch(ctx, &geov1.GetDistancesBatchRequest{Pairs: protoPairs})
	if err == nil {
		distances := resp.GetDistances()
		if len(distances) != len(pairs) {
			return nil, fmt.Errorf("geo batch size mismatch: got %d distances for %d pairs", len(distances), len(pairs))
		}
		results := make([]domain.DistanceResult, len(distances))
		for i, km := range distances {
			results[i] = domain.DistanceResult{Km: km, Known: true}
		}
		return results, nil
	}

	// If a batch contains an unknown city, isolate unknown pairs with batch bisection
	// so valid pairs still receive accurate distances and unknown cities stay Known=false (never 0).
	if status.Code(err) == codes.NotFound {
		if len(pairs) == 1 {
			return []domain.DistanceResult{{Known: false}}, nil
		}
		mid := len(pairs) / 2
		left, leftErr := g.GetDistancesBatch(ctx, pairs[:mid])
		if leftErr != nil {
			return nil, leftErr
		}
		right, rightErr := g.GetDistancesBatch(ctx, pairs[mid:])
		if rightErr != nil {
			return nil, rightErr
		}
		return append(left, right...), nil
	}

	return nil, err
}
