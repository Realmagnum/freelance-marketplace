# SECURITY.md

## Scope

Public entry points in this repository: `api-gateway` HTTP on `:8080` (`/api/v1/*`) and internal gRPC services on the cluster network. NATS is the internal event bus.

## Trust boundaries

- **Public HTTP boundary (`api-gateway`):** request bodies are untrusted. `POST /api/v1/offers/reject` validates `task_id` and `worker_id` as non-empty strings and rejects malformed JSON with `400`. Existing endpoints follow the same pattern.
- **Internal gRPC boundary:** services trust peer calls within the cluster network; ports are not exposed publicly (see `deploy/network-policies/closed-services.yaml`).
- **Event boundary (NATS):** event payloads carry identifiers and workflow metadata only — no secrets, passwords, tokens, emails, or phone numbers.

## Threat model for Smart Task Reassignment

| Threat | Mitigation |
|--------|------------|
| Spoofed or arbitrary worker rejection to disrupt a task | State guard: a rejection only applies when `worker_id` matches the currently offered worker for that task and the task match is not terminal. Stale or unknown-worker rejections are ignored. |
| Replay / duplicate rejection causing unbounded reassignments | Deterministic `event_id` (`offer.rejected:<task_id>:<worker_id>`) and consumer dedup; plus recursion limit of 3 enforced in both `task-service` domain and `matching-service`. |
| Late rejection resurrecting a failed task (zombie transition) | Terminal `failed` status blocks further transitions; match status terminal guard ignores late events. |
| Event storm exhausting candidates or leaking internal data | Reassignment candidates are cached at first match; no extra analysis calls per retry; payloads contain only task/worker/city/offer identifiers. |
| Client receives misleading state | Client notification is emitted only after task-service persists the reassignment (`task.reassigned`) or failure (`task.failed`). |
| Distance lookup failure giving unknown-city worker unfair rank | Missing/unknown city distance is treated as `+Inf` (ranked after known distances), never `0`. |

## Secrets and configuration

No secrets are committed. Service addresses and `NATS_URL` come from environment variables with localhost defaults. No authentication tokens are stored or logged.
