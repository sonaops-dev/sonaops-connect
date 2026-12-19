package contract

import "slices"

type ReleaseKind string

const (
	ReleaseAPI      ReleaseKind = "api"
	ReleaseBundle   ReleaseKind = "bundle"
	ReleaseRollback ReleaseKind = "rollback"
	ReleaseInbound  ReleaseKind = "inbound"
	ReleaseService  ReleaseKind = "service"
	ReleasePolicy   ReleaseKind = "policy"
	ReleaseSystem   ReleaseKind = "system"
)

var releaseKinds = [...]ReleaseKind{
	ReleaseAPI, ReleaseBundle, ReleaseRollback, ReleaseInbound, ReleaseService, ReleasePolicy, ReleaseSystem,
}

func ReleaseKinds() []ReleaseKind { return slices.Clone(releaseKinds[:]) }

func (kind ReleaseKind) Valid() bool { return slices.Contains(releaseKinds[:], kind) }
