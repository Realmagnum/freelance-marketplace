package domain

const (
	MatchStatusCompleted = "completed"
	MatchStatusPending   = "pending"
	MatchStatusFailed    = "failed"

	MaxReassignments int32 = 3
)

type MatchCandidate struct {
	WorkerID   string
	Name       string
	Score      float64
	CityID     string
	DistanceKm float64
}

type MatchResult struct {
	MatchID           string
	TaskID            string
	Candidates        []MatchCandidate
	RejectedWorkers   map[string]bool
	CurrentWorkerID   string
	CurrentOfferID    string
	Status            string
	ReassignmentCount int32
}

func (m *MatchResult) IsCompleted() bool {
	return m.Status == MatchStatusCompleted
}

func (m *MatchResult) IsTerminal() bool {
	return m.Status == MatchStatusFailed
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

func (m *MatchResult) NextCandidate() *MatchCandidate {
	for i := range m.Candidates {
		c := &m.Candidates[i]
		if m.RejectedWorkers[c.WorkerID] {
			continue
		}
		if c.WorkerID == m.CurrentWorkerID {
			continue
		}
		return c
	}
	return nil
}

func (m *MatchResult) Reject(workerID string) {
	if m.RejectedWorkers == nil {
		m.RejectedWorkers = make(map[string]bool)
	}
	if workerID != "" {
		m.RejectedWorkers[workerID] = true
	}
}

func (m *MatchResult) ApplyReassignment(next MatchCandidate, offerID string) {
	m.Reject(m.CurrentWorkerID)
	m.CurrentWorkerID = next.WorkerID
	m.CurrentOfferID = offerID
	m.ReassignmentCount++
	m.Status = MatchStatusCompleted
}

func (m *MatchResult) MarkFailed() {
	m.Reject(m.CurrentWorkerID)
	m.CurrentWorkerID = ""
	m.CurrentOfferID = ""
	m.Status = MatchStatusFailed
}

type TaskCreatedEvent struct {
	TaskID      string
	Description string
	ClientID    string
	City        string
}

type MatchFoundEvent struct {
	TaskID            string
	WorkerID          string
	WorkerName        string
	MatchID           string
	OfferID           string
	IsReassignment    bool
	ReassignmentCount int32
}

type OfferRejectedEvent struct {
	EventID  string
	TaskID   string
	WorkerID string
	Reason   string
}

type WorkerInfo struct {
	ID     string
	Name   string
	Skills []string
	CityID string
}

type CityPair struct {
	FromID string
	ToID   string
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
