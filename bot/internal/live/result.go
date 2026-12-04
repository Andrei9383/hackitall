package live

import (
	"errors"
	"fmt"
	"strings"

	"hackitall/bot/internal/client"
	"hackitall/bot/internal/core"
)

// toResult turns the outcome of one request into a core.Result.
func toResult(a core.Action, err error) core.Result {
	r := core.Result{Action: a, OK: err == nil}
	if err == nil {
		return r
	}
	var ae *client.APIError
	if !errors.As(err, &ae) {
		r.Code, r.Msg = "ERROR", err.Error()
		return r
	}
	r.Msg = ae.Message()
	r.Code = ae.Body.Code
	switch {
	case ae.Status == 0:
		r.Code = "NETWORK"
	case ae.Status == 429 && r.Code != "CONTRACT_LIMIT":
		r.Code, r.RetryMs = "RATE_LIMITED", ae.RetryMs
		if r.RetryMs <= 0 {
			r.RetryMs = 1000
		}
	}
	if n, ok := ParseDurationLimit(r.Msg); ok {
		r.Code, r.Limit = "DURATION_LIMIT", n
	}
	if r.Code == "" {
		low := strings.ToLower(r.Msg)
		switch {
		case strings.Contains(low, "insufficient"):
			r.Code = "INSUFFICIENT_FUNDS"
		case ae.Status == 409 && strings.Contains(low, "only available during"):
			r.Code = "WRONG_PHASE"
		default:
			r.Code = fmt.Sprintf("HTTP_%d", ae.Status)
		}
	}
	return r
}
