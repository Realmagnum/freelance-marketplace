# Requirements — Smart Task Reassignment

1. A freelancer rejection event initiates automated re-matching.
2. Candidate ranking uses average rating descending; equal ratings are broken by physical distance between freelancer and task location ascending (deterministic worker_id fallback).
3. The client receives a notification when a task is reassigned.
4. Maximum 3 reassignments per task; when the limit is reached or no candidate remains, task status becomes `failed` ("Failed").
5. Duplicate/stale events do not duplicate offers, reassignments, or notifications.
6. The workflow is documented with a Mermaid diagram.

Traceability: `PRODUCT.md`, `SECURITY.md`, `openspec/changes/smart-task-reassignment/`.
