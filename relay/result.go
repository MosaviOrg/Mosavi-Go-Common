package relay

// PublishResult is the result of one Publish to a single relay.
//
// Client.Publish delivers to multiple relays concurrently and returns []PublishResult, one per relay;
// when Success=false, Error is always non-nil.
type PublishResult struct {
	RelayURL string
	EventID  string
	Success  bool
	Error    error
}
