package boundless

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

// fake serves a test Boundless: h answers every request, and the package
// points at it (caches cleared) until the test ends.
func fake(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	restore := SetBaseURLForTest(srv.URL)
	t.Cleanup(func() { restore(); srv.Close() })
}

// clock replaces the package clock with a settable one for the test.
func clock(t *testing.T) *atomic.Int64 {
	t.Helper()
	var at atomic.Int64
	at.Store(time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC).UnixNano())
	prev := now
	now = func() time.Time { return time.Unix(0, at.Load()) }
	t.Cleanup(func() { now = prev })
	return &at
}

func advance(at *atomic.Int64, d time.Duration) { at.Add(int64(d)) }

// entry builds one /v1/model/info entry.
func entry(name, info string) string {
	return `{"model_name":"` + name + `","model_info":{` + info + `}}`
}

const zdrTools = `"data_retention":"zdr","supports_function_calling":true`

var catalogueFixture = `{"data":[` + strings.Join([]string{
	entry("z-ai/glm-5.3-flash", zdrTools+`,"max_input_tokens":202752,"input_cost_per_token":0.0000004,"output_cost_per_token":0.0000016`),
	entry("glm-5.3-flash", zdrTools+`,"max_input_tokens":202752`),
	entry("moonshotai/kimi-k3.1-pro", zdrTools+`,"max_input_tokens":1048576,"input_cost_per_token":-1,"output_cost_per_token":"0.000003"`),
	entry("solo-model", zdrTools),
	entry("Mixed/Case", zdrTools+`,"max_input_tokens":-5`),
	entry("wide/window", zdrTools+`,"max_input_tokens":"1M"`),
	entry("claude-fable-5.2", `"data_retention":"non-zdr","supports_function_calling":true,"max_input_tokens":1000000`),
	entry("convaiinnovations/laya", `"data_retention":"zdr","supports_function_calling":false`),
	entry("x/tools-string", `"data_retention":"zdr","supports_function_calling":"true"`),
	entry("x/no-retention", `"supports_function_calling":true`),
	entry("x/zdr-upper", `"data_retention":"ZDR","supports_function_calling":true`),
	entry("x/suffixed[1M]", zdrTools),
	entry("Claude-Boundless-x", zdrTools),
	entry("bad id", zdrTools),
	entry("k\u202ebad/x", zdrTools),
	entry("z-ai/glm-5.3-flash", zdrTools+`,"max_input_tokens":1`),
	`{"model_name":42,"model_info":{` + zdrTools + `}}`,
	`{"model_name":"x/info-missing"}`,
	`"not an object"`,
}, ",") + `]}`

// AC2: only zero-retention, tool-calling entries survive; a bare alias of a
// kept namespaced ID is dropped; windows are never guessed; prices are per
// million tokens; IDs are sanitised. /v1/models is never asked.
func TestCatalogueFilter(t *testing.T) {
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/model/info" || r.Header.Get("Authorization") != "Bearer bl-test-key" {
			t.Errorf("unexpected request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, catalogueFixture)
	})
	got, err := Catalogue(context.Background(), "bl-test-key")
	if err != nil {
		t.Fatal(err)
	}
	want := []Model{
		{ID: "Mixed/Case", Name: "Mixed/Case"},
		{ID: "moonshotai/kimi-k3.1-pro", Name: "moonshotai/kimi-k3.1-pro", ContextLength: 1048576},
		{ID: "solo-model", Name: "solo-model"},
		{ID: "wide/window", Name: "wide/window"},
		{ID: "z-ai/glm-5.3-flash", Name: "z-ai/glm-5.3-flash", ContextLength: 202752, PromptPrice: 0.4, CompletionPrice: 1.6},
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

// AC2: an empty filtered list is an error that replaces nothing; a failure
// serves the key's last good list for an hour, then the error; the body is
// capped at 1 MiB and entries at 1,000.
func TestCatalogueFailures(t *testing.T) {
	at := clock(t)
	var mode atomic.Int32 // 0 good, 1 empty, 2 down
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		switch mode.Load() {
		case 1:
			fmt.Fprint(w, `{"data":[`+entry("claude-opus", `"data_retention":"non-zdr","supports_function_calling":true`)+`]}`)
		case 2:
			http.Error(w, "down", http.StatusBadGateway)
		default:
			fmt.Fprint(w, catalogueFixture)
		}
	})
	ctx := context.Background()
	if _, err := Catalogue(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	advance(at, 11*time.Minute)
	mode.Store(1)
	if list, err := Catalogue(ctx, "k"); err != nil || len(list) != 5 {
		t.Fatalf("empty refresh: %d models, %v; want the last good list", len(list), err)
	}
	mode.Store(2)
	advance(at, 40*time.Minute)
	if list, err := Catalogue(ctx, "k"); err != nil || len(list) != 5 {
		t.Fatalf("failed refresh at 51 min: %d models, %v", len(list), err)
	}
	advance(at, 10*time.Minute)
	if _, err := Catalogue(ctx, "k"); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("failed refresh after an hour: %v", err)
	}
	mode.Store(1)
	if _, err := Catalogue(ctx, "other"); err == nil || !strings.Contains(err.Error(), "no zero-retention model with tool calling") {
		t.Fatalf("empty first fetch: %v", err)
	}

	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":[`+strings.Repeat(" ", 1<<20)+`]}`)
	})
	if _, err := Catalogue(ctx, "k"); err == nil || !strings.Contains(err.Error(), "1 MiB") {
		t.Fatalf("body cap: %v", err)
	}
	many := make([]string, 1200)
	for i := range many {
		many[i] = entry(fmt.Sprintf("v/m%04d", i), zdrTools)
	}
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":[`+strings.Join(many, ",")+`]}`)
	})
	if list, err := Catalogue(ctx, "k"); err != nil || len(list) != 1000 {
		t.Fatalf("entry cap: %d models, %v", len(list), err)
	}
	for _, body := range []string{`not json`, `{"foo":1}`, `{"data":{}}`} {
		fake(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) })
		if _, err := Catalogue(ctx, "k"); err == nil {
			t.Errorf("body %q: no error", body)
		}
	}
}

// AC2: the cache is per key (SHA-256), ten minutes long and bounded to 16
// keys, oldest fetch first; a rejected key loses its entry.
func TestCataloguePerKeyCache(t *testing.T) {
	at := clock(t)
	var hits atomic.Int32
	var rejectB atomic.Bool
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if key == "key-b" && rejectB.Load() {
			http.Error(w, `{"error":{"message":"invalid key"}}`, http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"data":[`+entry("only/"+key, zdrTools)+`]}`)
	})
	ctx := context.Background()
	a, err := Catalogue(ctx, "key-a")
	if err != nil || len(a) != 1 || a[0].ID != "only/key-a" {
		t.Fatalf("key-a: %+v, %v", a, err)
	}
	b, err := Catalogue(ctx, "key-b")
	if err != nil || len(b) != 1 || b[0].ID != "only/key-b" {
		t.Fatalf("key-b: %+v, %v; one key's list leaked to another", b, err)
	}
	advance(at, 9*time.Minute)
	if _, err := Catalogue(ctx, "key-a"); err != nil || hits.Load() != 2 {
		t.Fatalf("within ten minutes: hits=%d, %v", hits.Load(), err)
	}
	advance(at, 2*time.Minute)
	if _, err := Catalogue(ctx, "key-a"); err != nil || hits.Load() != 3 {
		t.Fatalf("after ten minutes: hits=%d, %v", hits.Load(), err)
	}

	rejectB.Store(true)
	for _, s := range []int{1, 2} {
		if _, err := Catalogue(ctx, "key-b"); !errors.Is(err, ErrKeyRejected) {
			t.Fatalf("rejected key, call %d: %v; the old list must not be served", s, err)
		}
	}
	if hits.Load() != 5 {
		t.Fatalf("a rejected key was cached: hits=%d", hits.Load())
	}

	resetCaches()
	for i := range maxCatalogueKeys + 1 {
		advance(at, time.Second)
		if _, err := Catalogue(ctx, fmt.Sprintf("k%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	cat.mu.Lock()
	n := len(cat.m)
	cat.mu.Unlock()
	if n != maxCatalogueKeys {
		t.Fatalf("%d cached keys, want %d", n, maxCatalogueKeys)
	}
	before := hits.Load()
	if _, err := Catalogue(ctx, fmt.Sprintf("k%02d", maxCatalogueKeys)); err != nil || hits.Load() != before {
		t.Fatalf("the newest key was refetched: hits %d → %d", before, hits.Load())
	}
	if _, err := Catalogue(ctx, "k00"); err != nil || hits.Load() != before+1 {
		t.Fatalf("the oldest key survived the bound: hits %d → %d", before, hits.Load())
	}
}

// AC2: concurrent callers with one key share one in-flight fetch.
func TestCatalogueSingleFlight(t *testing.T) {
	var hits atomic.Int32
	release := make(chan struct{})
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		<-release
		fmt.Fprint(w, catalogueFixture)
	})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if list, err := Catalogue(context.Background(), "k"); err != nil || len(list) != 5 {
				t.Errorf("%d models, %v", len(list), err)
			}
		})
	}
	for hits.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond) // let the other callers queue on the flight
	close(release)
	wg.Wait()
	if hits.Load() != 1 {
		t.Fatalf("%d fetches for concurrent callers, want 1", hits.Load())
	}
}

const creditsFixture = `{"balance":12.5,"currency":"USD","key":{"limit":50,"spent":7.25},
 "plan":{"name":"Pro","allowance":100,"used":40.5,"left":59.5,"percent":40.5,"period_end":"2027-01-01T00:00:00Z",
 "price":100,"status":"active","overage":false,"tier":"pro","team_credits":0},"total_credits":112.5,"total_spent":47.75}`

// AC2: /v1/credits is type-checked; 401/403 reject the key, anything else is
// transient; a plan without a positive allowance reads as no plan.
func TestCheckKey(t *testing.T) {
	var status atomic.Int32
	var body atomic.Value
	status.Store(http.StatusOK)
	body.Store(creditsFixture)
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/credits" || r.Header.Get("Authorization") != "Bearer bl-test-key" {
			t.Errorf("unexpected request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if status.Load() == http.StatusFound {
			http.Redirect(w, r, "/v1/credits-moved", http.StatusFound)
			return
		}
		w.WriteHeader(int(status.Load()))
		fmt.Fprint(w, body.Load().(string))
	})
	ctx := context.Background()
	c, err := CheckKey(ctx, "bl-test-key")
	if err != nil {
		t.Fatal(err)
	}
	if c.Balance != 12.5 || c.KeyLimit == nil || *c.KeyLimit != 50 || c.KeySpent != 7.25 || c.Plan == nil ||
		*c.Plan != (Plan{Name: "Pro", Allowance: 100, Used: 40.5, Left: 59.5, Percent: 40.5,
			PeriodEnd: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Status: "active"}) {
		t.Fatalf("parsed %+v plan %+v", c, c.Plan)
	}
	for name, tc := range map[string]struct {
		body  string
		check func(Credits) bool
	}{
		"no plan":     {`{"balance":3,"key":{"limit":null,"spent":1}}`, func(c Credits) bool { return c.Plan == nil && c.KeyLimit == nil && c.Balance == 3 && c.KeySpent == 1 }},
		"allowance 0": {`{"balance":0,"plan":{"name":"Free","allowance":0,"used":0}}`, func(c Credits) bool { return c.Plan == nil }},
		"bad period":  {`{"plan":{"name":"Pro","allowance":10,"period_end":"soon","status":"past_due"}}`, func(c Credits) bool { return c.Plan != nil && c.Plan.PeriodEnd.IsZero() && c.Plan.Status == "past_due" }},
		"wrong types": {`{"balance":"12","key":{"limit":"50","spent":"1"},"plan":{"allowance":"100"}}`, func(c Credits) bool { return c.Balance == 0 && c.KeyLimit == nil && c.KeySpent == 0 && c.Plan == nil }},
		"name clean":  {`{"plan":{"name":"Pro\u001b[31m\u202e","allowance":1}}`, func(c Credits) bool { return c.Plan != nil && c.Plan.Name == "Pro[31m" }},
	} {
		body.Store(tc.body)
		if c, err := CheckKey(ctx, "bl-test-key"); err != nil || !tc.check(c) {
			t.Errorf("%s: %+v, %v", name, c, err)
		}
	}
	for _, s := range []int32{http.StatusUnauthorized, http.StatusForbidden} {
		status.Store(s)
		if _, err := CheckKey(ctx, "bl-test-key"); !errors.Is(err, ErrKeyRejected) {
			t.Errorf("HTTP %d: err = %v, want ErrKeyRejected", s, err)
		}
	}
	for _, s := range []int32{http.StatusInternalServerError, http.StatusFound} {
		status.Store(s)
		_, err := CheckKey(ctx, "bl-test-key")
		if err == nil || errors.Is(err, ErrKeyRejected) || !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", s)) {
			t.Errorf("HTTP %d: err = %v, want a transient error naming the status", s, err)
		}
	}
	status.Store(http.StatusOK)
	for _, b := range []string{`not json`, `null`, `[1]`, `{}` + strings.Repeat(" ", 64<<10)} {
		body.Store(b)
		if _, err := CheckKey(ctx, "bl-test-key"); err == nil {
			t.Errorf("body %.20q: no error", b)
		}
	}
}

// AC2: credits are read at most once a minute per credential and key, a
// failure is remembered for a minute while the last good reading is served,
// and Forget drops the reading.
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
		fmt.Fprintf(w, `{"balance":%d}`, len(r.Header.Get("Authorization")))
	})
	ctx := context.Background()
	if _, _, ok := Cached("cred_a", "bl-key"); ok {
		t.Fatal("a reading before any fetch")
	}
	c, first, ok := Credit(ctx, "cred_a", "bl-key")
	if !ok || c.Balance != float64(len("Bearer bl-key")) || hits.Load() != 1 {
		t.Fatalf("first read: %+v %v hits=%d", c, ok, hits.Load())
	}
	advance(at, 30*time.Second)
	if _, checked, ok := Credit(ctx, "cred_a", "bl-key"); !ok || !checked.Equal(first) || hits.Load() != 1 {
		t.Fatalf("within a minute: refetched (hits=%d)", hits.Load())
	}
	advance(at, 31*time.Second)
	fail.Store(true)
	if _, checked, ok := Credit(ctx, "cred_a", "bl-key"); !ok || !checked.Equal(first) || hits.Load() != 2 {
		t.Fatalf("failed refresh: ok=%v hits=%d", ok, hits.Load())
	}
	advance(at, 30*time.Second)
	if _, _, ok := Credit(ctx, "cred_a", "bl-key"); !ok || hits.Load() != 2 {
		t.Fatalf("failure not remembered: hits=%d", hits.Load())
	}
	fail.Store(false)
	advance(at, 31*time.Second)
	if c, _, ok := Credit(ctx, "cred_a", "bl-rotated"); !ok || c.Balance != float64(len("Bearer bl-rotated")) || hits.Load() != 3 {
		t.Fatalf("new key under the same credential: %+v hits=%d", c, hits.Load())
	}
	if _, _, ok := Cached("cred_a", "bl-key"); ok {
		t.Fatal("the old key's reading is still served")
	}
	Forget("cred_a")
	if _, _, ok := Cached("cred_a", "bl-rotated"); ok {
		t.Fatal("Forget kept the reading")
	}
	resetCaches()
	for i := range creditMax + 1 {
		advance(at, time.Millisecond)
		Credit(ctx, fmt.Sprintf("cred_%03d", i), "bl-key")
	}
	if _, _, ok := Cached("cred_000", "bl-key"); ok {
		t.Fatal("the oldest entry survived past the bound")
	}
}

// The test hook refuses to run outside a test binary; inside one it works.
func TestSetBaseURLForTestRestores(t *testing.T) {
	restore := SetBaseURLForTest("http://127.0.0.1:1")
	if base() != "http://127.0.0.1:1" {
		t.Fatalf("base = %q", base())
	}
	restore()
	if base() != "https://api.inference.boundless.network" {
		t.Fatalf("restored base = %q", base())
	}
}
