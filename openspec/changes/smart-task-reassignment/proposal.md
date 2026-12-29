# Proposal

## Why

Today, when a freelancer rejects a task offer, the task remains assigned to that freelancer and no next candidate is offered; the client is not informed. The Smart Task Reassignment feature closes this loop: rejection triggers automated re-matching with deterministic ranking, client notification, and a hard cap of three reassignments before marking the task failed so tasks never loop forever.

## What Changes

- Add `POST /api/v1/offers/reject` (and `GatewayService.RejectOffer`) so a freelancer can reject an offer; rejection emits `offer.rejected` through matching-service outbox.
- matching-service handles `offer.rejected` idempotently: excludes the rejecting worker, picks the next candidate from a cached ranked list, and re-offers.
- Ranking tie-break: equal average ratings are ordered by physical distance between freelancer city and task city ascending, then by worker_id ascending.
- Add task-service lifecycle RPCs (`AssignWorker`, `ReassignTask`, `FailTask`) and outbox events `task.reassigned` and `task.failed`; task status includes terminal `failed` ("Failed").
- Enforce maximum 3 reassignments; once reached or no candidate remains, task becomes `failed` and the client is notified.
- notification-service consumes `match.found`, `task.reassigned`, and `task.failed`; sends offers to freelancers, client notifications on reassignment/failure, with idempotent dedup.
- Add geo-service `ResolveCity` and use existing `GetDistancesBatch` in one batch call during matching.
- Document workflow with a Mermaid diagram (`docs/workflows/smart-task-reassignment.mmd`, also embedded in design).
- Security impact: new public rejection input is validated; state guard ensures only the current offer holder's rejection is honored; terminal `failed` blocks late events; events carry no secrets or PII (see `SECURITY.md`).

## Capabilities

### New Capabilities

- `task-reassignment`: rejection-triggered re-matching workflow, distance tie-break ranking, bounded reassignment count (max 3), and terminal failed status.
- `offer-notifications`: idempotent freelancer offer delivery and client notifications for reassignment and failure events.

### Modified Capabilities

<!-- None: no existing OpenSpec capabilities are present in this brownfield repository. -->

## Impact

Affected services: `api-gateway`, `matching-service`, `task-service`, `notification-service`, `geo-service`, `worker-facade`. Protos: `task`, `matching`, `geo`, `api-gateway`. Docs: `PRODUCT.md`, `SECURITY.md`, `docs/requirements.md`, `docs/architecture.md`, `docs/workflows/smart-task-reassignment.mmd`, `service-map.yaml` files. No new external dependencies.
