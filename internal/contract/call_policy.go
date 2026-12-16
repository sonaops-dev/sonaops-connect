package contract

import (
	"errors"
	"strings"
)

// CallPolicy is an explicit opt-in to durable write deduplication and retries.
// Omission requests a single attempt without a durable idempotency guarantee.
type CallPolicy struct {
	PublicSemantics   string             `json:"public_semantics"`
	UpstreamSemantics string             `json:"upstream_semantics"`
	Idempotency       *IdempotencyPolicy `json:"idempotency,omitempty"`
	Retry             *RetryPolicy       `json:"retry,omitempty"`
}
type IdempotencyPolicy struct {
	Required         bool   `json:"required"`
	RetentionSeconds int    `json:"retention_seconds"`
	ResultPath       string `json:"result_path"`
}
type RetryPolicy struct {
	MaxAttempts int `json:"max_attempts"`
	BackoffMS   int `json:"backoff_ms"`
	BudgetMS    int `json:"budget_ms"`
}

func (p *CallPolicy) Validate(publicMethod, upstreamMethod string, stream bool) error {
	if p == nil {
		return nil
	}
	valid := func(s string) bool { return s == "safe" || s == "idempotent" || s == "write" }
	if !valid(p.PublicSemantics) || !valid(p.UpstreamSemantics) {
		return errors.New("explicit operation semantics required")
	}
	if p.PublicSemantics == "safe" && publicMethod != "GET" {
		return errors.New("safe public operation must use GET")
	}
	if p.UpstreamSemantics == "safe" && upstreamMethod != "GET" {
		return errors.New("safe upstream operation must use GET")
	}
	if p.Idempotency != nil {
		i := p.Idempotency
		if !i.Required || i.RetentionSeconds < 60 || i.RetentionSeconds > 604800 || !strings.HasPrefix(i.ResultPath, "/api/") || !strings.Contains(i.ResultPath, "{key}") {
			return errors.New("durable idempotency requires key, retention and result path")
		}
		if _, err := pattern(i.ResultPath); err != nil {
			return err
		}
	}
	if p.Retry != nil {
		r := p.Retry
		if r.MaxAttempts < 2 || r.MaxAttempts > 3 || r.BackoffMS < 10 || r.BackoffMS > 1000 || r.BudgetMS < 100 || r.BudgetMS > 10000 || stream {
			return errors.New("invalid retry budget or streaming retries")
		}
		safe := p.PublicSemantics == "safe" && p.UpstreamSemantics == "safe"
		durable := p.PublicSemantics == "idempotent" && p.UpstreamSemantics == "idempotent" && p.Idempotency != nil
		if !safe && !durable {
			return errors.New("both operation semantics must permit a retry")
		}
	}
	return nil
}

// PublicCallPolicy omits all upstream details and internal retry decisions.
type PublicCallPolicy struct {
	Semantics   string             `json:"semantics"`
	Idempotency *IdempotencyPolicy `json:"idempotency,omitempty"`
}
