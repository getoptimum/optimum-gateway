package stream_test

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/getoptimum/optimum-common/pkg/chain"
	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/service/auth_token"
	"github.com/getoptimum/optimum-gateway/pkg/service/jwks_verifier"
	"github.com/getoptimum/optimum-gateway/pkg/service/stream"
	"github.com/getoptimum/optimum-gateway/pkg/test_utils"
)

func TestJWKSAuthenticator_AcceptsStreamToken(t *testing.T) {
	m, rig := newAuthManager(t)
	auth := stream.NewConsumerAuthenticator(m, chain.ChainMainnet, true)

	tok := rig.MustSignToken(t, rig.PrivateKey, func(c *jwks_verifier.Claims) {
		c.Audience = jwt.ClaimStrings{jwks_verifier.AudStream}
		c.Subject = "as_stream-key-1"
		c.ChainID = "mainnet" // stream auth is aud-only; no chain gate (ADR-0011)
	})

	id, err := auth.Authenticate(tok)
	require.NoError(t, err)
	require.Equal(t, "as_stream-key-1", id.Subject)
}

func TestJWKSAuthenticator_CanPublishFollowsAppChain(t *testing.T) {
	m, rig := newAuthManager(t)
	auth := stream.NewConsumerAuthenticator(m, chain.ChainMainnet, true)
	sign := func(chainID string) string {
		return rig.MustSignToken(t, rig.PrivateKey, func(c *jwks_verifier.Claims) {
			c.Audience = jwt.ClaimStrings{jwks_verifier.AudStream}
			c.Scope = auth_token.GrantStreamPublish
			c.ChainID = chainID
		})
	}

	id, err := auth.Authenticate(sign("mainnet"))
	require.NoError(t, err)
	require.True(t, id.CanPublish)

	id, err = auth.Authenticate(sign("hoodi")) // other chain: still readable, not publishable
	require.NoError(t, err)
	require.False(t, id.CanPublish)
}

func TestJWKSAuthenticator_RejectsNilAuthManager(t *testing.T) {
	auth := stream.NewConsumerAuthenticator(nil, chain.ChainMainnet, true)

	_, err := auth.Authenticate("any-token")
	require.Error(t, err)
	require.Contains(t, err.Error(), "verifier unavailable")
}

func TestJWKSAuthenticator_RejectsWrongAudience(t *testing.T) {
	m, rig := newAuthManager(t)
	auth := stream.NewConsumerAuthenticator(m, chain.ChainMainnet, true)

	tok := rig.MustSignToken(t, rig.PrivateKey, nil) // aud=p2p

	_, err := auth.Authenticate(tok)
	require.Error(t, err)
}

func TestJWKSAuthenticator_RejectsExpiredToken(t *testing.T) {
	m, rig := newAuthManager(t)
	auth := stream.NewConsumerAuthenticator(m, chain.ChainMainnet, true)

	tok := rig.MustSignToken(t, rig.PrivateKey, func(c *jwks_verifier.Claims) {
		c.Audience = jwt.ClaimStrings{jwks_verifier.AudStream}
		c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Hour))
	})

	_, err := auth.Authenticate(tok)
	require.Error(t, err)
}

func TestAllowAllAuthenticator_ReturnsDevSubject(t *testing.T) {
	auth := stream.NewConsumerAuthenticator(nil, chain.ChainMainnet, false)

	id, err := auth.Authenticate("")
	require.NoError(t, err)
	require.Equal(t, "dev-local", id.Subject)
	require.False(t, id.CanPublish)
}

// newAuthManager builds an enabled auth manager; VerifyStreamToken only needs
// the JWKS verifier, so no mint round-trip is required.
func newAuthManager(t *testing.T) (*auth_token.Service, *test_utils.AuthTestRig) {
	t.Helper()
	rig := test_utils.NewAuthTestRig(t)
	m, err := auth_token.New(t.Context(), logger.NewAppSLogger(logger.Debug), rig.AppCfg(t))
	require.NoError(t, err)
	return m, rig
}
