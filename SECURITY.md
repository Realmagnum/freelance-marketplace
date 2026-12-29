# SECURITY.md — Freelance Marketplace (Smart Task Reassignment)

Constitutional threat model and security rules. Checked by `13-checker` and `12-verifier`.

## 1. Authentication & Authorization

- **Trusted Identity Source on Offer Rejection:** `POST /api/v1/tasks/{task_id}/reject` requires an authenticated `Authorization: Bearer <jwt>` token carrying the freelancer's `sub` claim (verified via HMAC-SHA256 using `JWT_SECRET` from environment).
- **Unauthenticated Requests:** Protected routes MUST return `401 Unauthorized` (never `404` or `200`) when the `Authorization` header is missing, malformed, or carries an invalid signature / empty `sub`.
- **Anti-Spoofing & Ownership Enforcement:**
  - `api-gateway` derives the rejecting `worker_id` exclusively from the verified JWT `sub` claim (never trusting an unverified request body `worker_id`). If the request body also supplies `worker_id` and it differs from `sub`, `api-gateway` returns `403 Forbidden`.
  - `task-service.RejectOffer` enforces server-side ownership: only the freelancer currently assigned to the task (`task.AssignedWorkerID == workerID`) may reject the offer. Any other caller receives `PermissionDenied` (`403 Forbidden` at `api-gateway`).
  - `GatewayService.RejectOffer` gRPC enforces the same Bearer token verification when authorization metadata is provided and rejects missing/mismatched identities (`Unauthenticated` / `PermissionDenied`).
- **Brownfield Compatibility:** Existing legacy read/create endpoints (`POST /api/v1/tasks`, `GET /api/v1/tasks`, `GET /api/v1/tasks/{task_id}`) retain backward-compatible contracts; `GET /health` is public.

## 2. Data & Secrets Hygiene

- **Secrets:** Never commit `.env`, `.ssh/`, private keys, or production JWT signing secrets. `JWT_SECRET` is injected via environment variable (with a clearly scoped non-production test/dev fallback only when unset locally, never containing real credentials).
- **Data Isolation:** Each microservice owns its own isolated store (`task_store`, `matching_store`, `notification_store`, `geo_store`). No direct cross-service store access.
- **Network Policy Compliance:** `worker-profile` (`:50055`), `portfolio-service` (`:50056`), and `verification-service` (`:50057`) are closed services protected by Kubernetes `NetworkPolicy` (`deploy/network-policies/closed-services.yaml`) allowing ingress ONLY from `worker-facade`. `matching-service` MUST access worker profiles and city IDs strictly through `worker-facade` (`:50054`).

## 3. Input Validation & Boundary Protection

- Validate all HTTP JSON bodies, path parameters (`task_id`), and gRPC request fields at service boundaries (`400 Bad Request` / `codes.InvalidArgument` on invalid or missing inputs; `404 Not Found` on missing task; `409 Conflict` / `codes.FailedPrecondition` on invalid state transitions such as rejecting an already failed or unassigned task).
- **Recursion & DoS Protection:** `reassignment_count` is strictly bounded to `<= 3` in `task-service` (system-of-record) and defended in depth in `matching-service` (`attempt > 3` rejected without invoking downstream RPCs), preventing infinite NATS reassignment loops.
- **Batch RPC Protection:** `matching-service` uses `GeoService.GetDistancesBatch` (single RPC with deduplicated city pairs) instead of per-candidate `GetDistance` loops, mitigating internal RPC amplification.
