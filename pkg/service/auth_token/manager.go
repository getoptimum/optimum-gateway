package auth_token

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/getoptimum/optimum-common/pkg/chain"
	"github.com/getoptimum/optimum-common/pkg/identity"
	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-common/pkg/pointers"
	randutil "github.com/getoptimum/optimum-common/pkg/rand"
	"github.com/getoptimum/optimum-common/pkg/syncx"
	"github.com/getoptimum/optimum-gateway/pkg/config"
	"github.com/getoptimum/optimum-gateway/pkg/service/enrollment"
	"github.com/getoptimum/optimum-gateway/pkg/service/jwks_verifier"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/utils"
)

var (
	ErrUnknownKey   = errors.New("auth_token: api key not recognized (401)")
	ErrKeyRevoked   = errors.New("auth_token: api key revoked (403)")
	ErrKeySuspended = errors.New("auth_token: api key suspended (403)")
)

const (
	// clientAssertionType is the RFC 7523 grant identifier optimum-auth requires
	// alongside a client_assertion; omitting it is a 400, not a 401.
	clientAssertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
	// Upstream issues 6h JWTs. Refreshing every 10-20m lets routing see a new type or
	// validator indexes within one interval; startup config and peers' view of our caps
	// still wait for a restart or re-handshake. The spread keeps a fleet's mints apart.
	refreshIntervalMinSec = 600   // 10m
	refreshIntervalMaxSec = 1_200 // 20m
)

type Service struct {
	log     logger.AppLogger
	apiKey  string
	mintURL string
	// peerID binds the minted token to this node's mump2p identity (the cnf claim).
	peerID string
	// cred is set only in enrollment mode.
	cred     *enrollment.Credential
	mintAud  string
	verifier *jwks_verifier.Verifier
	token    atomic.Pointer[string]
	// servicesToken is the aud=services token used to authenticate centralized
	// HTTP/push calls (it carries operator_id). Empty when upstream auth predates
	// the two-token split; callers fall back to the handshake token.
	servicesToken  atomic.Pointer[string]
	claims         atomic.Pointer[jwks_verifier.Claims]
	servicesClaims atomic.Pointer[jwks_verifier.Claims]
	// dcFleetPolls counts dynamic-config polls that stayed on the fleet route
	// because no aud=services token was available. The first poll is logged,
	// then every tenth, so a gateway that stays there keeps showing it.
	dcFleetPolls atomic.Uint32
	operatorID   atomic.Pointer[string]
	// enrollResult is replayed by RefreshAuthMetrics: New runs before
	// telemetry.InitMetrics, so incrementing at enrollment time is dropped.
	enrollResult string
	indexes      syncx.RWSlice[uint64]
}

type mintResponse struct {
	AccessToken      string   `json:"access_token,omitempty"`
	ServicesToken    string   `json:"services_token,omitempty"`
	TokenType        string   `json:"token_type,omitempty"`
	ExpiresIn        int64    `json:"expires_in,omitempty"`
	OperatorID       string   `json:"operator_id,omitempty"`
	ValidatorIndexes []uint64 `json:"validator_indexes,omitempty"`
	Error            string   `json:"error,omitempty"`
}

// New always returns a non-nil Manager. When auth is off (EnableAuth=false, or
// neither credential configured) the returned Manager has no credential, no
// mintURL and no verifier, and every operation degrades to a no-op: Token returns
// ("", nil), Start is a no-op, claim getters return zero values. Callers never
// need to nil-check; use IsEnabled() where the disabled-vs-misconfigured
// distinction matters (e.g. the router's token gate).
//
// Resolution:
//
//	EnableAuth=false                 : LOCAL DEV ONLY; disabled Manager.
//	EnableAuth=true, no credential   : same, disabled Manager with an info log.
//	EnableAuth=true + APIKey         : legacy symmetric grant, unchanged.
//	EnableAuth=true + JoinKey        : self-enroll (once, then cached on disk) and
//	                                   mint with an RFC 7523 client assertion.
//
// Config rejects both credentials being set, so the branch order here is not a
// precedence rule.
//
// The JWKS verifier is constructed internally so the auth wiring sits in one
// place; verifier construction can be a slow network call, so it's skipped
// entirely when auth is off.
func New(ctx context.Context, log logger.AppLogger, appCfg *config.AppConfig) (*Service, error) {
	if log == nil {
		return nil, errors.New("auth_token: log is required")
	}
	if appCfg == nil {
		return nil, errors.New("auth_token: AppConfig is required")
	}
	switch {
	case !appCfg.EnableAuth:
		log.Info("OPT_ENABLE_AUTH=false — gateway JWT mint disabled; LOCAL DEV ONLY")
		if appCfg.APIKey != "" || appCfg.JoinKey != "" {
			log.Info("a gateway credential is configured but ignored because auth is disabled")
		}
		return NewDisabled(log), nil
	case appCfg.APIKey == "" && appCfg.JoinKey == "":
		log.Info("neither OPT_API_KEY nor OPT_JOIN_KEY set: auth_token disabled")
		return NewDisabled(log), nil
	}
	if appCfg.RemoteAuthURL == "" {
		return nil, errors.New("auth_token: AppConfig.RemoteAuthURL is required")
	}
	verifier, err := jwks_verifier.New(ctx, log, appCfg)
	if err != nil {
		return nil, fmt.Errorf("auth_token: init JWKS verifier: %w", err)
	}

	if _, err = identity.EnsureIdentity(appCfg.IdentityMumP2PDir); err != nil {
		return nil, fmt.Errorf("auth_token: ensure identity info: %w", err)
	}
	identityKey, err := identity.ExtractIdentityFromDir(appCfg.IdentityMumP2PDir)
	if err != nil {
		return nil, fmt.Errorf("auth_token: extract identity: %w", err)
	}

	// Audiences derive from the issuer, not the URL we post to; see enrollment.EnrollPath.
	issuer := enrollment.NormalizeIssuer(appCfg.RemoteAuthURL)

	svc := &Service{
		apiKey:   appCfg.APIKey,
		peerID:   identityKey.ID.String(),
		mintURL:  issuer + enrollment.MintPath,
		mintAud:  issuer + enrollment.MintPath,
		verifier: verifier,
	}
	svc.SetLogger(log)

	if appCfg.JoinKey != "" {
		// An empty label is exempt from the per-org unique index, so nothing stops a
		// lost credential directory re-enrolling on every boot until the key cap.
		if appCfg.EnrollmentLabel() == "" {
			svc.log.Info("enrolling without a label: set gateway_id so a re-enrollment is refused rather than silently duplicating")
		}
		cred, reused, enrollErr := enrollment.LoadOrEnroll(ctx, svc.log, &enrollment.Options{
			Issuer:  issuer,
			Dir:     appCfg.EnrollmentDir(),
			JoinKey: appCfg.JoinKey,
			PeerID:  svc.peerID,
			Label:   appCfg.EnrollmentLabel(),
		})
		if enrollErr != nil {
			return nil, fmt.Errorf("auth_token: enroll gateway: %w", enrollErr)
		}
		svc.enrollResult = telemetry.EnrollmentResultSuccess
		if reused {
			svc.enrollResult = telemetry.EnrollmentResultReused
		}
		svc.cred = cred
	}

	return svc, nil
}

// buildMintPayload returns the body for one mint call. The assertion is signed per
// call: it has a 120s ceiling upstream. peer_id also rides inside the signature,
// which optimum-auth prefers over the body.
func (m *Service) buildMintPayload() (map[string]string, error) {
	if m.cred == nil {
		return map[string]string{
			"api_key": m.apiKey,
			"peer_id": m.peerID,
		}, nil
	}
	assertion, err := m.cred.SignAssertion(m.mintAud, m.peerID)
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"client_assertion":      assertion,
		"client_assertion_type": clientAssertionType,
		"peer_id":               m.peerID,
	}, nil
}

// NewDisabled returns a Manager whose every operation is a no-op. Same as
// what New returns when EnableAuth=false, but without requiring an
// AppConfig — useful for tests that need a non-nil authMgr argument but
// don't exercise the auth path.
func NewDisabled(log logger.AppLogger) *Service {
	svc := &Service{}
	svc.SetLogger(log)
	return svc
}

// SetLogger replaces the logger for everything logged from now on. main calls
// it after the first mint and before Start, so nothing is reading log yet.
func (m *Service) SetLogger(log logger.AppLogger) {
	m.log = log.With(logger.WithService("auth_token"))
}

// IsEnabled reports whether the Manager will actually mint and verify JWTs.
// Returns false for a "disabled" Manager (the one New returns when
// EnableAuth=false or OPT_API_KEY is empty). Callers that need to
// distinguish "auth not configured" from "auth configured but token bad"
// use this — most callers just call the regular methods, which degrade
// gracefully on a disabled manager.
func (m *Service) IsEnabled() bool {
	return m.apiKey != "" || m.cred != nil
}

// ClientID returns the enrolled credential's client_id, or "" on the legacy
// api_key path and on a disabled Manager.
func (m *Service) ClientID() string {
	if m.cred == nil {
		return ""
	}
	return m.cred.ClientID
}

// Token returns the cached JWT, minting on first call. Returns ("", nil)
// on a disabled Manager — no mint attempted.
func (m *Service) Token(ctx context.Context) (string, error) {
	if !m.IsEnabled() {
		return "", nil
	}
	// A stored token is never empty (mint errors out before caching an empty
	// access_token), so an empty value means "not yet minted".
	if tok := pointers.FromPointer(m.token.Load()); tok != "" {
		return tok, nil
	}
	return m.mint(ctx)
}

// HandshakeToken returns the peer-visible handshake token (aud=p2p) for libp2p
// handshakes. Same value Token has always returned; named for intent.
func (m *Service) HandshakeToken(ctx context.Context) (string, error) {
	return m.Token(ctx)
}

// ServicesToken returns the aud=services token (carries operator_id) for
// authenticating to centralized services. Falls back to the handshake token if
// upstream auth didn't return a services token (pre-split rollout safety).
func (m *Service) ServicesToken(ctx context.Context) (string, error) {
	if !m.IsEnabled() {
		return "", nil
	}
	if tok := pointers.FromPointer(m.servicesToken.Load()); tok != "" {
		return tok, nil
	}
	// No services token cached. If a handshake token is already minted, fall
	// back to it rather than re-minting (pre-split auth omits services_token).
	if tok := pointers.FromPointer(m.token.Load()); tok != "" {
		return tok, nil
	}
	// Nothing minted yet: mint (caches both), then prefer services over handshake.
	if _, err := m.mint(ctx); err != nil {
		return "", err
	}
	if tok := pointers.FromPointer(m.servicesToken.Load()); tok != "" {
		return tok, nil
	}
	return pointers.FromPointer(m.token.Load()), nil
}

// DynamicConfigToken is the token for one dynamic-config poll.
// A verified aud=services token selects the authenticated route. An empty
// string stays on the fleet route. The handshake token is not returned: it is
// aud=p2p, and the authenticated route rejects that audience. A mint error is
// returned unchanged, which skips that poll and keeps the current config.
func (m *Service) DynamicConfigToken(ctx context.Context) (string, error) {
	if !m.IsEnabled() {
		return "", nil
	}
	// ServicesToken may return the handshake token. The poll must not use that
	// value: read the services token only after its claims are present.
	if _, err := m.ServicesToken(ctx); err != nil {
		m.log.Error("dynamic config poll skipped; keeping the current config", err)
		return "", err
	}
	tok := ""
	if m.servicesClaims.Load() != nil {
		tok = pointers.FromPointer(m.servicesToken.Load())
	}
	if tok == "" {
		if n := m.dcFleetPolls.Add(1); n == 1 || n%10 == 0 {
			m.log.Info("dynamic config poll staying on the fleet route: no aud=services token")
		}
		return "", nil
	}
	return tok, nil
}

// OwnClaims returns the parsed claims of our cached JWT (nil before first
// mint or on a disabled Manager). Callers reach for individual fields
// directly — sub, type are pure passthroughs and don't warrant their own
// wrappers.
func (m *Service) OwnClaims() *jwks_verifier.Claims {
	return m.claims.Load()
}

// OperatorID returns the opaque operator ID from the most recent mint
// response (empty pre-mint or on a disabled Manager). Sourced from the
// /auth/token response body, not the JWT.
func (m *Service) OperatorID() string {
	return pointers.FromPointer(m.operatorID.Load())
}

// GatewayLabels returns the services-token gateway metadata (#74) as stream
// labels, non-empty only. Nil before first mint or on a disabled Manager.
func (m *Service) GatewayLabels() map[string]string {
	c := m.servicesClaims.Load()
	if c == nil {
		return nil
	}
	out := map[string]string{}
	for k, v := range map[string]string{
		"gateway_label":    c.Label,
		"region":           c.Region,
		"consensus_client": c.ConsensusClient,
		"hosting_provider": c.HostingProvider,
		"dvt":              c.DVT,
	} {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

// Chain returns the JWT's chain_id claim, normalized to the canonical name
func (m *Service) Chain() chain.Chain {
	c := m.claims.Load()
	if c == nil {
		return ""
	}

	ch, err := chain.ChainFromString(c.ChainID)
	if err != nil {
		return ""
	}
	return ch
}

// ValidatorIndexes returns a defensive copy of the indexes from the most
// recent mint response. Empty slice pre-mint or on a disabled Manager.
func (m *Service) ValidatorIndexes() []uint64 {
	return m.indexes.LoadAll()
}

// HasValidToken returns true iff a JWT has been successfully minted and its
// `exp` is still in the future. Always false on a disabled Manager.
func (m *Service) HasValidToken() bool {
	c := m.claims.Load()
	return c != nil && c.ExpiresAt != nil && time.Now().Before(c.ExpiresAt.Time)
}

// Start kicks off the background refresh loop. No-op on a disabled Manager.
func (m *Service) Start(ctx context.Context) {
	if !m.IsEnabled() {
		return
	}
	m.log.Info("auth_token manager started")
	go m.refreshLoop(ctx)
}

// VerifyToken checks that token from another gateway is valid and associated with same chain as ours.
// Used in gateway - gateway handshake ceremony
func (m *Service) VerifyToken(rawJWT string) (*jwks_verifier.Claims, error) {
	if !m.IsEnabled() {
		return nil, nil
	}
	claims, err := m.verifier.Verify(rawJWT, jwks_verifier.AudP2P)
	if err != nil {
		return nil, fmt.Errorf("auth_token: verify JWT: %w", err)
	}
	ch, err := chain.ChainFromString(claims.ChainID)
	if err != nil {
		return nil, fmt.Errorf("auth_token: parse claims: %w", err)
	}
	if ch != m.Chain() {
		return nil, fmt.Errorf("chain mismatch: expected %s, got %s", m.Chain().String(), claims.ChainID)
	}
	return claims, nil
}

// VerifyStreamToken checks a consumer block-stream JWT (aud=stream).
// No chain gate — stream authorization is audience-only in v1 (ADR-0011).
func (m *Service) VerifyStreamToken(rawJWT string) (*jwks_verifier.Claims, error) {
	if !m.IsEnabled() {
		return nil, nil
	}
	claims, err := m.verifier.Verify(rawJWT, jwks_verifier.AudStream)
	if err != nil {
		return nil, fmt.Errorf("auth_token: verify stream JWT: %w", err)
	}
	if gwOp := m.OperatorID(); gwOp != "" && claims.OperatorID != gwOp {
		return nil, fmt.Errorf("auth_token: stream token operator_id %q does not match gateway operator %q", claims.OperatorID, gwOp)
	}
	return claims, nil
}

// GrantStreamPublish is the scope grant that lets a stream client push blocks.
// Local until optimum-common releases it next to the p2p grants (ADR-0011).
const GrantStreamPublish = "stream:publish"

// CanPublishStream reports whether verified stream claims may push blocks for
// appChain: the scope grants include GrantStreamPublish and chain_id parses to
// appChain. A missing or unparsable chain_id gives false.
func CanPublishStream(claims *jwks_verifier.Claims, appChain chain.Chain) bool {
	if claims == nil {
		return false
	}
	// SP-only split, as optimum-common's p2p grants: a wider separator class would
	// cut `a<NBSP>stream:publish` into a grant.
	if !slices.Contains(strings.FieldsFunc(claims.Scope, func(r rune) bool { return r == ' ' }), GrantStreamPublish) {
		return false
	}
	ch, err := chain.ChainFromString(claims.ChainID)
	return err == nil && ch == appChain
}

// mint hits /auth/token, verifies the response locally, and atomically
// swaps the cached token + claims + indexes.
func (m *Service) mint(ctx context.Context) (string, error) {
	payload, err := m.buildMintPayload()
	if err != nil {
		telemetry.IncAuthMintResult(telemetry.AuthMintResultAssertionFailed)
		return "", fmt.Errorf("auth_token: build mint payload: %w", err)
	}
	if m.cred != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, enrollment.AssertionValidityBudget)
		defer cancel()
	}
	parsed, statusCode, err := utils.RetryPostRequest[mintResponse](
		ctx,
		m.mintURL,
		payload,
		nil,
		http.StatusUnauthorized,
		http.StatusForbidden,
	)
	if err != nil {
		telemetry.IncAuthMintResult(telemetry.AuthMintResultNetworkError)
		return "", fmt.Errorf("auth mint POST: %w", err)
	}

	switch statusCode {
	case http.StatusOK:
		// proceed
	case http.StatusUnauthorized:
		telemetry.IncAuthMintResult(telemetry.AuthMintResultUnknownKey)
		return "", ErrUnknownKey
	case http.StatusForbidden:
		if parsed != nil {
			switch parsed.Error {
			case "key_revoked":
				telemetry.IncAuthMintResult(telemetry.AuthMintResultRevoked)
				return "", ErrKeyRevoked
			case "key_suspended":
				telemetry.IncAuthMintResult(telemetry.AuthMintResultSuspended)
				return "", ErrKeySuspended
			}
		}
		telemetry.IncAuthMintResult(telemetry.AuthMintResultForbidden)
		return "", fmt.Errorf("auth_token: 403 from mint (error=%q)", parsed.Error)
	default:
		telemetry.IncAuthMintResult(telemetry.AuthMintResultBadStatus)
		return "", fmt.Errorf("auth_token: mint returned %d (error=%q)", statusCode, parsed.Error)
	}

	if parsed == nil || parsed.AccessToken == "" {
		telemetry.IncAuthMintResult(telemetry.AuthMintResultEmptyToken)
		return "", errors.New("auth_token: mint response missing access_token")
	}
	claims, err := m.verifier.Verify(parsed.AccessToken, jwks_verifier.AudP2P)
	if err != nil {
		telemetry.IncAuthMintResult(telemetry.AuthMintResultVerifyFailed)
		return "", fmt.Errorf("auth_token: minted token failed local verify: %w", err)
	}

	m.token.Store(new(parsed.AccessToken))
	m.claims.Store(claims)
	m.operatorID.Store(new(parsed.OperatorID))
	m.indexes.Replace(parsed.ValidatorIndexes)

	// Cache the services token (aud=services) for centralized pushes. Verified
	// like the handshake token; if upstream omitted it (pre-split auth) or it
	// fails verify, fall back to the handshake token so pushes keep working.
	pushToken := parsed.AccessToken
	if parsed.ServicesToken != "" {
		if sClaims, verr := m.verifier.Verify(parsed.ServicesToken, jwks_verifier.AudServices); verr != nil {
			m.log.Error("services token failed local verify; using handshake token for pushes", verr)
			m.servicesToken.Store(new(""))
			m.servicesClaims.Store(nil)
		} else {
			m.servicesToken.Store(new(parsed.ServicesToken))
			m.servicesClaims.Store(sClaims)
			pushToken = parsed.ServicesToken
		}
	} else {
		m.servicesToken.Store(new(""))
		m.servicesClaims.Store(nil)
	}

	m.recordSuccessfulMintMetrics(claims)
	telemetry.SetPushToken(pushToken)
	telemetry.SetAppBuildPairedWith(claims.Type.String())

	m.log.Info("minted gateway JWT",
		logger.WithString("sub", claims.Subject),
		logger.WithString("chain_id", claims.ChainID),
		logger.WithString("type", claims.Type.String()),
		logger.WithString("operator_id", parsed.OperatorID),
		logger.WithInt("validator_indexes", len(parsed.ValidatorIndexes)),
	)
	return parsed.AccessToken, nil
}

// refreshLoop sleeps for a randomized interval, then re-mints. The random
// range spreads a fleet's mint requests so billing doesn't see synchronized
// spikes.
func (m *Service) refreshLoop(ctx context.Context) {
	backoff := time.Duration(0)
	for {
		wait := backoff
		if wait == 0 {
			// A failed draw returns 0, and waiting 0 would re-mint continuously.
			sleepSec, err := randutil.RandBetween(refreshIntervalMinSec, refreshIntervalMaxSec)
			if err != nil || sleepSec <= 0 {
				sleepSec = refreshIntervalMinSec
			}
			wait = time.Duration(sleepSec) * time.Second
		}
		// Wake on cancellation, not just on the timer: the backoff retries every
		// 30m at worst, so a bare sleep logs mint failures all the way to exit.
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if _, err := m.mint(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			if m.MintErrorIsTerminal(err) {
				m.log.Error("credential terminal failure, refresh loop exiting", err)
				return
			}
			// Back off from 1m so recovery is quick. It does not bound staleness:
			// Token() never checks exp, so an outage past the 6h token lifetime keeps
			// serving an expired JWT.
			backoff = NextRetryBackoff(backoff)
			m.log.Error("auth refresh failed; retrying sooner", err)
			continue
		}
		backoff = 0
	}
}

// NextRetryBackoff doubles from 1m to a 30m ceiling, so a transient outage costs
// minutes rather than a whole refresh interval.
func NextRetryBackoff(current time.Duration) time.Duration {
	if current == 0 {
		return time.Minute
	}
	return min(current*2, 30*time.Minute)
}

// MintErrorIsTerminal reports whether a mint failure should stop the refresh loop. A
// 403 is unambiguous on both grants; a 401 is terminal only for a shared secret,
// since on the assertion path it is also every verification failure.
func (m *Service) MintErrorIsTerminal(err error) bool {
	if errors.Is(err, ErrKeyRevoked) || errors.Is(err, ErrKeySuspended) {
		return true
	}
	return m.cred == nil && errors.Is(err, ErrUnknownKey)
}

func (m *Service) recordSuccessfulMintMetrics(claims *jwks_verifier.Claims) {
	if claims == nil || !telemetry.MetricsEnabled() {
		return
	}
	telemetry.IncAuthMintResult(telemetry.AuthMintResultSuccess)
	if claims.ExpiresAt != nil {
		telemetry.SetAuthTokenExpiresAt(claims.ExpiresAt.Unix())
	}
}

// RefreshAuthMetrics syncs auth_token_* metrics after telemetry.InitMetrics when the
// initial JWT mint completed before metrics registration.
func (m *Service) RefreshAuthMetrics() {
	if !m.IsEnabled() {
		return
	}
	if m.enrollResult != "" {
		telemetry.IncEnrollmentResult(m.enrollResult)
	}
	m.recordSuccessfulMintMetrics(m.OwnClaims())
}
