# PRODUCT.md — Freelance Marketplace (Smart Task Reassignment)

Constitutional product specification. Every agent (architecture, implementation, verification, checker) treats this file as binding.

## 1. Vision & Target Users

- **Problem:** When a matched freelancer rejects a task offer on the Freelance Marketplace, the task stalls without a replacement, leaving clients waiting and requiring manual re-matching.
- **Target audience:** Clients posting freelance tasks and freelancers receiving/responding to automated task offers via the marketplace API.
- **Primary value:** Automated **Smart Task Reassignment** — an offer rejection automatically re-matches the task to the next best eligible freelancer (using physical distance as a tie-breaker on identical ratings), informs the client of every reassignment or terminal failure, and bounds reassignments to a strict maximum of 3 retries before marking the task `failed`.

## 2. Explicit Non-Goals (Scope Guard)

- No Web/SPA frontend or desktop UI (brownfield `api-only` Go microservices backend).
- No database engine migration (in-memory repositories with atomic in-process outbox remain the storage mechanism across services).
- No changes to closed worker-domain sub-services (`worker-profile`, `portfolio-service`, `verification-service`), `worker-facade`, `review-service`, `skill-analyzer`, or `config-service`.
- No manual client reassignment override or offer-acceptance workflow changes beyond the rejection/reassignment lifecycle.

## 3. Core Domain Invariants

1. **Single System-of-Record for Task State:** Only `task-service` owns and mutates `Task` (`status`, `assigned_worker_id`, `reassignment_count`, `rejected_worker_ids`).
2. **Exact Recursion Limit (`max = 3`):** A task starts at `reassignment_count = 0` (initial offer). Up to **3** reassignments (`reassignment_count` transitions `0 -> 1 -> 2 -> 3`) are permitted. On the 4th rejection (when `reassignment_count == 3`), no further re-matching is triggered: `task.status` transitions immediately to `"failed"` (`TaskStatusFailed`) and `reassignment_count` MUST NOT exceed `3`.
3. **Exclusion of Rejected Freelancers:** A freelancer who has already rejected an offer for a given task MUST never be selected again for that task.
4. **Deterministic Ranking & Geo Tie-Breaker:** Eligible candidates are ranked primarily by average rating descending; identical ratings (within floating-point epsilon `1e-9`) are broken by ascending physical Haversine distance (`km`) from the task city to the freelancer city via a single batch RPC (`GeoService.GetDistancesBatch`). Unknown/unresolvable cities MUST use worst-case fallback (never `0 km`) so they never beat a known closer freelancer.
5. **No Silent Dead-Ends:** Every terminal failure branch — including 0 eligible candidates on attempt #0 (initial match), 0 remaining candidates on reassignment #1..#3, and rejection #4 (limit exceeded) — MUST transition the task to `"failed"` and emit `task.failed` so the client is notified.
6. **Terminal & Monotonic Ordering Guards:** Once a task reaches `"failed"`, no late or replayed `match.found` or `match.failed` event may overwrite it. Stale events from an earlier attempt (`attempt < task.reassignment_count`) are ignored.
7. **Stakeholder Communication:** Every successful reassignment notifies both the newly selected freelancer (offer) and the client (`task_reassigned`). Every terminal failure notifies the client (`task_failed`).
8. **Idempotency & Retryability:** All NATS consumers enforce composite deduplication keys (`dedup_key`). Transient downstream RPC failures keep attempt state `pending` (retryable on redelivery) rather than permanently swallowing retries or falsely marking a task failed.
9. **Cached Immutable Analysis:** `SkillAnalyzer.AnalyzeText` output for a task's immutable description is cached on attempt #0 and reused on reassignment attempts #1..#3 without redundant upstream RPC calls.
10. **Transactional Outbox:** All domain events (`task.created`, `task.offer.rejected`, `match.found`, `match.failed`, `task.failed`) are persisted atomically with state mutations via the outbox pattern; use cases never publish directly to NATS.

## 4. Measurable Product & SLO Targets

*(Adapted for brownfield `api-only` Go microservices profile; UI targets are `null` in `.project/state.json`.)*

| Metric | Target | Verification |
|--------|--------|--------------|
| API P95 latency (`api-gateway` in-process HTTP handlers) | < 200 ms | Go handler benchmark / test timing |
| Test suite & build duration (`go build ./...` + `go test ./...`) | < 300 s | `go build ./...` & `go test ./...` |
| Deterministic architecture & state gates | 0 blocking findings | `npm run validate:arch`, `npm run openspec:validate`, `npm run validate:state` |
| Page load / console errors (`api-only`) | N/A (`null`) | Not applicable (`surface: "api-only"`) |
