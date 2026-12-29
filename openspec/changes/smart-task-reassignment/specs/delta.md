# Delta specs — Smart Task Reassignment

## task-service
### ADDED Requirements
- RejectTaskOffer RPC transitions open tasks; increments ReassignmentCount; emits task.reassignment_requested.v1 when count < 3.
- Terminal guard: when ReassignmentCount >= 3, task becomes failed and no event is emitted.

#### Scenario: rejection at count 2 → reassigned
Given task status=open and ReassignmentCount=2
When RejectTaskOffer is called
Then ReassignmentCount=3 and status=assigned and outbox event emitted

#### Scenario: rejection at count 3 → failed
Given task status=open and ReassignmentCount=3
When RejectTaskOffer is called
Then status=failed and no outbox event

## matching-service
### ADDED Requirements
- Subscriber for task.reassignment_requested.v1 triggers ProcessTaskReassignment.
- RankCandidates orders by rating desc, then distance asc (Haversine) when ratings equal.
- Geo error fallback: keep rating-only order.

#### Scenario: identical ratings → nearest wins
Given two candidates with rating 4.8 and distances 12.0 and 5.0
When RankCandidates runs
Then the 5.0 km candidate is first

#### Scenario: geo error → rating-only fallback
Given geo-service returns error
When RankCandidates runs
Then original rating order is preserved

## notification-service
### ADDED Requirements
- Existing match.found consumer dedups by match_id and sends client notification "Task reassigned".

#### Scenario: duplicate match.found → single notification
Given two identical match.found events
When HandleMatchFound is called twice
Then only one notification is sent
