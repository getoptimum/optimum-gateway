package stream

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/config"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
)

// revocableAuth authenticates until revoked, which is what expiry looks like
// to a handler without depending on the verifier's 30s clock skew.
type revocableAuth struct{ revoked atomic.Bool }

func (a *revocableAuth) Authenticate(string) (Identity, error) {
	if a.revoked.Load() {
		return Identity{}, errors.New("token no longer valid")
	}
	return Identity{Subject: testSubject}, nil
}

// testSubject is the consumer identity the stub authenticators return.
const (
	testSubject = "sub-1"
	testTok1    = "tok-1"
	testTok2    = "tok-2"
)

// subjectAuth maps opaque tokens to subjects and can revoke them individually,
// which is what lets a test observe which token a connection actually holds.
type subjectAuth struct {
	mu       sync.Mutex
	subjects map[string]string
	revoked  map[string]bool
	calls    map[string]int
	grants   map[string]bool // tokens that carry CanPublish
}

func newSubjectAuth(subjects map[string]string) *subjectAuth {
	return &subjectAuth{subjects: subjects, revoked: map[string]bool{}, calls: map[string]int{}, grants: map[string]bool{}}
}

func (a *subjectAuth) Authenticate(token string) (Identity, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls[token]++
	if a.revoked[token] {
		return Identity{}, errors.New("token revoked")
	}
	subject, ok := a.subjects[token]
	if !ok {
		return Identity{}, errors.New("unknown token")
	}
	return Identity{Subject: subject, CanPublish: a.grants[token]}, nil
}

func (a *subjectAuth) grant(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.grants[token] = true
}

func (a *subjectAuth) revoke(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.revoked[token] = true
}

// bearerCtx carries an arbitrary bearer string, for the stubs above that do not
// need a real signed JWT.
func bearerCtx(t *testing.T, token string) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
}

// authenticated reports how often a token was presented, the only sound
// evidence a send loop consumed a refresh.
func (a *subjectAuth) authenticated(token string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls[token]
}

// initTestMetrics enables metrics; InitMetrics runs once per process.
func initTestMetrics(t *testing.T) {
	t.Helper()
	telemetry.InitMetrics(t.Context(), logger.NewAppSLogger(logger.Debug), &config.AppConfig{TelemetryNamespace: "test"})
}

// streamPublishCount reads
// stream_publish_total for one outcome label, or the sum over all outcomes when
// outcome is "". Compare before and after: the registry is process-wide. A
// missing series counts as 0.
func streamPublishCount(t *testing.T, outcome telemetry.StreamPublishOutcome) float64 {
	t.Helper()
	initTestMetrics(t)
	families, err := telemetry.CustomRegistry.Gather()
	require.NoError(t, err)
	var total float64
	for _, f := range families {
		if !strings.HasSuffix(f.GetName(), "_stream_publish_total") {
			continue
		}
		for _, m := range f.Metric {
			match := outcome == ""
			for _, l := range m.GetLabel() {
				if l.GetName() == "outcome" && l.GetValue() == string(outcome) {
					match = true
				}
			}
			if match {
				total += m.GetCounter().GetValue()
			}
		}
	}
	return total
}

func streamPublishTotal(t *testing.T) float64 { t.Helper(); return streamPublishCount(t, "") }

// fakePublisher returns a fixed outcome and counts the blocks it was given.
type fakePublisher struct {
	outcome      telemetry.StreamPublishOutcome
	n            atomic.Int32
	envelopes    atomic.Int32
	lastEnvelope atomic.Pointer[[]byte]
}

func (p *fakePublisher) PublishStreamBlock([]byte) telemetry.StreamPublishOutcome {
	p.n.Add(1)
	return p.outcome
}

func (p *fakePublisher) PublishStreamEnvelope(data []byte) telemetry.StreamPublishOutcome {
	p.envelopes.Add(1)
	p.lastEnvelope.Store(&data)
	return p.outcome
}

func (p *fakePublisher) published() int { return int(p.n.Load()) }

func (p *fakePublisher) publishedEnvelopes() int { return int(p.envelopes.Load()) }
