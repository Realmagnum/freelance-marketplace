package gateway

import (
	"context"

	geov1 "github.com/sskorolev/freelance-marketplace/gen/geo/v1"
)

type GeoGateway struct {
	client geov1.GeoServiceClient
}

func NewGeoGateway(client geov1.GeoServiceClient) *GeoGateway {
	return &GeoGateway{client: client}
}

func (g *GeoGateway) GetDistancesBatch(ctx context.Context, fromCity string, toCities []string) ([]float64, error) {
	pairs := make([]*geov1.DistancePair, len(toCities))
	for i, c := range toCities {
		pairs[i] = &geov1.DistancePair{
			CityFrom: fromCity,
			CityTo:   c,
		}
	}
	resp, err := g.client.GetDistancesBatch(ctx, &geov1.GetDistancesBatchRequest{Pairs: pairs})
	if err != nil {
		return nil, err
	}
	return resp.GetDistances(), nil
}
