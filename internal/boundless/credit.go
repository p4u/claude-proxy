package boundless

import (
	"context"
	"crypto/sha256"
	"sync"
	"time"
)

const (
	creditTTL = 60 * time.Second
	creditMax = 256
)

type creditEntry struct {
	keyHash  [32]byte
	created  time.Time
	info     Credits
	infoAt   time.Time
	good     bool
	checked  time.Time // when the last fetch finished, good or failed
	inflight chan struct{}
}

var credit = struct {
	mu sync.Mutex
	m  map[string]*creditEntry
}{m: map[string]*creditEntry{}}

// Credit returns a credential's credits reading and when it was taken.
// /v1/credits is asked at most once a minute per credential and key; a failed
// fetch is also remembered for a minute, serving the last good reading
// meanwhile. ok is false when no fetch ever succeeded. Concurrent callers
// share one fetch.
func Credit(ctx context.Context, credID, key string) (Credits, time.Time, bool) {
	h := sha256.Sum256([]byte(key))
	credit.mu.Lock()
	e := credit.m[credID]
	if e == nil || e.keyHash != h {
		if e == nil && len(credit.m) >= creditMax {
			evictOldestCreditLocked()
		}
		e = &creditEntry{keyHash: h, created: now()}
		credit.m[credID] = e
	}
	if !e.checked.IsZero() && now().Sub(e.checked) < creditTTL {
		defer credit.mu.Unlock()
		return e.info, e.infoAt, e.good
	}
	if ch := e.inflight; ch != nil {
		credit.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
		}
		credit.mu.Lock()
		defer credit.mu.Unlock()
		return e.info, e.infoAt, e.good
	}
	ch := make(chan struct{})
	e.inflight = ch
	credit.mu.Unlock()

	info, err := CheckKey(ctx, key)

	credit.mu.Lock()
	defer credit.mu.Unlock()
	t := now()
	if err == nil {
		e.info, e.infoAt, e.good = info, t, true
	}
	e.checked, e.inflight = t, nil
	close(ch)
	return e.info, e.infoAt, e.good
}

// Cached returns the last good reading without fetching or waiting.
func Cached(credID, key string) (Credits, time.Time, bool) {
	h := sha256.Sum256([]byte(key))
	credit.mu.Lock()
	defer credit.mu.Unlock()
	e := credit.m[credID]
	if e == nil || e.keyHash != h || !e.good {
		return Credits{}, time.Time{}, false
	}
	return e.info, e.infoAt, true
}

// Forget drops a credential's reading, so the next Credit asks again.
func Forget(credID string) {
	credit.mu.Lock()
	delete(credit.m, credID)
	credit.mu.Unlock()
}

func evictOldestCreditLocked() {
	var oldest string
	var at time.Time
	for id, e := range credit.m {
		if oldest == "" || e.created.Before(at) {
			oldest, at = id, e.created
		}
	}
	delete(credit.m, oldest)
}
