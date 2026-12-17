// Package relay provides a transport wrapper for a Nostr relay client (NIP-01 publish/subscribe).
//
// Each service used to maintain its own local nostr client code; this package extracts the common transport,
// with the same shape as the switchboard package (Logger interface + functional Options), framework-agnostic
// and configured through parameters.
//
// Basic usage:
//
//	c := relay.New(
//	    relay.WithRelays([]string{"wss://relay.example.com"}),
//	    relay.WithSignKey(privKeyHex),
//	    relay.WithTimeout(5*time.Second),
//	)
//	defer c.Close(context.Background())
//
//	// Synchronous publish: per-relay results are aggregated
//	results := c.Publish(ctx, event)
//
//	// Asynchronous publish: does not block the main flow; ctx only propagates the trace
//	c.PublishAsync(ctx, event)
//
//	// Query: concurrent across relays, deduplicated by event.ID
//	events, err := c.QueryEvents(ctx, nostr.Filter{Kinds: []int{0}, Authors: pubkeys})
//
// The asynchronous path uses a worker pool + context.WithoutCancel, so cancellation of ctx after the HTTP handler returns
// does not affect delivery; hook Close into fx OnStop, where it waits for in-flight jobs to finish or ctx to time out.
package relay
