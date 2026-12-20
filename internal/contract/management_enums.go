package contract

//go:generate go run ../../cmd/generate-management-contracts -out ../../web/shared/src/managementContracts.generated.ts

import (
	"reflect"
	"slices"
)

type APIPublicationStatus string

const (
	APIDraft              APIPublicationStatus = "draft"
	APIPublished          APIPublicationStatus = "published"
	APIUnpublishedChanges APIPublicationStatus = "unpublished_changes"
)

var apiPublicationStatuses = [...]APIPublicationStatus{APIDraft, APIPublished, APIUnpublishedChanges}

func APIPublicationStatuses() []APIPublicationStatus {
	return slices.Clone(apiPublicationStatuses[:])
}

func (status APIPublicationStatus) Valid() bool {
	return slices.Contains(apiPublicationStatuses[:], status)
}

type RecordedTestEvidenceStatus string

const (
	EvidenceCandidate       RecordedTestEvidenceStatus = "candidate"
	EvidenceCompilerChanged RecordedTestEvidenceStatus = "compiler_changed"
	EvidencePolicyChanged   RecordedTestEvidenceStatus = "policy_changed"
	EvidenceAPIChanged      RecordedTestEvidenceStatus = "api_changed"
	EvidenceServiceChanged  RecordedTestEvidenceStatus = "service_changed"
	EvidencePending         RecordedTestEvidenceStatus = "pending"
	EvidencePassed          RecordedTestEvidenceStatus = "passed"
	EvidenceFailed          RecordedTestEvidenceStatus = "failed"
)

var recordedEvidenceStatuses = [...]RecordedTestEvidenceStatus{
	EvidenceCandidate, EvidenceCompilerChanged, EvidencePolicyChanged, EvidenceAPIChanged,
	EvidenceServiceChanged, EvidencePending, EvidencePassed, EvidenceFailed,
}

func (status RecordedTestEvidenceStatus) Valid() bool {
	return slices.Contains(recordedEvidenceStatuses[:], status)
}

// TestEvidenceStatus can also represent the absence of a record in a summary.
type TestEvidenceStatus string

const EvidenceNone TestEvidenceStatus = "none"

func (status TestEvidenceStatus) Valid() bool {
	return status == EvidenceNone || RecordedTestEvidenceStatus(status).Valid()
}

type APIPublishBlocker string

const (
	APIPublishDisabled         APIPublishBlocker = "api_disabled"
	APIPublishServiceDisabled  APIPublishBlocker = "service_disabled"
	APIPublishServiceUnapplied APIPublishBlocker = "service_unapplied"
	APIPublishUnchanged        APIPublishBlocker = "unchanged"
)

var apiPublishBlockers = [...]APIPublishBlocker{
	APIPublishDisabled, APIPublishServiceDisabled, APIPublishServiceUnapplied, APIPublishUnchanged,
}

func (blocker APIPublishBlocker) Valid() bool {
	return slices.Contains(apiPublishBlockers[:], blocker)
}

type ManagementEnum struct {
	Type   reflect.Type
	Values []string
}

// ManagementEnums supplies the exact values for both OpenAPI and the web client.
func ManagementEnums() []ManagementEnum {
	evidence := []TestEvidenceStatus{EvidenceNone}
	for _, value := range recordedEvidenceStatuses {
		evidence = append(evidence, TestEvidenceStatus(value))
	}
	return []ManagementEnum{
		managementEnum(releaseKinds[:]),
		managementEnum(apiPublicationStatuses[:]),
		managementEnum(evidence),
		managementEnum(recordedEvidenceStatuses[:]),
		managementEnum(apiPublishBlockers[:]),
	}
}

func managementEnum[T ~string](values []T) ManagementEnum {
	enum := ManagementEnum{Type: reflect.TypeFor[T](), Values: make([]string, len(values))}
	for i, value := range values {
		enum.Values[i] = string(value)
	}
	return enum
}
