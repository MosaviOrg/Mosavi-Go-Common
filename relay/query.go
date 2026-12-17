package relay

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"

	"github.com/nbd-wtf/go-nostr"

	"github.com/MosaviOrg/Mosavi-Go-Common/logmask"
)

// QueryEvents queries all configured relays concurrently for events matching filter, aggregates them by event.ID
// and returns them deduplicated.
//
// A failure of any relay (connection failure / query timeout / Query error) does not block the other relays and is a
// Debug line; when all fail an empty slice is returned, not an error (the caller degrades as its business requires),
// and one rate-limited Warn reports that no relay answered.
//
// filter is passed straight through to go-nostr Relay.QuerySync and supports Authors / Kinds / IDs /
// Tags / Since / Until / Limit / Search, etc.; a typical use is fetching kind:0 metadata in bulk:
//
//	events, _ := c.QueryEvents(ctx, nostr.Filter{
//	    Kinds:   []int{0},
//	    Authors: []string{pubkey1, pubkey2, pubkey3},
//	    Limit:   3,
//	})
//
// Limit is controlled by the caller; this function imposes no upper bound.
func (c *Client) QueryEvents(ctx context.Context, filter nostr.Filter) ([]*nostr.Event, error) {
	if len(c.cfg.Relays) == 0 {
		return nil, errEmptyRelays
	}

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		seen     = make(map[string]struct{})
		out      []*nostr.Event
		answered int
		firstErr error
	)
	fail := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		mu.Unlock()
	}

	for _, url := range c.cfg.Relays {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			logURL := logmask.URL(url)
			defer func() {
				if pv := recover(); pv != nil {
					c.cfg.Logger.Error("relay: query panic recovered", "url", logURL,
						"panic", fmt.Sprint(pv), "stack", string(debug.Stack()))
					fail(fmt.Errorf("relay: query panic: %v", pv))
				}
			}()

			relayCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
			defer cancel()

			r, err := connectRelay(relayCtx, url)
			if err != nil {
				err = redactURL(err, url, logURL)
				c.cfg.Logger.Debug("relay: connect failed", "url", logURL, "err", logmask.Error(err))
				fail(err)
				return
			}
			defer func() {
				if cerr := r.Close(); cerr != nil {
					c.cfg.Logger.Debug("relay: close failed", "url", logURL, "err", logmask.Error(redactURL(cerr, url, logURL)))
				}
			}()

			events, err := r.QuerySync(relayCtx, filter)
			if err != nil {
				err = redactURL(err, url, logURL)
				c.cfg.Logger.Debug("relay: query failed", "url", logURL, "err", logmask.Error(err))
				fail(err)
				return
			}

			mu.Lock()
			answered++
			for _, e := range events {
				if _, ok := seen[e.ID]; !ok {
					seen[e.ID] = struct{}{}
					out = append(out, e)
				}
			}
			mu.Unlock()
		}(url)
	}
	wg.Wait()
	if answered == 0 && ctx.Err() == nil {
		if ok, held := c.queryFailLog.Allow(failLogEvery); ok {
			c.cfg.Logger.Warn("relay: query failed on every relay, returning no events",
				"relays", len(c.cfg.Relays), "first_err", logmask.Error(firstErr), "suppressed", held)
		}
	}
	return out, nil
}
