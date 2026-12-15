package dashboard

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

type counts struct {
	Products  int64 `json:"products"`
	Customers int64 `json:"customers"`
}

type count struct {
	Name  string
	Total int64
}

type latestOrder struct {
	ID           int64  `json:"id"`
	CustomerName string `json:"customer_name"`
	Status       string `json:"status"`
	TotalCents   int64  `json:"total_cents"`
	CreatedAt    string `json:"created_at"`
}

// Show renders the Dashboard: table counts and the 10 latest orders.
func Show(r *web.Request) *web.Response {
	totals, err := db.Select[count](r, "SELECT name, total FROM table_counts")
	if err != nil {
		return web.Fail(err)
	}
	var c counts
	for _, t := range totals {
		switch t.Name {
		case "products":
			c.Products = t.Total
		case "customers":
			c.Customers = t.Total
		}
	}

	latest, err := db.Select[latestOrder](r, `SELECT o.id, c.name AS customer_name, o.status, o.total_cents,
			DATE_FORMAT(o.created_at, '%Y-%m-%d %H:%i:%s') AS created_at
		FROM orders o JOIN customers c ON c.id = o.customer_id
		ORDER BY o.id DESC LIMIT 10`)
	if err != nil {
		return web.Fail(err)
	}
	if latest == nil {
		latest = []latestOrder{}
	}

	return inertia.Render("Dashboard", inertia.Props{"counts": c, "latest_orders": latest})
}
