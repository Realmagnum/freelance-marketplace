# Capability: geo-distance-tiebreaking

## ADDED Requirements

### Requirement: Batch Physical Distance Tie-Breaker on Identical Ratings

When two or more eligible freelancers have identical average ratings (within `1e-9`), `matching-service` SHALL break ties by ascending physical distance (`km`) from the task city to each freelancer's city using a single `GeoService.GetDistancesBatch` RPC per match attempt.

#### Scenario: Closer freelancer wins identical rating tie via single batch RPC

- **WHEN** a task in `"moscow"` has tied top candidates `w1` (`city_id: "moscow"`, rating `4.67`) and `w5` (`city_id: "ekaterinburg"`, rating `4.67`)
- **THEN** `matching-service` calls `GeoService.GetDistancesBatch` once (never per-item `GetDistance`), receives `0 km` vs `~1417 km`, and ranks `w1` ahead of `w5`

#### Scenario: Unknown or unresolvable city never defaults to 0 km

- **WHEN** a tied candidate has an empty `city_id` or a city unknown to `geo-service`, while another tied candidate has a resolvable city distance
- **THEN** `matching-service` marks the unknown candidate as `distance_known = false` (sorting strictly after any known distance, never `0 km`) and selects the candidate with known distance

### Requirement: Canonical City Dictionary and Alias Resolution

`geo-service` SHALL resolve canonical city IDs (`moscow`, `spb`, `novosibirsk`, `kazan`, `ekaterinburg`) and case-insensitive English/Russian display-name aliases (e.g., `"Moscow"`, `"Saint Petersburg"`, `"Москва"`, `"Санкт-Петербург"`), while returning `NotFound` for unknown cities.

#### Scenario: Display name alias resolves identically to canonical ID

- **WHEN** `GetDistancesBatch` receives pair `("Saint Petersburg", "moscow")` or `("Москва", "spb")`
- **THEN** `geo-service` resolves both endpoints to canonical cities `"spb"` and `"moscow"` and returns the Haversine distance (~634 km)
