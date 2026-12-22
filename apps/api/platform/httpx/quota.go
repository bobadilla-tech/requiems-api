package httpx

import (
	"context"
	"errors"
	"net/http"
)

// Billable is implemented by requests charged per item. Handle and HandleBatch
// reserve that many quota credits before running the endpoint, so a request
// larger than the remaining quota is rejected instead of overshooting it.
type Billable interface {
	BillableUnits() int
}

// ErrQuotaExceeded is returned by a CreditReserver when the reservation would
// take the caller over their quota. Nothing extra is reserved.
var ErrQuotaExceeded = errors.New("monthly request quota exceeded")

// CreditReserver raises the current request's quota reservation to total
// credits.
type CreditReserver func(ctx context.Context, total int64) error

type creditReserverKey struct{}

// WithCreditReserver installs the reserver used for Billable requests. The
// usage quota middleware owns it.
func WithCreditReserver(ctx context.Context, reserve CreditReserver) context.Context {
	return context.WithValue(ctx, creditReserverKey{}, reserve)
}

// reserveCredits reserves quota for a Billable request. It reports false after
// writing the error response. Requests that are not Billable, or that run
// without a reserver, pass through.
func reserveCredits(w http.ResponseWriter, r *http.Request, req any) bool {
	billable, ok := req.(Billable)
	if !ok {
		return true
	}

	reserve, ok := r.Context().Value(creditReserverKey{}).(CreditReserver)
	if !ok {
		return true
	}

	err := reserve(r.Context(), int64(billable.BillableUnits()))
	switch {
	case err == nil:
		return true
	case errors.Is(err, ErrQuotaExceeded):
		Error(w, http.StatusTooManyRequests, "quota_exceeded", "Monthly request quota exceeded")
	default:
		Error(w, http.StatusServiceUnavailable, "service_unavailable", "Usage tracking temporarily unavailable")
	}

	return false
}
