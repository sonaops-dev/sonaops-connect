package contract

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	ConsumerActive     = "active"
	ConsumerDeprecated = "deprecated"
	ConsumerRetired    = "retired"
)

type ConsumerVersion struct {
	FamilyID           string     `json:"family_id"`
	Version            string     `json:"version"`
	State              string     `json:"state"`
	DeprecatedAt       *time.Time `json:"deprecated_at,omitempty"`
	SunsetAt           *time.Time `json:"sunset_at,omitempty"`
	ReplacementVersion string     `json:"replacement_version,omitempty"`
	MigrationGuide     string     `json:"migration_guide,omitempty"`
	DrainEvidence      string     `json:"drain_evidence,omitempty"`
}

type PublicConsumerVersion struct {
	FamilyID         string     `json:"family_id"`
	Version          string     `json:"version"`
	State            string     `json:"state"`
	DeprecatedAt     *time.Time `json:"deprecated_at,omitempty"`
	SunsetAt         *time.Time `json:"sunset_at,omitempty"`
	ReplacementAPIID string     `json:"replacement_api_id,omitempty"`
	MigrationGuide   string     `json:"migration_guide,omitempty"`
}

func (v ConsumerVersion) public() *PublicConsumerVersion {
	return &PublicConsumerVersion{
		FamilyID: v.FamilyID, Version: v.Version, State: v.State,
		DeprecatedAt: v.DeprecatedAt, SunsetAt: v.SunsetAt, MigrationGuide: v.MigrationGuide,
	}
}

func (v *ConsumerVersion) Validate() error {
	if v == nil {
		return nil
	}
	if !ResourceKey(v.FamilyID) || !validAPIMajorVersion(v.Version) ||
		len(v.MigrationGuide) > 4000 || len(v.DrainEvidence) > 1000 {
		return errors.New("invalid consumer version identity or migration guide")
	}
	switch v.State {
	case ConsumerActive:
		if v.DeprecatedAt != nil || v.SunsetAt != nil || v.ReplacementVersion != "" || v.MigrationGuide != "" {
			return errors.New("active consumer versions cannot declare retirement metadata")
		}
	case ConsumerDeprecated, ConsumerRetired:
		if v.DeprecatedAt == nil || v.SunsetAt == nil || !v.DeprecatedAt.Before(*v.SunsetAt) ||
			strings.TrimSpace(v.MigrationGuide) == "" {
			return errors.New("deprecated and retired versions require an ordered sunset window and migration guide")
		}
		if v.ReplacementVersion != "" && (!validAPIMajorVersion(v.ReplacementVersion) || v.ReplacementVersion == v.Version) {
			return errors.New("replacement must be a different version in the same operation family")
		}
	default:
		return errors.New("invalid consumer version lifecycle")
	}
	if v.State == ConsumerRetired && strings.TrimSpace(v.DrainEvidence) == "" ||
		v.State != ConsumerRetired && v.DrainEvidence != "" {
		return errors.New("only a retired consumer version requires reviewed drain evidence")
	}
	return nil
}

func ValidateConsumerVersions(routes []Route, complete bool) error {
	byFamily := map[string]map[string]*ConsumerVersion{}
	for _, route := range routes {
		version := route.ConsumerVersion
		if version == nil {
			return fmt.Errorf("API %q is missing its consumer version", route.Name)
		}
		if err := version.Validate(); err != nil {
			return err
		}
		major, _, err := ParseBusinessAPIPath(route.Path)
		if err != nil {
			return err
		}
		if major != version.Version {
			return fmt.Errorf("API %q consumer version must match its public path", route.Name)
		}
		if byFamily[version.FamilyID] == nil {
			byFamily[version.FamilyID] = map[string]*ConsumerVersion{}
		}
		family := byFamily[version.FamilyID]
		if family[version.Version] != nil {
			return fmt.Errorf("duplicate consumer operation %s version %s", version.FamilyID, version.Version)
		}
		family[version.Version] = version
	}
	for _, family := range byFamily {
		for _, version := range family {
			visited := map[string]bool{version.Version: true}
			for next := version.ReplacementVersion; next != ""; {
				if visited[next] {
					return fmt.Errorf("consumer operation %s has a replacement cycle", version.FamilyID)
				}
				visited[next] = true
				peer := family[next]
				if peer == nil {
					if complete {
						return fmt.Errorf("consumer operation %s is missing replacement version %s", version.FamilyID, next)
					}
					break
				}
				if version.State != ConsumerRetired && peer.State == ConsumerRetired {
					return fmt.Errorf("consumer operation %s replacement version %s is retired", version.FamilyID, next)
				}
				next = peer.ReplacementVersion
			}
		}
	}
	return nil
}
