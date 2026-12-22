package mx

import (
	"context"
	"net"
	"net/http"
	"regexp"

	"github.com/go-chi/chi/v5"

	"requiems-api/platform/httpx"
	"requiems-api/platform/middleware"
)

type BatchRequest struct {
	Domains []string `json:"domains" validate:"required,min=1,max=50,dive,required,fqdn"`
}

// BillableUnits implements httpx.Billable: one credit per item.
func (r BatchRequest) BillableUnits() int { return len(r.Domains) }

// domainRe matches valid fully-qualified domain names.
var domainRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?)*\.[a-zA-Z]{2,}$`)

func RegisterRoutes(r chi.Router, svc *Service) {
	r.With(middleware.ValidateURLParam("domain", domainRe, "invalid domain name")).
		Get("/mx/{domain}", func(w http.ResponseWriter, r *http.Request) {
			domain := chi.URLParam(r, "domain")

			result, err := svc.Lookup(r.Context(), domain)

			if err != nil {
				if isDNSNotFound(err) {
					httpx.Error(w, http.StatusNotFound, "not_found", "no MX records found for domain")
					return
				}

				httpx.Error(w, http.StatusInternalServerError, "internal_error", "internal error")
				return
			}

			httpx.JSON(w, http.StatusOK, result)
		})

	r.Post("/mx/batch", httpx.HandleBatch(
		func(ctx context.Context, req BatchRequest) (httpx.BatchResponse[BatchLookupItem], error) {
			return httpx.BatchResponse[BatchLookupItem]{Results: svc.LookupBatch(ctx, req.Domains)}, nil
		},
	))
}

// Reports whether the error is a DNS "no such host" / NXDOMAIN error.
func isDNSNotFound(err error) bool {
	if dnsErr, ok := err.(*net.DNSError); ok {
		return dnsErr.IsNotFound
	}

	return false
}
