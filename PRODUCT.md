# Freelance Marketplace — Product Specification

## Overview
A microservices-based freelance marketplace where clients post tasks, `matching-service` ranks and assigns qualified freelancers, and `notification-service` delivers offers and status updates.

## Core Capabilities
- **Task Management (`task-service`, `api-gateway`)**: Clients create tasks with descriptions and cities; tasks transition through `open` -> `assigned` -> `failed` (terminal).
- **Automated Matching (`matching-service`, `skill-analyzer`, `worker-facade`, `review-service`, `geo-service`)**: Extracts required skills, searches workers, fetches ratings, and ranks candidates.
- **Smart Task Reassignment**:
  - When a freelancer rejects an offer (`RejectOffer`), `task-service` increments `reassignment_count` and triggers automated re-matching up to a maximum of 3 reassignments.
  - `matching-service` excludes previously rejected workers, ranks candidates by `average_rating` descending, and uses physical distance from `geo-service.GetDistancesBatch` (ascending) as a tie-breaker when ratings are identical.
  - `notification-service` notifies the client whenever a task is reassigned or fails after exhausting 3 reassignments.
