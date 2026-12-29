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

func (g *GeoGateway) GetDistance(ctx context.Context, cityFrom, cityTo string) (float64, error) {
	resp, err := g.client.GetDistance(ctx, &geov1.GetDistanceRequest{
		CityFrom: cityFrom,
		CityTo:   cityTo,
	})
	if err != nil {
		return 0, err
	}
	return resp.GetDistanceKm(), nil
}
