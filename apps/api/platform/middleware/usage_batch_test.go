package middleware

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"requiems-api/platform/httpx"
)

type quotaBatchRequest struct {
	Items []string `json:"items" validate:"required,min=1,max=50"`
}

func (r quotaBatchRequest) BillableUnits() int { return len(r.Items) }

// batchQuotaFixture runs HandleBatch behind UsageQuota for one user on a plan
// with the given monthly limit.
type batchQuotaFixture struct {
	pool     *pgxpool.Pool
	uq       *UsageQuota
	userID   int64
	plan     string
	handled  atomic.Int64
	batch    http.Handler
	single   http.Handler
	anchorAt time.Time
	requests atomic.Int64
}

func newBatchQuotaFixture(t *testing.T, limit int64, fn func() error) *batchQuotaFixture {
	t.Helper()

	f := &batchQuotaFixture{
		pool:     setupUsageTestDB(t),
		userID:   time.Now().UnixNano(),
		plan:     "batch-plan-" + randomHex(t, 4),
		anchorAt: time.Now(),
	}
	insertPlan(t, f.pool, f.plan, ptr(limit), nil)
	t.Cleanup(func() {
		_, _ = f.pool.Exec(context.Background(), `DELETE FROM usage_logs WHERE user_id = $1`, f.userID)
	})

	f.uq = NewUsageQuota(f.pool, setupAPIKeyAuthTestRedis(t), NewPlanCache(f.pool), nil)
	f.batch = f.uq.Middleware()(httpx.HandleBatch(
		func(_ context.Context, req quotaBatchRequest) (httpx.BatchResponse[string], error) {
			f.handled.Add(1)
			if fn != nil {
				if err := fn(); err != nil {
					return httpx.BatchResponse[string]{}, err
				}
			}
			return httpx.BatchResponse[string]{Results: req.Items}, nil
		},
	))
	f.single = f.uq.Middleware()(okHandler())

	return f
}

func (f *batchQuotaFixture) serve(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/test/batch", strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), apiKeyContextKey{}, APIKeyPrincipal{
		// A key per request: usage_logs dedups on (api_key_id, used_at,
		// endpoint), which concurrent requests can otherwise collide on.
		UserID: f.userID, APIKeyID: f.userID + f.requests.Add(1), Plan: f.plan, CurrentPeriodStart: f.anchorAt,
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

func (f *batchQuotaFixture) sendBatch(items int) *httptest.ResponseRecorder {
	body := `{"items":[` + strings.TrimSuffix(strings.Repeat(`"x",`, items), ",") + `]}`

	return f.serve(f.batch, body)
}

// used returns the Redis counter and the ledger total, which must agree.
func (f *batchQuotaFixture) used(t *testing.T) (counter, ledger int64) {
	t.Helper()

	key := fmt.Sprintf("usage:%d:%d", f.userID, cycleStart(f.anchorAt, time.Now()).Unix())
	counter, err := f.uq.rdb.Get(context.Background(), key).Int64()
	require.NoError(t, err)
	require.NoError(t, f.pool.QueryRow(context.Background(),
		`SELECT COALESCE(SUM(credits_used), 0) FROM usage_logs WHERE user_id = $1`, f.userID).Scan(&ledger))

	return counter, ledger
}

func (f *batchQuotaFixture) assertUsed(t *testing.T, want int64) {
	t.Helper()

	counter, ledger := f.used(t)
	assert.Equal(t, want, counter, "redis counter")
	assert.Equal(t, want, ledger, "usage_logs total")
}

func TestUsageQuota_BatchLargerThanRemainingIsRejectedWhole(t *testing.T) {
	f := newBatchQuotaFixture(t, 10, nil)

	require.Equal(t, http.StatusOK, f.sendBatch(9).Code)

	rec := f.sendBatch(50)
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Contains(t, rec.Body.String(), "quota_exceeded")
	assert.EqualValues(t, 1, f.handled.Load(), "rejected batch must not run")
	f.assertUsed(t, 9)

	// The rejection leaves the last credit usable.
	assert.Equal(t, http.StatusOK, f.serve(f.single, `{}`).Code)
	f.assertUsed(t, 10)
}

func TestUsageQuota_BatchExactlyFillingQuotaIsAccepted(t *testing.T) {
	f := newBatchQuotaFixture(t, 10, nil)

	assert.Equal(t, http.StatusOK, f.sendBatch(10).Code)
	f.assertUsed(t, 10)
	assert.Equal(t, http.StatusTooManyRequests, f.sendBatch(1).Code)
}

func TestUsageQuota_FailedBatchRefundsWholeReservation(t *testing.T) {
	for name, fail := range map[string]func() error{
		"error": func() error { return fmt.Errorf("boom") },
		"panic": func() error { panic("boom") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newBatchQuotaFixture(t, 10, fail)

			assert.Equal(t, http.StatusInternalServerError, f.sendBatch(7).Code)
			f.assertUsed(t, 0)
		})
	}
}

func TestUsageQuota_ConcurrentBatchesNeverExceedLimit(t *testing.T) {
	f := newBatchQuotaFixture(t, 100, nil)

	var (
		wg       sync.WaitGroup
		accepted atomic.Int64
	)
	for range 20 {
		wg.Go(func() {
			if f.sendBatch(30).Code == http.StatusOK {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()

	counter, ledger := f.used(t)
	assert.LessOrEqual(t, counter, int64(100))
	assert.Equal(t, accepted.Load()*30, counter)
	assert.Equal(t, counter, ledger)
	assert.Positive(t, accepted.Load())
}
