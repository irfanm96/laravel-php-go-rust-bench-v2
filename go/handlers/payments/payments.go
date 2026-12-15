// Package payments answers GET /api/payments/{id}, which waits for another
// service (SPEC.md).
package payments

import (
	"net/http"
	"strconv"

	"go.laravel.com/httpclient"
	"go.laravel.com/web"

	"app/bench"
)

type payment struct {
	Status      string `json:"status"`
	AmountCents int64  `json:"amount_cents"`
}

type answer struct {
	OrderID     int64  `json:"order_id"`
	Status      string `json:"status"`
	AmountCents int64  `json:"amount_cents"`
}

// Show asks the payment service for a payment.
func Show(r *web.Request) *web.Response {
	id, err := strconv.ParseInt(r.PathValue("payment"), 10, 64)
	if err != nil {
		return web.JSON(map[string]string{"message": "Not found."}).WithStatus(http.StatusNotFound)
	}
	p, err := httpclient.GetJSON[payment](r, bench.PaymentsURL+"/payments/"+strconv.FormatInt(id, 10))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(answer{OrderID: id, Status: p.Status, AmountCents: p.AmountCents})
}
