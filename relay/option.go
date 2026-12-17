package relay

import "time"

// Config holds everything that can be configured on a Client; it is set through functional Options.
//
// For the field defaults see the default table inside New.
type Config struct {
	// Relays is the default relay list; Publish / QueryEvents go to all URLs concurrently.
	//
	// When left empty:
	//   - Publish / PublishMany return a single PublishResult{Error: errEmptyRelays};
	//   - after PublishAsync enqueues, the worker produces the same result and triggers OnFailure;
	//   - QueryEvents returns (nil, errEmptyRelays).
	Relays []string

	// SignKey is the default signing private key (hex).
	// When Publish receives an unsigned event (Sig == "") it signs it automatically; signed events are left alone.
	// When left empty, an unsigned event is an error right away; it is not silently swallowed.
	SignKey string

	// Timeout is the timeout of an operation on a single relay (one Connect + Publish, or one Connect + Query).
	// Default 5s.
	Timeout time.Duration

	// Concurrency is the number of goroutines in the asynchronous worker pool. Default 8.
	// When left 0, New falls back to the default; the non-asynchronous paths do not use this field.
	Concurrency int

	// QueueSize is the capacity of the asynchronous queue. Default 1024.
	// With NonBlocking=true, PublishAsync returns false immediately when the queue is full.
	QueueSize int

	// NonBlocking controls what PublishAsync does when the queue is full.
	// false (default): block until ctx.Done or the job is enqueued;
	// true: return false immediately when the queue is full.
	NonBlocking bool

	// OnFailure is the failure hook of the asynchronous path: after PublishAsync enqueues, when the worker fails to deliver
	// it is called once per relay (once for each failed relay). The synchronous path does not trigger it.
	//
	// Applications commonly use it to report failures to slack / a metrics system. Do not block for long inside fn, otherwise
	// the workers slow down.
	OnFailure func(err error)

	// Logger is the logging interface; silent when left nil (noopLogger).
	Logger Logger
}

// Option is a functional option.
type Option func(*Config)

// WithRelays sets the default relay list.
func WithRelays(urls []string) Option {
	return func(c *Config) { c.Relays = urls }
}

// WithSignKey sets the default signing private key (hex). Unsigned events are signed automatically with this key.
func WithSignKey(privKeyHex string) Option {
	return func(c *Config) { c.SignKey = privKeyHex }
}

// WithTimeout sets the timeout of an operation on a single relay. Default 5s.
func WithTimeout(d time.Duration) Option {
	return func(c *Config) { c.Timeout = d }
}

// WithConcurrency sets the size of the asynchronous worker pool. Default 8.
func WithConcurrency(n int) Option {
	return func(c *Config) { c.Concurrency = n }
}

// WithQueueSize sets the capacity of the asynchronous queue. Default 1024.
func WithQueueSize(n int) Option {
	return func(c *Config) { c.QueueSize = n }
}

// WithNonBlocking sets what PublishAsync does when the queue is full. Default false (block).
func WithNonBlocking(b bool) Option {
	return func(c *Config) { c.NonBlocking = b }
}

// WithOnFailure sets the failure hook of the asynchronous path.
func WithOnFailure(fn func(err error)) Option {
	return func(c *Config) { c.OnFailure = fn }
}

// WithLogger injects the logging interface; silent when left nil.
func WithLogger(l Logger) Option {
	return func(c *Config) { c.Logger = l }
}
