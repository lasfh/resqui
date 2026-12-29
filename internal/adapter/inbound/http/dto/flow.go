package dto

import "github.com/lasfh/resqui/internal/domain/flow"

// FlowCapture é a representação JSON HTTP de uma regra de captura de variável em fluxo.
type FlowCapture struct {
	Var        string `json:"var"`
	From       string `json:"from"`
	Path       string `json:"path,omitempty"`
	QueryParam string `json:"queryParam,omitempty"`
}

// FlowStep é a representação JSON HTTP de um passo de fluxo.
type FlowStep struct {
	ID              string        `json:"id"`
	RequestID       string        `json:"requestId"`
	Name            string        `json:"name,omitempty"`
	Disabled        bool          `json:"disabled,omitempty"`
	Captures        []FlowCapture `json:"captures,omitempty"`
	ContinueOnError bool          `json:"continueOnError,omitempty"`
	DelayMS         int           `json:"delayMs,omitempty"`
}

// Flow é a representação JSON HTTP de um fluxo de requisições.
type Flow struct {
	ID           string     `json:"id"`
	CollectionID string     `json:"collectionId"`
	Name         string     `json:"name"`
	Description  string     `json:"description,omitempty"`
	Steps        []FlowStep `json:"steps"`
	Position     int        `json:"position"`
	CreatedAt    Timestamp  `json:"createdAt"`
	UpdatedAt    Timestamp  `json:"updatedAt"`
}

// Capture é a representação JSON HTTP do resultado de uma variável capturada.
type Capture struct {
	Var        string `json:"var"`
	Value      string `json:"value"`
	From       string `json:"from"`
	Path       string `json:"path,omitempty"`
	QueryParam string `json:"queryParam,omitempty"`
}

// FlowStepRun é a representação JSON HTTP de um passo de fluxo executado.
type FlowStepRun struct {
	StepID    string    `json:"stepId"`
	RequestID string    `json:"requestId"`
	Name      string    `json:"name"`
	Skipped   bool      `json:"skipped,omitempty"`
	Response  *Response `json:"response,omitempty"`
	Captured  []Capture `json:"captured,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// FlowRun é a representação JSON HTTP do relatório de execução de um fluxo.
type FlowRun struct {
	FlowID     string            `json:"flowId"`
	Name       string            `json:"name"`
	Steps      []FlowStepRun     `json:"steps"`
	Variables  map[string]string `json:"variables"`
	DurationMS float64           `json:"durationMs"`
	Error      string            `json:"error,omitempty"`
}

func FlowFromDomain(f *flow.Flow) *Flow {
	if f == nil {
		return nil
	}
	var steps []FlowStep
	if f.Steps != nil {
		steps = make([]FlowStep, len(f.Steps))
		for i, s := range f.Steps {
			var caps []FlowCapture
			if s.Captures != nil {
				caps = make([]FlowCapture, len(s.Captures))
				for j, c := range s.Captures {
					caps[j] = FlowCapture{Var: c.Var, From: c.From, Path: c.Path, QueryParam: c.QueryParam}
				}
			}
			steps[i] = FlowStep{
				ID: s.ID, RequestID: s.RequestID, Name: s.Name, Disabled: s.Disabled,
				Captures: caps, ContinueOnError: s.ContinueOnError, DelayMS: s.DelayMS,
			}
		}
	}
	return &Flow{
		ID: f.ID, CollectionID: f.CollectionID, Name: f.Name, Description: f.Description,
		Steps: steps, Position: f.Position, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
}

func FlowsFromDomain(src []*flow.Flow) []*Flow {
	if src == nil {
		return nil
	}
	out := make([]*Flow, len(src))
	for i, f := range src {
		out[i] = FlowFromDomain(f)
	}
	return out
}

func FlowToDomain(f Flow) flow.Flow {
	var steps []flow.FlowStep
	if f.Steps != nil {
		steps = make([]flow.FlowStep, len(f.Steps))
		for i, s := range f.Steps {
			var caps []flow.FlowCapture
			if s.Captures != nil {
				caps = make([]flow.FlowCapture, len(s.Captures))
				for j, c := range s.Captures {
					caps[j] = flow.FlowCapture{Var: c.Var, From: c.From, Path: c.Path, QueryParam: c.QueryParam}
				}
			}
			steps[i] = flow.FlowStep{
				ID: s.ID, RequestID: s.RequestID, Name: s.Name, Disabled: s.Disabled,
				Captures: caps, ContinueOnError: s.ContinueOnError, DelayMS: s.DelayMS,
			}
		}
	}
	return flow.Flow{
		ID: f.ID, CollectionID: f.CollectionID, Name: f.Name, Description: f.Description,
		Steps: steps, Position: f.Position, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
}

func FlowRunFromDomain(r *flow.FlowRun) *FlowRun {
	if r == nil {
		return nil
	}
	var steps []FlowStepRun
	if r.Steps != nil {
		steps = make([]FlowStepRun, len(r.Steps))
		for i, s := range r.Steps {
			var caps []Capture
			if s.Captured != nil {
				caps = make([]Capture, len(s.Captured))
				for j, c := range s.Captured {
					caps[j] = Capture{Var: c.Var, Value: c.Value, From: c.From, Path: c.Path, QueryParam: c.QueryParam}
				}
			}
			steps[i] = FlowStepRun{
				StepID: s.StepID, RequestID: s.RequestID, Name: s.Name, Skipped: s.Skipped,
				Response: ResponseFromDomain(s.Response), Captured: caps, Error: s.Error,
			}
		}
	}
	return &FlowRun{
		FlowID: r.FlowID, Name: r.Name, Steps: steps,
		Variables: r.Variables, DurationMS: r.DurationMS, Error: r.Error,
	}
}
