package stream

import (
	"fmt"

	"github.com/getoptimum/optimum-common/pkg/chain"
	"github.com/getoptimum/optimum-gateway/pkg/service/auth_token"
)

// Identity is what a verified consumer token grants.
type Identity struct {
	// Subject is used for per-connection caps (ADR-0011).
	Subject string
	// CanPublish reports a stream:publish grant on the app chain.
	CanPublish bool
}

// ConsumerAuthenticator validates a consumer JWT. Reading needs only the
// audience; a chain mismatch affects CanPublish, never the error.
type ConsumerAuthenticator interface {
	Authenticate(token string) (Identity, error)
}

const devLocalSubject = "dev-local"

// NewConsumerAuthenticator returns the auth backend for the consumer stream.
func NewConsumerAuthenticator(auth *auth_token.Service, appChain chain.Chain, requireAuth bool) ConsumerAuthenticator {
	if !requireAuth {
		return allowAllAuthenticator{}
	}
	return jwksAuthenticator{auth: auth, appChain: appChain}
}

type jwksAuthenticator struct {
	auth     *auth_token.Service
	appChain chain.Chain
}

func (a jwksAuthenticator) Authenticate(token string) (Identity, error) {
	if a.auth == nil {
		return Identity{}, fmt.Errorf("stream auth: verifier unavailable")
	}
	claims, err := a.auth.VerifyStreamToken(token)
	if err != nil {
		return Identity{}, err
	}
	if claims == nil {
		return Identity{}, fmt.Errorf("stream auth: verifier unavailable")
	}
	return Identity{Subject: claims.Subject, CanPublish: auth_token.CanPublishStream(claims, a.appChain)}, nil
}

type allowAllAuthenticator struct{}

func (allowAllAuthenticator) Authenticate(string) (Identity, error) {
	return Identity{Subject: devLocalSubject}, nil
}

const loopbackPublisherSubject = "loopback-publisher"

// LoopbackPublisherAuthenticator grants publish to any caller, token or not. Only for the loopback push
// listener with stream_publish_auth off, where every caller is a local process.
type LoopbackPublisherAuthenticator struct{}

func (LoopbackPublisherAuthenticator) Authenticate(string) (Identity, error) {
	return Identity{Subject: loopbackPublisherSubject, CanPublish: true}, nil
}
