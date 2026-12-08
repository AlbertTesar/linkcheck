package model

import (
	"encoding/json"
	"time"
)

type Status string

const (
	StatusOK       Status = "ok"
	StatusRedirect Status = "redirect"
	StatusBroken   Status = "broken"
	StatusError    Status = "error"
	StatusSkipped  Status = "skipped"
)

type Result struct {
	URL      string        `json:"url"`
	Status   Status        `json:"status"`
	Code     int           `json:"code,omitempty"`
	Depth    int           `json:"depth"`
	Chain    []string      `json:"chain,omitempty"`
	Message  string        `json:"message,omitempty"`
	Duration time.Duration `json:"-"`
}

// в json отдаем мс
type resultView struct {
	URL        string   `json:"url"`
	Status     Status   `json:"status"`
	Code       int      `json:"code,omitempty"`
	Depth      int      `json:"depth"`
	Chain      []string `json:"chain,omitempty"`
	Message    string   `json:"message,omitempty"`
	DurationMS float64  `json:"duration_ms"`
}

func (r Result) MarshalJSON() ([]byte, error) {
	return json.Marshal(resultView{
		URL:        r.URL,
		Status:     r.Status,
		Code:       r.Code,
		Depth:      r.Depth,
		Chain:      r.Chain,
		Message:    r.Message,
		DurationMS: float64(r.Duration.Nanoseconds()) / float64(time.Millisecond),
	})
}
