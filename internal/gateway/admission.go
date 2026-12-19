package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

const authorizationTimeout = 3 * time.Second

type authorizedApplication struct {
	claims contract.ApplicationClaims
	params store.CheckAccessParams
	access store.CheckAccessRow
}

func (s *Service) authorizeApplication(w http.ResponseWriter, r *http.Request, item *route, fromPortal bool, record *callRecord) (authorizedApplication, bool) {
	record.clock.phase(phaseAuthentication)
	scheme, auth, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		invalidToken(w, record)
		return authorizedApplication{}, false
	}
	claims, err := s.verifier.verify(r.Context(), auth)
	if err != nil {
		invalidToken(w, record)
		return authorizedApplication{}, false
	}
	record.clock.phase(phaseAuthorization)
	record.appID = claims.Subject
	applicationID, _ := platform.ParseUUID(claims.Subject)
	credentialID, _ := platform.ParseUUID(claims.Credential)
	tokenID, _ := platform.ParseUUID(claims.ID)
	ctx, cancel := context.WithTimeout(r.Context(), authorizationTimeout)
	defer cancel()
	if fromPortal && !s.authorizePortalCall(ctx, w, r, record, claims.DeveloperID) {
		return authorizedApplication{}, false
	}
	accessParams := store.CheckAccessParams{
		ApplicationID: applicationID, ApiID: item.id, ServiceID: item.serviceID,
		CredentialID: credentialID, TokenID: tokenID,
	}
	access, err := item.checkAccess(ctx, accessParams, s.queries.CheckAccess)
	switch {
	case errors.Is(err, errTaskDependencyDenied):
		record.terminate(reasonAuthorization)
		record.respond(w, 403, "TASK_DEPENDENCY_REQUIRED", "Task submission requires access to its declared status and recovery operations", nil, nil)
		return authorizedApplication{}, false
	case errors.Is(err, pgx.ErrNoRows):
		record.terminate(reasonAuthorization)
		record.respond(w, 403, "ACCESS_DENIED", "Application has no access to this API", nil, nil)
		return authorizedApplication{}, false
	case err != nil:
		record.terminate(reasonDependency)
		record.respond(w, 503, "AUTHORIZATION_UNAVAILABLE", "Authorization unavailable", nil, nil)
		return authorizedApplication{}, false
	case !allowedIP(platform.RemoteIP(r), access.IpAllowlist):
		record.terminate(reasonAuthorization)
		record.respond(w, 403, "IP_NOT_ALLOWED", "Source IP is not allowed", nil, nil)
		return authorizedApplication{}, false
	}
	return authorizedApplication{claims: claims, params: accessParams, access: access}, true
}

func (s *Service) admitApplication(w http.ResponseWriter, r *http.Request, item *route, release *snapshot, app authorizedApplication, record *callRecord) *route {
	record.clock.phase(phaseAdmission)
	var applicationGovernance contract.GovernanceLimits
	if err := contract.DecodeDocument(app.access.Governance, &applicationGovernance); err != nil {
		record.terminate(reasonDependency)
		record.respond(w, 503, "POLICY_UNAVAILABLE", "Application policy unavailable", nil, nil)
		return nil
	}
	effective, err := contract.ResolveGovernance(release.policy, item.service.spec, item.governanceSpec(), &applicationGovernance)
	if err != nil {
		record.terminate(reasonDependency)
		record.respond(w, 503, "POLICY_UNAVAILABLE", "Effective policy unavailable", nil, nil)
		return nil
	}
	if !s.admitRate(r.Context(), w, item, app.claims.Subject, effective.Limits, record) {
		return nil
	}
	scoped := *item
	scoped.metrics = &s.metrics
	scoped.release = release
	scoped.evaluation = contract.NewEvaluationBudget(contract.RequestEvaluationCostLimit)
	if scoped.plan.IsStream() {
		scoped.evaluation = contract.NewStreamEvaluationBudget()
	}
	scoped.governance = effective.Limits
	scoped.spec.TimeoutMS = effective.Limits.TimeoutMS
	scoped.spec.RatePerMinute = effective.Limits.RatePerMinute
	record.clock.phase(phaseIdle)
	return &scoped
}

func (s *Service) admitRate(ctx context.Context, w http.ResponseWriter, item *route, applicationID string, limits contract.GovernanceLimits, record *callRecord) bool {
	const aggregateRate = "sonaops:aggregate-rate:"
	rejected, err := platform.FirstExceededRate(ctx, s.resources.Redis, time.Minute,
		platform.RateBucket{Key: "sonaops:rate:" + item.spec.ID + ":" + applicationID, Limit: limits.RatePerMinute},
		platform.RateBucket{Key: aggregateRate + "application:" + applicationID, Limit: limits.ApplicationRatePerMinute},
		platform.RateBucket{Key: aggregateRate + "api:" + item.spec.ID, Limit: limits.APIRatePerMinute},
		platform.RateBucket{Key: aggregateRate + "service:" + item.spec.ServiceID, Limit: limits.ServiceRatePerMinute},
		platform.RateBucket{Key: aggregateRate + "instance:" + s.instanceID, Limit: limits.InstanceRatePerMinute},
	)
	if err != nil {
		record.terminate(reasonDependency)
		record.respond(w, 503, "RATE_LIMIT_UNAVAILABLE", "Rate limiter unavailable", nil, nil)
		return false
	}
	if rejected != 0 {
		message := "Aggregate request rate exceeded"
		if rejected == 1 {
			message = "Request rate exceeded"
		}
		w.Header().Set("Retry-After", "60")
		record.terminate(reasonRate)
		record.respond(w, 429, "RATE_LIMITED", message, nil, nil)
		return false
	}
	return true
}

func (item *route) admitProtocol(w http.ResponseWriter, r *http.Request, record *callRecord) bool {
	if item.plan.IsWebSocket() {
		if failure := validateWebSocketHandshake(r, item.plan.WebSocketLimits()); failure != nil {
			if failure.status == http.StatusUpgradeRequired {
				w.Header().Set("Upgrade", "websocket")
			}
			record.fail(w, *failure)
			return false
		}
	} else if r.Header.Get("Upgrade") != "" {
		record.fail(w, executionFailure{reasonRequestRejected, 400, "UPGRADE_NOT_SUPPORTED", "This API does not support protocol upgrades"})
		return false
	} else if !item.negotiateResponse(w, r, record) {
		return false
	}
	return true
}

func (s *Service) recheckApplication(parent context.Context, item *route, app authorizedApplication, clientIP string, debug *debugSocket) error {
	checkContext, stop := context.WithTimeout(parent, authorizationTimeout)
	defer stop()
	if debug != nil {
		if err := s.verifySession(checkContext, debug.session, app.claims.DeveloperID); err != nil {
			return err
		}
	}
	access, err := item.checkAccess(checkContext, app.params, s.queries.CheckAccess)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errTaskDependencyDenied) {
			return errTransferAuthorizationLost
		}
		return errors.Join(errLiveDependency, err)
	}
	if !allowedIP(clientIP, access.IpAllowlist) {
		return errTransferAuthorizationLost
	}
	var latestApplication contract.GovernanceLimits
	if err := contract.DecodeDocument(access.Governance, &latestApplication); err != nil {
		return errors.Join(errLiveDependency, err)
	}
	policy := item.release.policy
	if latest := s.releaseState().snapshot; latest != nil {
		policy = latest.policy
	}
	latest, err := contract.ResolveGovernance(policy, item.service.spec, item.governanceSpec(), &latestApplication)
	if err != nil {
		return errors.Join(errLiveDependency, err)
	}
	if latest.Limits.TighterThan(item.governance) {
		return errTransferAuthorizationLost
	}
	return nil
}

func invalidToken(w http.ResponseWriter, record *callRecord) {
	w.Header().Set("WWW-Authenticate", "Bearer realm=\"sonaops\", error=\"invalid_token\"")
	record.terminate(reasonAuthentication)
	record.respond(w, 401, "INVALID_TOKEN", "Valid application access token required", nil, nil)
}

func allowedIP(raw string, networks []string) bool {
	if len(networks) == 0 {
		return true
	}
	ip, err := netip.ParseAddr(raw)
	if err != nil {
		return false
	}
	for _, raw := range networks {
		network, err := netip.ParsePrefix(raw)
		if err == nil && (network.Contains(ip) || network.Contains(ip.Unmap())) {
			return true
		}
	}
	return false
}
