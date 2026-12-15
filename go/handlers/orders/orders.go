package orders

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

type customer struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	City  string `json:"city"`
}

type item struct {
	ProductID      int64  `json:"product_id"`
	SKU            string `json:"sku"`
	Name           string `json:"name"`
	Quantity       int64  `json:"quantity"`
	UnitPriceCents int64  `json:"unit_price_cents"`
}

type order struct {
	ID         int64    `json:"id"`
	Status     string   `json:"status"`
	TotalCents int64    `json:"total_cents"`
	CreatedAt  string   `json:"created_at"`
	Customer   customer `json:"customer"`
	Items      []item   `json:"items"`
}

type orderRow struct {
	ID            int64
	Status        string
	TotalCents    int64
	CreatedAt     string
	CustomerID    int64
	CustomerName  string
	CustomerEmail string
	CustomerCity  string
}

// Show renders Orders/Show: an order, its customer, and its items. An
// unknown or non-numeric id is a 404.
func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("order")
	if err != nil {
		return web.Fail(err)
	}

	o, err := db.SelectOne[orderRow](r, `SELECT o.id, o.status, o.total_cents, DATE_FORMAT(o.created_at, '%Y-%m-%d %H:%i:%s') AS created_at,
			c.id AS customer_id, c.name AS customer_name, c.email AS customer_email, c.city AS customer_city
		FROM orders o JOIN customers c ON c.id = o.customer_id
		WHERE o.id = ?`, id)
	if err != nil {
		return web.Fail(err) // a missing order is a *db.NotFoundError: 404
	}

	items, err := db.Select[item](r, `SELECT oi.product_id, p.sku, p.name, oi.quantity, oi.unit_price_cents
		FROM order_items oi JOIN products p ON p.id = oi.product_id
		WHERE oi.order_id = ?
		ORDER BY oi.id`, id)
	if err != nil {
		return web.Fail(err)
	}
	if items == nil {
		items = []item{}
	}

	return inertia.Render("Orders/Show", inertia.Props{"order": order{
		ID:         o.ID,
		Status:     o.Status,
		TotalCents: o.TotalCents,
		CreatedAt:  o.CreatedAt,
		Customer:   customer{ID: o.CustomerID, Name: o.CustomerName, Email: o.CustomerEmail, City: o.CustomerCity},
		Items:      items,
	}})
}
