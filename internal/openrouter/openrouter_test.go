package openrouter

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fake serves a test OpenRouter: h answers every request, and the package
// points at it (caches cleared) until the test ends.
func fake(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	restore := SetBaseURLForTest(srv.URL + "/api")
	t.Cleanup(func() { restore(); srv.Close() })
}

// clock replaces the package clock with a settable one for the test.
func clock(t *testing.T) *atomic.Int64 {
	t.Helper()
	var at atomic.Int64
	at.Store(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC).UnixNano())
	prev := now
	now = func() time.Time { return time.Unix(0, at.Load()) }
	t.Cleanup(func() { now = prev })
	return &at
}

func advance(at *atomic.Int64, d time.Duration) { at.Add(int64(d)) }

const catalogueFixture = `{"data":[
 {"id":"b/tools-text","name":"  Vendor:\tB  \n Model ","context_length":1048576,
  "architecture":{"output_modalities":["text"]},"top_provider":{"max_completion_tokens":65536},
  "pricing":{"prompt":"0.0000014","completion":"0.0000044"},"supported_parameters":["max_tokens","tools"]},
 {"id":"a/no-modalities","name":"","context_length":131072,"top_provider":{"max_completion_tokens":null},
  "pricing":{"prompt":"-1","completion":"abc"},"supported_parameters":["tools"]},
 {"id":"Mixed/Case-ID:free","name":"\u001b[31mRed\u001b[0m","context_length":200000,
  "architecture":{"output_modalities":["text","image"]},"supported_parameters":["tools"]},
 {"id":"~google/gemini-neon-latest","name":"N","context_length":2000000,"supported_parameters":["tools"]},
 {"id":"c/model:batch","name":"batch","context_length":1,"supported_parameters":["tools"]},
 {"id":"d/no-tools","name":"no tools","context_length":1,"supported_parameters":["max_tokens"]},
 {"id":"e/image-only","name":"img","context_length":1,"architecture":{"output_modalities":["image"]},"supported_parameters":["tools"]},
 {"id":"f/bad-modalities","context_length":1,"architecture":{"output_modalities":"text"},"supported_parameters":["tools"]},
 {"id":42,"supported_parameters":["tools"]},
 "not an object",
 {"id":"g bad","supported_parameters":["tools"]},
 {"id":"h/\u0007bell","supported_parameters":["tools"]},
 {"id":"` + "%s" + `","supported_parameters":["tools"]},
 {"id":"k\u202ebad/x","supported_parameters":["tools"]},
 {"id":"l/bidi-name","name":"ab\u202ecd","supported_parameters":["tools"]},
 {"id":"i/params-wrong","supported_parameters":"tools"},
 {"id":"j/long-name","name":"` + "%s" + `","context_length":"wide","supported_parameters":["tools"]}
]}`

func catalogueBody() string {
	return fmt.Sprintf(catalogueFixture, strings.Repeat("x", 257), strings.Repeat("é", 300))
}

// AC2: only tool-capable, non-batch, text-producing entries survive, each
// type-checked, sanitised and priced per million tokens, sorted by ID.
func TestCatalogueFilterAndSanitise(t *testing.T) {
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/models" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, catalogueBody())
	})
	got, err := Catalogue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Model{
		{ID: "Mixed/Case-ID:free", Name: "[31mRed[0m", ContextLength: 200000},
		{ID: "a/no-modalities", Name: "a/no-modalities", ContextLength: 131072},
		{ID: "b/tools-text", Name: "Vendor: B Model", ContextLength: 1048576, MaxOutput: 65536, PromptPrice: 1.4, CompletionPrice: 4.4},
		{ID: "j/long-name", Name: strings.Repeat("é", 200)},
		{ID: "l/bidi-name", Name: "abcd"},
		{ID: "~google/gemini-neon-latest", Name: "N", ContextLength: 2000000},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d models: %+v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("model %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// AC2: a body over 8 MiB is refused rather than buffered without bound.
func TestCatalogueBodyCap(t *testing.T) {
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":[`+strings.Repeat(" ", 8<<20)+`]}`)
	})
	if _, err := Catalogue(context.Background()); err == nil || !strings.Contains(err.Error(), "8 MiB") {
		t.Fatalf("err = %v, want the 8 MiB cap", err)
	}
}

// AC2: one fetch per hour; concurrent callers share one in-flight fetch; a
// failed refresh serves the last good list; with none the error is returned.
func TestCatalogueCacheSingleFlightAndFallback(t *testing.T) {
	at := clock(t)
	var hits atomic.Int32
	var fail atomic.Bool
	release := make(chan struct{})
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		<-release
		if fail.Load() {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, catalogueBody())
	})

	var wg sync.WaitGroup
	results := make(chan int, 8)
	for range 8 {
		wg.Go(func() {
			list, err := Catalogue(context.Background())
			if err != nil {
				t.Error(err)
			}
			results <- len(list)
		})
	}
	for hits.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond) // let the other callers queue on the flight
	close(release)
	wg.Wait()
	close(results)
	for n := range results {
		if n != 6 {
			t.Fatalf("a caller got %d models", n)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("%d fetches for concurrent callers, want 1", hits.Load())
	}

	if _, err := Catalogue(context.Background()); err != nil || hits.Load() != 1 {
		t.Fatalf("cached read: err=%v hits=%d", err, hits.Load())
	}
	advance(at, time.Hour+time.Second)
	fail.Store(true)
	if list, err := Catalogue(context.Background()); err != nil || len(list) != 6 || hits.Load() != 2 {
		t.Fatalf("failed refresh: %d models, err=%v, hits=%d", len(list), err, hits.Load())
	}

	resetCaches()
	if _, err := Catalogue(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("no good list: err = %v", err)
	}
}

const keyFixture = `{"data":{"label":"sk-or-v1-tes...","limit":100,"limit_remaining":74.5,"limit_reset":"monthly",
 "usage":25.5,"usage_daily":1.2,"usage_weekly":8.4,"usage_monthly":25.5,"is_free_tier":false,
 "is_provisioning_key":false,"is_management_key":false,"expires_at":"2027-01-31T00:00:00Z"}}`

// AC2: /key answers are type-checked; 401/403 reject the key, anything else
// is transient; provisioning keys and expiry are reported.
func TestCheckKey(t *testing.T) {
	var status atomic.Int32
	var body atomic.Value
	status.Store(http.StatusOK)
	body.Store(keyFixture)
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/key-moved" {
			t.Error("a redirect was followed")
		}
		if r.URL.Path != "/api/v1/key" || r.Header.Get("Authorization") != "Bearer sk-or-v1-test" {
			t.Errorf("unexpected request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if status.Load() == http.StatusFound {
			http.Redirect(w, r, "/api/v1/key-moved", http.StatusFound)
			return
		}
		w.WriteHeader(int(status.Load()))
		fmt.Fprint(w, body.Load().(string))
	})
	ctx := context.Background()

	k, err := CheckKey(ctx, "sk-or-v1-test")
	if err != nil {
		t.Fatal(err)
	}
	if k.Usage != 25.5 || k.UsageDaily != 1.2 || k.UsageWeekly != 8.4 || k.UsageMonthly != 25.5 ||
		k.Limit == nil || *k.Limit != 100 || k.LimitRemaining == nil || *k.LimitRemaining != 74.5 ||
		k.LimitReset != "monthly" || k.IsFreeTier || k.Provisioning ||
		!k.ExpiresAt.Equal(time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("parsed %+v", k)
	}

	for name, tc := range map[string]struct {
		body  string
		check func(KeyInfo) bool
	}{
		"unlimited": {`{"data":{"limit":null,"limit_remaining":null,"usage":3,"expires_at":null}}`, func(k KeyInfo) bool {
			return k.Limit == nil && k.LimitRemaining == nil && k.ExpiresAt.IsZero() && k.Usage == 3
		}},
		"provisioning": {`{"data":{"is_provisioning_key":true}}`, func(k KeyInfo) bool { return k.Provisioning }},
		"management":   {`{"data":{"is_management_key":true}}`, func(k KeyInfo) bool { return k.Provisioning }},
		"wrong types":  {`{"data":{"usage":"lots","limit":"100","is_free_tier":"yes","limit_reset":7,"expires_at":"soon"}}`, func(k KeyInfo) bool { return k == KeyInfo{} }},
		"free tier":    {`{"data":{"is_free_tier":true,"limit_remaining":0}}`, func(k KeyInfo) bool { return k.IsFreeTier && k.LimitRemaining != nil && *k.LimitRemaining == 0 }},
	} {
		body.Store(tc.body)
		k, err := CheckKey(ctx, "sk-or-v1-test")
		if err != nil || !tc.check(k) {
			t.Errorf("%s: %+v, %v", name, k, err)
		}
	}

	for _, s := range []int32{http.StatusUnauthorized, http.StatusForbidden} {
		status.Store(s)
		body.Store(`{"error":{"message":"User not found.","code":401}}`)
		if _, err := CheckKey(ctx, "sk-or-v1-test"); !errors.Is(err, ErrKeyRejected) {
			t.Errorf("HTTP %d: err = %v, want ErrKeyRejected", s, err)
		}
	}
	for _, s := range []int32{http.StatusInternalServerError, http.StatusFound} {
		status.Store(s)
		_, err := CheckKey(ctx, "sk-or-v1-test")
		if err == nil || errors.Is(err, ErrKeyRejected) || !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", s)) {
			t.Errorf("HTTP %d: err = %v, want a transient error naming the status", s, err)
		}
	}
	status.Store(http.StatusOK)
	for _, b := range []string{`not json`, `{"foo":1}`, `{"data":null}`, `{"data":[1]}`, `{"data":{}}` + strings.Repeat(" ", 64<<10)} {
		body.Store(b)
		if _, err := CheckKey(ctx, "sk-or-v1-test"); err == nil {
			t.Errorf("body %.20q: no error", b)
		}
	}
}

// AC2: credit is fetched at most once a minute per credential and key, a
// failure is remembered for a minute while the last good reading is served,
// and entries are bounded, keyed by key hash and dropped by Forget.
func TestCreditCache(t *testing.T) {
	at := clock(t)
	var hits atomic.Int32
	var fail atomic.Bool
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		fmt.Fprintf(w, `{"data":{"usage":%d}}`, len(r.Header.Get("Authorization")))
	})
	ctx := context.Background()

	if _, _, ok := Cached("cred_a", "sk-or-v1-test"); ok {
		t.Fatal("a reading before any fetch")
	}
	k, checked, ok := Credit(ctx, "cred_a", "sk-or-v1-test")
	first := checked
	if !ok || k.Usage != float64(len("Bearer sk-or-v1-test")) || hits.Load() != 1 {
		t.Fatalf("first read: %+v %v hits=%d", k, ok, hits.Load())
	}
	advance(at, 30*time.Second)
	if _, checked, ok := Credit(ctx, "cred_a", "sk-or-v1-test"); !ok || !checked.Equal(first) || hits.Load() != 1 {
		t.Fatalf("within a minute: refetched (hits=%d)", hits.Load())
	}

	advance(at, 31*time.Second)
	fail.Store(true)
	if _, checked, ok := Credit(ctx, "cred_a", "sk-or-v1-test"); !ok || !checked.Equal(first) || hits.Load() != 2 {
		t.Fatalf("failed refresh: ok=%v checked=%v hits=%d", ok, checked, hits.Load())
	}
	advance(at, 30*time.Second)
	if _, _, ok := Credit(ctx, "cred_a", "sk-or-v1-test"); !ok || hits.Load() != 2 {
		t.Fatalf("failure not remembered: hits=%d", hits.Load())
	}
	if _, _, ok := Credit(ctx, "cred_never", "sk-or-v1-other"); ok || hits.Load() != 3 {
		t.Fatalf("a reading that never succeeded: ok=%v hits=%d", ok, hits.Load())
	}

	fail.Store(false)
	advance(at, 31*time.Second)
	if k, _, ok := Credit(ctx, "cred_a", "sk-or-v1-rotated"); !ok || k.Usage != float64(len("Bearer sk-or-v1-rotated")) || hits.Load() != 4 {
		t.Fatalf("new key under the same credential: %+v hits=%d", k, hits.Load())
	}
	if _, _, ok := Cached("cred_a", "sk-or-v1-test"); ok {
		t.Fatal("the old key's reading is still served")
	}

	Forget("cred_a")
	if _, _, ok := Cached("cred_a", "sk-or-v1-rotated"); ok {
		t.Fatal("Forget kept the reading")
	}
	if _, _, ok := Credit(ctx, "cred_a", "sk-or-v1-rotated"); !ok || hits.Load() != 5 {
		t.Fatalf("after Forget: hits=%d", hits.Load())
	}

	resetCaches()
	for i := range creditMax + 1 {
		advance(at, time.Millisecond)
		Credit(ctx, fmt.Sprintf("cred_%03d", i), "sk-or-v1-test")
	}
	if _, _, ok := Cached("cred_000", "sk-or-v1-test"); ok {
		t.Fatal("the oldest entry survived past the bound")
	}
	if _, _, ok := Cached(fmt.Sprintf("cred_%03d", creditMax), "sk-or-v1-test"); !ok {
		t.Fatal("the newest entry is missing")
	}
	credit.mu.Lock()
	n := len(credit.m)
	credit.mu.Unlock()
	if n != creditMax {
		t.Fatalf("%d entries, want %d", n, creditMax)
	}
}

// Concurrent readers of one credential share a single /key request.
func TestCreditSingleFlight(t *testing.T) {
	var hits atomic.Int32
	release := make(chan struct{})
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		<-release
		fmt.Fprint(w, `{"data":{"usage":1}}`)
	})
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if _, _, ok := Credit(context.Background(), "cred_a", "sk-or-v1-test"); !ok {
				t.Error("no reading")
			}
		})
	}
	for hits.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if hits.Load() != 1 {
		t.Fatalf("%d requests, want 1", hits.Load())
	}
}

// R9: a catalogue with no usable model is an error, never cached, so the last
// good list keeps being served.
func TestCatalogueEmptyIsAnError(t *testing.T) {
	at := clock(t)
	var empty atomic.Bool
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		if empty.Load() {
			fmt.Fprint(w, `{"data":[{"id":"d/no-tools","supported_parameters":["max_tokens"]}]}`)
			return
		}
		fmt.Fprint(w, catalogueBody())
	})
	if list, err := Catalogue(context.Background()); err != nil || len(list) != 6 {
		t.Fatalf("first fetch: %d models, err=%v", len(list), err)
	}
	advance(at, time.Hour+time.Second)
	empty.Store(true)
	if list, err := Catalogue(context.Background()); err != nil || len(list) != 6 {
		t.Fatalf("empty refresh: %d models, err=%v, want the last good list", len(list), err)
	}
	resetCaches()
	if _, err := Catalogue(context.Background()); err == nil || !strings.Contains(err.Error(), "no model with tool calling") {
		t.Fatalf("no good list: err = %v", err)
	}
}
