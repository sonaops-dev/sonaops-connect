package contract

import (
	"errors"
	"time"
)

const RequestEvaluationCostLimit uint64 = 100000
const StreamEvaluationCostLimit uint64 = 1000000
const RequestEvaluationTimeLimit = 100 * time.Millisecond
const StreamEvaluationTimeLimit = 5 * time.Second

var ErrEvaluationBudget = errors.New("cumulative expression evaluation budget exceeded")

// EvaluationBudget belongs to one sequential invocation. Plans remain immutable
// and can be shared concurrently, while callers own each budget independently.
type EvaluationBudget struct {
	remaining uint64
	consumed  uint64
	elapsed   time.Duration
	maxTime   time.Duration
	exhausted bool
}

func NewEvaluationBudget(limit uint64) *EvaluationBudget {
	return &EvaluationBudget{remaining: limit, maxTime: RequestEvaluationTimeLimit}
}
func NewStreamEvaluationBudget() *EvaluationBudget {
	return &EvaluationBudget{remaining: StreamEvaluationCostLimit, maxTime: StreamEvaluationTimeLimit}
}
func (b *EvaluationBudget) Cost() uint64 { return b.consumed }
func (b *EvaluationBudget) charge(cost uint64, elapsed time.Duration) error {
	b.elapsed += elapsed
	if cost > b.remaining || b.elapsed > b.maxTime || b.exhausted {
		b.exhausted = true
		return ErrEvaluationBudget
	}
	b.remaining -= cost
	b.consumed += cost
	return nil
}
func evaluationBudget(budgets []*EvaluationBudget) *EvaluationBudget {
	if len(budgets) > 0 && budgets[0] != nil {
		return budgets[0]
	}
	return NewEvaluationBudget(RequestEvaluationCostLimit)
}
