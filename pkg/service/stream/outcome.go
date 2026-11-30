package stream

// Outcome is the result of publishing a pushed block; it is also the metric label.
type Outcome string

const (
	OutcomeAccepted  Outcome = "accepted"
	OutcomeDuplicate Outcome = "duplicate"
	OutcomeStale     Outcome = "stale"
	OutcomeInvalid   Outcome = "invalid"
	OutcomeDenied    Outcome = "denied"
)

// BlockPublisher publishes a block pushed by a stream client.
type BlockPublisher interface {
	PublishStreamBlock(data []byte) Outcome
}
