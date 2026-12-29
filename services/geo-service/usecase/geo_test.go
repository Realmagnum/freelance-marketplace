package usecase_test

import (
	"math"
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/geo-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/geo-service/repository"
	"github.com/sskorolev/freelance-marketplace/services/geo-service/usecase"
)

// Covers EC-GEO-001: canonical IDs and English/Russian display-name aliases resolve identically.
func TestCanonicalAndAliasCityResolution(t *testing.T) {
	repo := repository.NewMemoryRepo()
	uc := usecase.NewGeoUseCase(repo)

	cases := []struct {
		input      string
		expectedID string
	}{
		{"moscow", "moscow"},
		{"Moscow", "moscow"},
		{"  Москва ", "moscow"},
		{"spb", "spb"},
		{"Saint Petersburg", "spb"},
		{"Санкт-Петербург", "spb"},
		{"novosibirsk", "novosibirsk"},
		{"Novosibirsk", "novosibirsk"},
		{"kazan", "kazan"},
		{"Казань", "kazan"},
		{"ekaterinburg", "ekaterinburg"},
		{"Yekaterinburg", "ekaterinburg"},
		{"Екатеринбург", "ekaterinburg"},
	}

	for _, tc := range cases {
		city, err := uc.GetCity(tc.input)
		if err != nil {
			t.Fatalf("GetCity(%q) returned unexpected error: %v", tc.input, err)
		}
		if city.ID != tc.expectedID {
			t.Errorf("GetCity(%q) = %q, want %q", tc.input, city.ID, tc.expectedID)
		}
	}
}

// Covers EC-GEO-002: GetDistancesBatch returns accurate ordered Haversine distances and errors on unknown cities (never 0).
func TestGetDistancesBatch_AccurateAndUnknownErrors(t *testing.T) {
	repo := repository.NewMemoryRepo()
	uc := usecase.NewGeoUseCase(repo)

	pairs := []domain.CityPair{
		{FromID: "moscow", ToID: "moscow"},
		{FromID: "Moscow", ToID: "ekaterinburg"},
		{FromID: "Saint Petersburg", ToID: "Москва"},
	}

	distances, err := uc.GetDistancesBatch(pairs)
	if err != nil {
		t.Fatalf("GetDistancesBatch returned unexpected error: %v", err)
	}
	if len(distances) != 3 {
		t.Fatalf("got %d distances, want 3", len(distances))
	}
	if distances[0] != 0 {
		t.Errorf("moscow->moscow distance = %f, want 0", distances[0])
	}
	if math.Abs(distances[1]-1416.7) > 25 {
		t.Errorf("moscow->ekaterinburg distance = %.2f km, want ~1417 km", distances[1])
	}
	if math.Abs(distances[2]-634.5) > 25 {
		t.Errorf("spb->moscow distance = %.2f km, want ~634 km", distances[2])
	}
	if !(distances[0] < distances[2] && distances[2] < distances[1]) {
		t.Errorf("expected moscow(0) < spb(%.1f) < ekaterinburg(%.1f)", distances[2], distances[1])
	}

	_, err = uc.GetDistancesBatch([]domain.CityPair{
		{FromID: "moscow", ToID: "unknown-city"},
	})
	if err == nil {
		t.Fatalf("expected error for unknown city, got nil")
	}
}
