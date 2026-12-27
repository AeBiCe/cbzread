package opds

import (
	"context"
	"time"
)

// Ahead is a feed that is being fetched because the user may be about to open
// it.
type Ahead struct {
	Address string
	start   time.Time
	cancel  context.CancelFunc
	done    chan struct{} // closed when feed and err are set
	feed    *Feed
	err     error
}

// aheadLasts is how long a feed fetched ahead is good for.
const aheadLasts = 30 * time.Second

// FetchAhead starts fetching a feed.
func (c *Client) FetchAhead(ctx context.Context, address string) *Ahead {
	a := &Ahead{Address: address, start: time.Now(), done: make(chan struct{})}
	ctx, a.cancel = context.WithCancel(ctx)
	go func() {
		defer a.cancel()
		a.feed, a.err = c.Feed(ctx, address)
		close(a.done)
	}()
	return a
}

// Started returns when the feed was asked for.
func (a *Ahead) Started() time.Time { return a.start }

// Drop stops fetching.
func (a *Ahead) Drop() { a.cancel() }

// FeedFrom returns the feed at address, from what was fetched ahead if that is
// recent and did not fail. ahead may be nil.
func (c *Client) FeedFrom(ctx context.Context, ahead *Ahead, address string) (*Feed, error) {
	if ahead != nil && ahead.Address == address && time.Since(ahead.start) < aheadLasts {
		select {
		case <-ahead.done:
			if ahead.err == nil {
				return ahead.feed, nil
			}
		case <-ctx.Done():
			ahead.Drop()
			return nil, c.failed(ctx.Err())
		}
	}
	return c.Feed(ctx, address)
}
