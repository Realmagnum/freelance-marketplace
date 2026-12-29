package domain

const (
	MatchStatusCompleted = "completed"
	MatchStatusPending   = "pending"
	MatchStatusFailed    = "failed"

	MaxReassignments int32 = 3

	FailureReasonNoEligibleCandidates = "no_eligible_candidates"
	FailureReasonMaxReassignments     = "max_reassignments_exceeded"
)

type MatchCandidate struct {
	WorkerID      string
	Name          string
	Score         float64
	DistanceKm    float64
	DistanceKnown bool
}

type MatchResult struct {
	MatchID    string
	TaskID     string
	Attempt    int32
	Candidates []MatchCandidate
	Status     string
}

func (m *MatchResult) IsCompleted() bool {
	return m.Status == MatchStatusCompleted
}

func (m *MatchResult) IsTerminal() bool {
	return m.Status == MatchStatusCompleted || m.Status == MatchStatusFailed
}

func (m *MatchResult) BestCandidate() *MatchCandidate {
	if len(m.Candidates) == 0 {
		return nil
	}
	return &m.Candidates[0]
}

func (m *MatchResult) Complete(candidates []MatchCandidate) {
	m.Candidates = candidates
	m.Status = MatchStatusCompleted
}

type TaskCreatedEvent struct {
	TaskID      string
	Description string
	ClientID    string
	City        string
}

type OfferRejectedEvent struct {
	EventID           string
	TaskID            string
	ClientID          string
	Description       string
	City              string
	RejectedWorkerID  string
	RejectedWorkerIDs []string
	ReassignmentCount int32
	Reason            string
}

type MatchFoundEvent struct {
	MatchID          string
	TaskID           string
	ClientID         string
	WorkerID         string
	WorkerName       string
	Attempt          int32
	IsReassignment   bool
	PreviousWorkerID string
}

type MatchFailedEvent struct {
	MatchID  string
	TaskID   string
	ClientID string
	Attempt  int32
	Reason   string
}

type WorkerInfo struct {
	ID       string
	Name     string
	Skills   []string
	CityID   string
	CityName string
}

type CityPair struct {
	From string
	To   string
}

type DistanceResult struct {
	Km    float64
	Known bool
}

type AnalysisResult struct {
	Requirements []string
	Level        string
	Urgency      bool
	Category     string
	GenderPref   string
	City         string
}

func (a *AnalysisResult) HasRequirements() bool {
	return len(a.Requirements) > 0
}

type OutboxEvent struct {
	ID        string
	Subject   string
	Payload   []byte
	Published bool
}
