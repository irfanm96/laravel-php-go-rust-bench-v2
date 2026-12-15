package products

import (
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/bench"
)

const perPage = 25

// literal escapes a search text, so % and _ in it are not wildcards.
var literal = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

type product struct {
	ID         int64  `json:"id"`
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	Category   string `json:"category"`
	PriceCents int64  `json:"price_cents"`
	Stock      int64  `json:"stock"`
}

type cursor struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type page struct {
	Data    []product `json:"data"`
	PerPage int       `json:"per_page"`
	Total   *int64    `json:"total"`
	Next    *cursor   `json:"next"`
}

// Index renders Products/Index: the 25 products after a cursor, in id order,
// or in name order when searching for a name prefix.
func Index(r *web.Request) *web.Response {
	query := r.URL.Query()
	q := strings.TrimSpace(query.Get("q"))
	afterID := max(0, bench.QueryInt(query.Get("after_id"), 0))
	afterName := query.Get("after_name")

	var rows []product
	var total *int64
	var err error
	if q == "" {
		rows, err = db.Select[product](r, `SELECT p.id, p.sku, p.name, c.name AS category, p.price_cents, p.stock
		FROM products p JOIN categories c ON c.id = p.category_id
		WHERE p.id > ?
		ORDER BY p.id LIMIT 26`, afterID)
		if err != nil {
			return web.Fail(err)
		}
		n, err := db.SelectOne[int64](r, "SELECT total FROM table_counts WHERE name = 'products'")
		if err != nil {
			return web.Fail(err)
		}
		total = &n
	} else {
		rows, err = db.Select[product](r, `SELECT p.id, p.sku, p.name, c.name AS category, p.price_cents, p.stock
		FROM products p JOIN categories c ON c.id = p.category_id
		WHERE p.name LIKE ? AND p.name >= ? AND (p.name > ? OR p.id > ?)
		ORDER BY p.name, p.id LIMIT 26`, literal.Replace(q)+"%", afterName, afterName, afterID)
		if err != nil {
			return web.Fail(err)
		}
	}

	var next *cursor
	if len(rows) > perPage {
		rows = rows[:perPage]
		next = &cursor{ID: rows[perPage-1].ID, Name: rows[perPage-1].Name}
	}
	if rows == nil {
		rows = []product{}
	}

	return inertia.Render("Products/Index", inertia.Props{
		"q":        q,
		"products": page{Data: rows, PerPage: perPage, Total: total, Next: next},
	})
}
