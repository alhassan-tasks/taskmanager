package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// A free Render instance spins down after about fifteen minutes without any
// inbound traffic, and the next visit then waits ~50 seconds for it to wake.
//
// The free plan gives the whole account 750 instance hours a month, shared with
// the attendance app. Keeping this one awake around the clock spends nearly the
// whole pool on its own, so the ping now runs every 45 minutes: the service
// sleeps between pings and a month costs roughly 240 hours instead of 700. The
// price is the ~50 second cold start on the first visit after a sleep.

const (
	keepAliveInterval   = 45 * time.Minute
	keepAliveFirstDelay = 20 * time.Second
	keepAliveTimeout    = 20 * time.Second
)

// keepAliveState is only read by /healthz, so a check can see that the loop is
// alive without the loop printing a line every ten minutes.
var keepAliveState struct {
	pings atomic.Int64
	last  atomic.Int64 // unix seconds of the last answered ping, 0 if none
	ok    atomic.Bool
}

// keepAliveURL is the address the service calls to stay awake: Render sets
// RENDER_EXTERNAL_URL on the running service. The fallbacks keep a local run
// and a renamed service working.
func keepAliveURL() string {
	if u := strings.TrimSpace(os.Getenv("RENDER_EXTERNAL_URL")); u != "" {
		return strings.TrimRight(u, "/")
	}
	if h := strings.TrimSpace(os.Getenv("RENDER_EXTERNAL_HOSTNAME")); h != "" {
		return "https://" + strings.TrimRight(h, "/")
	}
	if u := strings.TrimSpace(os.Getenv("APP_PUBLIC_URL")); u != "" {
		return strings.TrimRight(u, "/")
	}
	return "https://taskmanager-bddl.onrender.com"
}

// startKeepAlive runs the self-ping in its own goroutine. It is called once the
// listener is open, so the first ping already has something to reach, and it
// returns immediately: a ping never sits in the way of a request.
func startKeepAlive() {
	target := keepAliveURL() + "/healthz"
	log.Printf("keepalive: self-ping every %s to %s", keepAliveInterval, target)

	go func() {
		defer func() {
			// The keep-alive is a convenience. If it ever panics, the app keeps
			// serving and nothing else notices.
			if r := recover(); r != nil {
				log.Printf("keepalive: stopped: %v", r)
			}
		}()

		client := &http.Client{Timeout: keepAliveTimeout}
		timer := time.NewTimer(keepAliveFirstDelay)
		defer timer.Stop()

		// -1 unknown, 0 the last ping failed, 1 the last ping answered. A healthy
		// run logs the first ping and then one summary line an hour, so the
		// schedule is visible in the logs without a line every ten minutes.
		last, quiet := -1, 0
		for {
			<-timer.C
			code, err := selfPing(client, target)
			if err != nil || code >= 500 {
				if last != 0 {
					log.Printf("keepalive: ping failed (%d %v), retrying in %s", code, err, keepAliveInterval)
				}
				keepAliveState.ok.Store(false)
				last = 0
				quiet = 0
			} else {
				keepAliveState.pings.Add(1)
				keepAliveState.last.Store(time.Now().Unix())
				keepAliveState.ok.Store(true)
				quiet++
				switch {
				case last != 1:
					log.Printf("keepalive: ping ok (%d) %s", code, target)
				case quiet >= 4:
					log.Printf("keepalive: %d pings ok since the last summary, last at %s", quiet,
						time.Unix(keepAliveState.last.Load(), 0).UTC().Format("15:04Z"))
					quiet = 0
				}
				last = 1
			}
			timer.Reset(keepAliveInterval)
		}
	}()
}

// selfPing makes one call and never returns a panic to the loop.
func selfPing(client *http.Client, url string) (code int, err error) {
	defer func() {
		if r := recover(); r != nil {
			code, err = 0, fmt.Errorf("panic: %v", r)
		}
	}()

	resp, err := client.Get(url)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
	return resp.StatusCode, nil
}

// handleHealthz answers the keep-alive ping and says whether the loop has been
// running, which is how a deploy is checked without reading logs.
func handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	last := "never"
	if ts := keepAliveState.last.Load(); ts > 0 {
		last = time.Unix(ts, 0).UTC().Format(time.RFC3339)
	}
	fmt.Fprintf(w, "ok keepalive_pings=%d last_ping=%s\n", keepAliveState.pings.Load(), last)
}
