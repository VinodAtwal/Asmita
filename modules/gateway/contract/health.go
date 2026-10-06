package contract

import (
	"context"
	"sync"
	"time"
)

type Kind string

const (
	KindSubsystem  Kind = "subsystem"
	KindDependency Kind = "dependency"
)

type Status string

const (
	StatusPass     Status = "pass"
	StatusDegraded Status = "degraded"
	StatusFail     Status = "fail"
	StatusOK       Status = "ok"
	StatusDown     Status = "down"
)

type Result struct {
	Status Status
	Detail string
}

type Checker interface {
	Name() string
	Kind() Kind
	Critical() bool
	Check(ctx context.Context) Result
}

type CheckResult struct {
	Name      string `json:"name"`
	Kind      Kind   `json:"kind"`
	Status    Status `json:"status"`
	Critical  bool   `json:"critical"`
	LatencyMs int64  `json:"latencyMs"`
	Detail    string `json:"detail,omitempty"`
}

type Report struct {
	Status        Status        `json:"status"`
	UptimeSeconds int64         `json:"uptimeSeconds"`
	Checks        []CheckResult `json:"checks"`
}

type Registry struct {
	mu       sync.RWMutex
	checkers []Checker
}

func NewRegistry() *Registry {
	return &Registry{}
}

func (r *Registry) Register(c Checker) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checkers = append(r.checkers, c)
}

func (r *Registry) Run(ctx context.Context) Report {
	r.mu.RLock()
	checkers := make([]Checker, len(r.checkers))
	copy(checkers, r.checkers)
	r.mu.RUnlock()

	report := Report{Status: StatusOK, Checks: make([]CheckResult, 0, len(checkers))}
	overall := StatusOK
	for _, c := range checkers {
		checkCtx, cancel := context.WithTimeout(ctx, time.Second)
		start := time.Now()
		res := c.Check(checkCtx)
		cancel()
		report.Checks = append(report.Checks, CheckResult{
			Name:      c.Name(),
			Kind:      c.Kind(),
			Status:    res.Status,
			Critical:  c.Critical(),
			LatencyMs: time.Since(start).Milliseconds(),
			Detail:    res.Detail,
		})
		switch {
		case c.Critical() && res.Status == StatusFail:
			overall = StatusDown
		case res.Status != StatusPass && overall != StatusDown:
			overall = StatusDegraded
		}
	}
	report.Status = overall
	return report
}
