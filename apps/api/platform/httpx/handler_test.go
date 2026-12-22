package httpx_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"requiems-api/platform/httpx"
	"requiems-api/platform/svcerr"
)

// handleReq / handleRes are minimal request and response types used across
// Handle and HandleBatch tests.
type handleReq struct {
	Name string `json:"name" validate:"required"`
}

func (handleReq) BillableUnits() int { return 1 }

type handleRes struct {
	Greeting string `json:"greeting"`
}

func TestHandle_HappyPath(t *testing.T) {
	t.Parallel()

	h := httpx.Handle(func(_ context.Context, req handleReq) (handleRes, error) {
		return handleRes{Greeting: "hello " + req.Name}, nil
	})

	body := strings.NewReader(`{"name":"world"}`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	w := httptest.NewRecorder()
	h(w, r)

	require.Equal(t, http.StatusOK, w.Code)

	var resp httpx.Response[handleRes]
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, "hello world", resp.Data.Greeting)
}

func TestHandle_MalformedJSON_Returns400(t *testing.T) {
	t.Parallel()

	h := httpx.Handle(func(_ context.Context, req handleReq) (handleRes, error) {
		return handleRes{}, nil
	})

	body := strings.NewReader(`not-json`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandle_ValidationFailure_Returns422(t *testing.T) {
	t.Parallel()

	h := httpx.Handle(func(_ context.Context, req handleReq) (handleRes, error) {
		return handleRes{}, nil
	})

	// name is required but absent
	body := strings.NewReader(`{}`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)

	var resp httpx.ErrorResponse
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, "validation_failed", resp.Error)
	assert.NotEmpty(t, resp.Fields)
}

func TestHandle_SvcError_MapsStatus(t *testing.T) {
	t.Parallel()

	h := httpx.Handle(func(_ context.Context, req handleReq) (handleRes, error) {
		return handleRes{}, svcerr.NotFound("not_found", "resource not found")
	})

	body := strings.NewReader(`{"name":"x"}`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusNotFound, w.Code)

	var resp httpx.ErrorResponse
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, "not_found", resp.Error)
}

func TestHandle_InternalError_Returns500(t *testing.T) {
	t.Parallel()

	h := httpx.Handle(func(_ context.Context, req handleReq) (handleRes, error) {
		return handleRes{}, errors.New("boom")
	})

	body := strings.NewReader(`{"name":"x"}`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusInternalServerError, w.Code)

	var resp httpx.ErrorResponse
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, "internal_error", resp.Error)
}

func TestHandleBatch_HappyPath_SetsUsageCountHeader(t *testing.T) {
	t.Parallel()

	h := httpx.HandleBatch(func(_ context.Context, req handleReq) (httpx.BatchResponse[handleRes], error) {
		items := []handleRes{{Greeting: "a"}, {Greeting: "b"}, {Greeting: "c"}, {Greeting: "d"}, {Greeting: "e"}}
		return httpx.BatchResponse[handleRes]{Results: items}, nil
	})

	body := strings.NewReader(`{"name":"batch"}`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	w := httptest.NewRecorder()
	h(w, r)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "5", w.Header().Get("X-Usage-Count"))
}

func TestHandleBatch_AutoSetsTotal(t *testing.T) {
	t.Parallel()

	h := httpx.HandleBatch(func(_ context.Context, req handleReq) (httpx.BatchResponse[handleRes], error) {
		return httpx.BatchResponse[handleRes]{Results: []handleRes{{Greeting: "x"}, {Greeting: "y"}}}, nil
	})

	body := strings.NewReader(`{"name":"batch"}`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	w := httptest.NewRecorder()
	h(w, r)

	require.Equal(t, http.StatusOK, w.Code)

	var resp httpx.Response[httpx.BatchResponse[handleRes]]
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.Equal(t, 2, resp.Data.Total)
}

func TestHandleBatch_ValidationFailure_Returns422(t *testing.T) {
	t.Parallel()

	h := httpx.HandleBatch(func(_ context.Context, req handleReq) (httpx.BatchResponse[handleRes], error) {
		return httpx.BatchResponse[handleRes]{}, nil
	})

	body := strings.NewReader(`{}`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestHandleBatch_SvcError_MapsStatus(t *testing.T) {
	t.Parallel()

	h := httpx.HandleBatch(func(_ context.Context, req handleReq) (httpx.BatchResponse[handleRes], error) {
		return httpx.BatchResponse[handleRes]{}, svcerr.Upstream("upstream_error", "upstream down")
	})

	body := strings.NewReader(`{"name":"x"}`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestHandleBatch_InternalError_Returns500(t *testing.T) {
	t.Parallel()

	h := httpx.HandleBatch(func(_ context.Context, req handleReq) (httpx.BatchResponse[handleRes], error) {
		return httpx.BatchResponse[handleRes]{}, errors.New("unexpected")
	})

	body := strings.NewReader(`{"name":"x"}`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandle_BodyTooLarge_Returns400(t *testing.T) {
	t.Parallel()

	h := httpx.Handle(func(_ context.Context, req handleReq) (handleRes, error) {
		return handleRes{}, nil
	})

	big := strings.NewReader(`{"name":"` + strings.Repeat("x", 1<<20+1) + `"}`)
	r := httptest.NewRequest(http.MethodPost, "/", big)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusBadRequest, w.Code)

	var resp httpx.ErrorResponse
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Contains(t, resp.Message, "too large")
}

// ---- HandleGet tests ----

type getReq struct {
	Name string `query:"name" validate:"required"`
}

type getReqWithDefault struct {
	Limit int `query:"limit" validate:"min=1,max=100"`
}

func TestHandleGet_HappyPath(t *testing.T) {
	t.Parallel()

	h := httpx.HandleGet(func(_ context.Context, req getReq) (handleRes, error) {
		return handleRes{Greeting: "hello " + req.Name}, nil
	})

	r := httptest.NewRequest(http.MethodGet, "/?name=world", http.NoBody)
	w := httptest.NewRecorder()
	h(w, r)

	require.Equal(t, http.StatusOK, w.Code)

	var resp httpx.Response[handleRes]
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, "hello world", resp.Data.Greeting)
}

func TestHandleGet_DefaultApplied(t *testing.T) {
	t.Parallel()

	var gotLimit int
	h := httpx.HandleGet(func(_ context.Context, req getReqWithDefault) (handleRes, error) {
		gotLimit = req.Limit
		return handleRes{}, nil
	}, getReqWithDefault{Limit: 50})

	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	w := httptest.NewRecorder()
	h(w, r)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 50, gotLimit)
}

func TestHandleGet_DefaultOverriddenByQuery(t *testing.T) {
	t.Parallel()

	var gotLimit int
	h := httpx.HandleGet(func(_ context.Context, req getReqWithDefault) (handleRes, error) {
		gotLimit = req.Limit
		return handleRes{}, nil
	}, getReqWithDefault{Limit: 50})

	r := httptest.NewRequest(http.MethodGet, "/?limit=10", http.NoBody)
	w := httptest.NewRecorder()
	h(w, r)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 10, gotLimit)
}

func TestHandleGet_ValidationFailure_Returns422(t *testing.T) {
	t.Parallel()

	h := httpx.HandleGet(func(_ context.Context, req getReq) (handleRes, error) {
		return handleRes{}, nil
	})

	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)

	var resp httpx.ErrorResponse
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, "validation_failed", resp.Error)
	assert.NotEmpty(t, resp.Fields)
}

func TestHandleGet_ParseError_Returns400(t *testing.T) {
	t.Parallel()

	h := httpx.HandleGet(func(_ context.Context, req getReqWithDefault) (handleRes, error) {
		return handleRes{}, nil
	})

	r := httptest.NewRequest(http.MethodGet, "/?limit=notanumber", http.NoBody)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleGet_SvcError_MapsStatus(t *testing.T) {
	t.Parallel()

	h := httpx.HandleGet(func(_ context.Context, req getReq) (handleRes, error) {
		return handleRes{}, svcerr.NotFound("not_found", "not found")
	})

	r := httptest.NewRequest(http.MethodGet, "/?name=x", http.NoBody)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusNotFound, w.Code)

	var resp httpx.ErrorResponse
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, "not_found", resp.Error)
}

func TestHandleGet_UpstreamSvcError_Returns503(t *testing.T) {
	t.Parallel()

	h := httpx.HandleGet(func(_ context.Context, req getReq) (handleRes, error) {
		return handleRes{}, svcerr.Upstream("upstream_error", "service unavailable")
	})

	r := httptest.NewRequest(http.MethodGet, "/?name=x", http.NoBody)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestHandleGet_InternalError_Returns500(t *testing.T) {
	t.Parallel()

	h := httpx.HandleGet(func(_ context.Context, req getReq) (handleRes, error) {
		return handleRes{}, errors.New("unexpected")
	})

	r := httptest.NewRequest(http.MethodGet, "/?name=x", http.NoBody)
	w := httptest.NewRecorder()
	h(w, r)

	assert.Equal(t, http.StatusInternalServerError, w.Code)

	var resp httpx.ErrorResponse
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, "internal_error", resp.Error)
}

func TestHandleBatch_ReservationOutcomes(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		err    error
		status int
		ran    bool
	}{
		"reserved":      {nil, http.StatusOK, true},
		"over quota":    {httpx.ErrQuotaExceeded, http.StatusTooManyRequests, false},
		"store failure": {errors.New("redis down"), http.StatusServiceUnavailable, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var ran bool
			var reserved int64
			h := httpx.HandleBatch(func(_ context.Context, _ handleReq) (httpx.BatchResponse[handleRes], error) {
				ran = true
				return httpx.BatchResponse[handleRes]{}, nil
			})

			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"x"}`))
			r = r.WithContext(httpx.WithCreditReserver(r.Context(), func(_ context.Context, total int64) error {
				reserved = total
				return tc.err
			}))
			w := httptest.NewRecorder()
			h(w, r)

			assert.Equal(t, tc.status, w.Code)
			assert.Equal(t, tc.ran, ran)
			assert.EqualValues(t, 1, reserved)
		})
	}
}
