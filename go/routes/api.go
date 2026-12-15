package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/catalog"
	"app/handlers/customers"
	"app/handlers/orders"
	"app/handlers/payments"
	"app/handlers/reports"
)

// API routes answer under /api, without session or CSRF.
func API(route *routing.Router, cfg *config.Config) {
	route.Get("/catalog", catalog.Show)
	route.Get("/customers/{customer}", customers.Show)
	route.Get("/reports/orders", reports.Orders)
	route.Get("/payments/{payment}", payments.Show)
	route.Post("/orders", orders.Store)
}
