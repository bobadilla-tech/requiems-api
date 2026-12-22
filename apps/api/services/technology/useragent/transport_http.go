package useragent

import (
	"context"

	"github.com/go-chi/chi/v5"

	"requiems-api/platform/httpx"
)

// ParseRequest holds the query parameters for the user agent parse endpoint.
type ParseRequest struct {
	UA string `query:"ua" validate:"required"`
}

// BatchParseRequest holds the body for validating multiple user agents at once.
type BatchParseRequest struct {
	UserAgents []string `json:"user_agents" validate:"required,min=1,max=50,dive,required"`
}

// BillableUnits implements httpx.Billable: one credit per item.
func (r BatchParseRequest) BillableUnits() int { return len(r.UserAgents) }

// BatchParseItem represents the parsed result for a single user agent in a batch request.
type BatchParseItem struct {
	UserAgent string `json:"user_agent"`
	Data      Result `json:"data"`
}

func RegisterRoutes(r chi.Router, svc *Service) {
	r.Get("/useragent", httpx.HandleGet(func(ctx context.Context, req ParseRequest) (Result, error) {
		return svc.Parse(req.UA), nil
	}))
	r.Post("/useragent/batch", httpx.HandleBatch(
		func(ctx context.Context, req BatchParseRequest) (httpx.BatchResponse[BatchParseItem], error) {
			return httpx.BatchResponse[BatchParseItem]{Results: svc.ParseBatch(ctx, req.UserAgents)}, nil
		},
	))
}
