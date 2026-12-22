package asn

import (
	"context"
	"net"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"requiems-api/platform/httpx"
)

// BatchASNRequest is the input for the batch ASN lookup endpoint.
type BatchASNRequest struct {
	IPs []string `json:"ips" validate:"required,min=1,max=50,dive,ip"`
}

// BillableUnits implements httpx.Billable: one credit per item.
func (r BatchASNRequest) BillableUnits() int { return len(r.IPs) }

func RegisterRoutes(r chi.Router, svc *Service) {
	handler := httpx.Guard(svc, func(w http.ResponseWriter, r *http.Request) {
		ipStr := chi.URLParam(r, "ip")

		if ipStr == "" {
			ipStr = httpx.ClientIP(r)
		}

		ip := net.ParseIP(ipStr)

		if ip == nil {
			httpx.Error(w, http.StatusBadRequest, "bad_request", "invalid IP address")
			return
		}

		result, err := svc.CheckASN(r.Context(), ip.String())

		if err != nil {
			if strings.Contains(err.Error(), "private/reserved") {
				httpx.JSON(w, http.StatusOK, IPAddressASNResponse{IP: ip.String()})
				return
			}

			httpx.Error(w, http.StatusInternalServerError, "internal_error", "internal error")
			return
		}

		httpx.JSON(w, http.StatusOK, result)
	})

	r.Get("/ip/asn/{ip}", handler)
	r.Get("/ip/asn", handler)

	r.Post("/ip/asn/batch", httpx.Guard(svc, httpx.HandleBatch(
		func(ctx context.Context, req BatchASNRequest) (httpx.BatchResponse[BatchASNItem], error) {
			return httpx.BatchResponse[BatchASNItem]{Results: svc.CheckASNBatch(ctx, req.IPs)}, nil
		},
	)))
}
