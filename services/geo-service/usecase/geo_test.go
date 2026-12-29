package usecase

import (
	"math"
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/geo-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/geo-service/repository"
)

func TestResolveCityCaseInsensitive(t *testing.T) {
	uc := NewGeoUseCase(repository.NewMemoryRepo())

	for _, name := range []string{"Moscow", "moscow", "  moscow  "} {
		city, err := uc.ResolveCity(name)
		if err != nil {
			t.Fatalf("ResolveCity(%q) unexpected error: %v", name, err)
		}
		if city.ID != "moscow" {
			t.Fatalf("ResolveCity(%q) = %q, want moscow", name, city.ID)
		}
	}

	city, err := uc.ResolveCity("saint petersburg")
	if err != nil {
		t.Fatalf("ResolveCity(saint petersburg) unexpected error: %v", err)
	}
	if city.ID != "spb" {
		t.Fatalf("ResolveCity(saint petersburg) = %q, want spb", city.ID)
	}

	if _, err := uc.ResolveCity("Atlantis"); err == nil {
		t.Fatal("ResolveCity(Atlantis) expected error")
	}
}

func TestGetDistancesBatch(t *testing.T) {
	uc := NewGeoUseCase(repository.NewMemoryRepo())

	distances, err := uc.GetDistancesBatch([]domain.CityPair{
		{FromID: "moscow", ToID: "moscow"},
		{FromID: "moscow", ToID: "spb"},
		{FromID: "kazan", ToID: "novosibirsk"},
	})
	if err != nil {
		t.Fatalf("GetDistancesBatch unexpected error: %v", err)
	}
	if len(distances) != 3 {
		t.Fatalf("got %d distances, want 3", len(distances))
	}
	if math.Abs(distances[0]) > 1e-9 {
		t.Fatalf("moscow->moscow distance = %v, want 0", distances[0])
	}
	if distances[1] <= 0 {
		t.Fatalf("moscow->spb distance = %v, want > 0", distances[1])
	}
	if distances[2] <= distances[1] {
		t.Fatalf("kazan->novosibirsk (%v) should be greater than moscow->spb (%v)", distances[2], distances[1])
	}
}
