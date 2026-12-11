// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package pins

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// DefaultDelays are the waits before the second and third of a fetch's
// three attempts.
var DefaultDelays = []time.Duration{10 * time.Second, 30 * time.Second}

// maxBody bounds what one fetch reads.
const maxBody = 16 << 20

// tryTimeout bounds one attempt.
const tryTimeout = 2 * time.Minute

// Upstream is where Generate reads from, and how.
type Upstream struct {
	// Client fetches the requirements files sources.toml names.
	Client *http.Client
	// Delays are the waits between the three attempts: DefaultDelays when
	// nil. Each retry is logged to Log.
	Delays []time.Duration
	Log    io.Writer
	// UV runs uv.
	UV UV
}

// DefaultUpstream fetches from the public servers and runs the uv on
// PATH, writing retries to log.
func DefaultUpstream(log io.Writer) *Upstream {
	return &Upstream{Client: &http.Client{}, Log: log, UV: UV{Path: "uv"}}
}

// get fetches u: three attempts at most, the second and third after
// up.Delays, each retry logged, for an attempt that failed to connect or
// that the server answered with a 5xx or a 429. Any other answer but 200
// fails at once, naming it.
func (up *Upstream) get(ctx context.Context, u string) ([]byte, error) {
	delays := up.Delays
	if delays == nil {
		delays = DefaultDelays
	}
	for attempt := 0; ; attempt++ {
		body, retry, err := getOnce(ctx, up.Client, u)
		if err == nil || !retry || attempt == len(delays) {
			return body, err
		}
		if up.Log != nil {
			// A log that cannot be written leaves nowhere better to say so
			_, _ = fmt.Fprintf(up.Log, "divbast-pins: attempt %d of %d failed, retrying in %s: %v\n", attempt+1, len(delays)+1, delays[attempt], err)
		}
		select {
		case <-ctx.Done():
			return nil, errors.Join(err, ctx.Err())
		case <-time.After(delays[attempt]):
		}
	}
}

func getOnce(ctx context.Context, client *http.Client, u string) (body []byte, retry bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, tryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return nil, false, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, true, fmt.Errorf("fetch %s: %w", u, err)
	}
	defer func() { _ = resp.Body.Close() }() // read-only, so nothing to lose
	if resp.StatusCode != http.StatusOK {
		retry = resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests
		return nil, retry, fmt.Errorf("fetch %s: %s", u, resp.Status)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err == nil && len(body) > maxBody {
		return nil, false, fmt.Errorf("fetch %s: more than %d bytes", u, maxBody)
	}
	if err != nil {
		return nil, true, fmt.Errorf("fetch %s: %w", u, err)
	}
	return body, false, nil
}
