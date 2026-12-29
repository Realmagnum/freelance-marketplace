package repository

import (
	"fmt"
	"strings"

	"github.com/sskorolev/freelance-marketplace/services/geo-service/domain"
)

type MemoryRepo struct {
	cities  map[string]domain.City
	aliases map[string]string
	regions map[string]domain.Region
}

func NewMemoryRepo() *MemoryRepo {
	cities := map[string]domain.City{
		"moscow": {
			ID: "moscow", Name: "Moscow", RegionID: "moscow_region",
			Lat: 55.7558, Lon: 37.6173, Timezone: "Europe/Moscow",
		},
		"spb": {
			ID: "spb", Name: "Saint Petersburg", RegionID: "leningrad_region",
			Lat: 59.9343, Lon: 30.3351, Timezone: "Europe/Moscow",
		},
		"novosibirsk": {
			ID: "novosibirsk", Name: "Novosibirsk", RegionID: "novosibirsk_region",
			Lat: 55.0084, Lon: 82.9357, Timezone: "Asia/Novosibirsk",
		},
		"kazan": {
			ID: "kazan", Name: "Kazan", RegionID: "tatarstan",
			Lat: 55.7887, Lon: 49.1221, Timezone: "Europe/Moscow",
		},
		"ekaterinburg": {
			ID: "ekaterinburg", Name: "Ekaterinburg", RegionID: "sverdlovsk_region",
			Lat: 56.8389, Lon: 60.6057, Timezone: "Asia/Yekaterinburg",
		},
	}

	aliases := map[string]string{
		"moscow":           "moscow",
		"москва":           "moscow",
		"spb":              "spb",
		"saint petersburg": "spb",
		"st petersburg":    "spb",
		"st. petersburg":   "spb",
		"санкт-петербург":  "spb",
		"спб":              "spb",
		"novosibirsk":      "novosibirsk",
		"новосибирск":      "novosibirsk",
		"kazan":            "kazan",
		"казань":           "kazan",
		"ekaterinburg":     "ekaterinburg",
		"yekaterinburg":    "ekaterinburg",
		"екатеринбург":     "ekaterinburg",
	}

	regions := map[string]domain.Region{
		"moscow_region":      {ID: "moscow_region", Name: "Moscow Region", Timezone: "Europe/Moscow"},
		"leningrad_region":   {ID: "leningrad_region", Name: "Leningrad Region", Timezone: "Europe/Moscow"},
		"novosibirsk_region": {ID: "novosibirsk_region", Name: "Novosibirsk Region", Timezone: "Asia/Novosibirsk"},
		"tatarstan":          {ID: "tatarstan", Name: "Republic of Tatarstan", Timezone: "Europe/Moscow"},
		"sverdlovsk_region":  {ID: "sverdlovsk_region", Name: "Sverdlovsk Region", Timezone: "Asia/Yekaterinburg"},
	}

	return &MemoryRepo{cities: cities, aliases: aliases, regions: regions}
}

func (r *MemoryRepo) GetCity(id string) (*domain.City, error) {
	if city, ok := r.cities[id]; ok {
		return &city, nil
	}
	normalized := strings.ToLower(strings.TrimSpace(id))
	if canonicalID, ok := r.aliases[normalized]; ok {
		city := r.cities[canonicalID]
		return &city, nil
	}
	return nil, fmt.Errorf("city %q not found", id)
}

func (r *MemoryRepo) GetRegion(id string) (*domain.Region, error) {
	region, ok := r.regions[id]
	if !ok {
		return nil, fmt.Errorf("region %q not found", id)
	}
	return &region, nil
}
