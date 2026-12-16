package contract

import "context"

// PureTransform is the boundary for a future isolated pure-computation executor.
// No implementation is registered in the gateway. Inputs are constructed from
// the revision's approved fields; output must pass its target schema.
type PureTransform interface {
	Transform(context.Context, TransformInput) (TransformOutput, error)
}

type TransformInput struct {
	Stage   string
	Fields  map[string]any
	Context TransformContext
	Budget  TransformBudget
}

type TransformContext struct {
	ApplicationID string
	DeveloperID   string
	APIID         string
	RequestID     string
}

type TransformBudget struct {
	CPUTimeMS      int
	MemoryBytes    int64
	DeadlineMS     int
	MaxOutputBytes int64
}

type TransformOutput struct {
	Fields map[string]any
}
