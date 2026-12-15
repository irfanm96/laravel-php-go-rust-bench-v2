package reports

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/bench"
)

type row struct {
	Day          string `json:"day"`
	Orders       int64  `json:"orders"`
	RevenueCents int64  `json:"revenue_cents"`
}

const rollup = `SELECT DATE_FORMAT(d.day, '%Y-%m-%d') AS day, d.orders, d.revenue_cents
		FROM daily_sales d
		WHERE d.day >= DATE('2026-12-01') - INTERVAL ? DAY AND d.day < DATE('2026-12-01')
		ORDER BY d.day`

// live is slow on purpose: the same report without the rollup, reading every
// order of the period.
const live = `SELECT DATE_FORMAT(o.created_at, '%Y-%m-%d') AS day, COUNT(*) AS orders,
			CAST(SUM(o.total_cents) AS SIGNED) AS revenue_cents
		FROM orders o
		WHERE o.created_at >= DATE('2026-12-01') - INTERVAL ? DAY AND o.created_at < DATE('2026-12-01')
		GROUP BY day
		ORDER BY day`

// Sales renders Reports/Sales: orders and revenue a day over the N days
// before the anchor date.
func Sales(r *web.Request) *web.Response { return render(r, rollup) }

// SalesLive renders the same report from the orders themselves.
func SalesLive(r *web.Request) *web.Response { return render(r, live) }

func render(r *web.Request, query string) *web.Response {
	days := int(max(1, min(bench.QueryInt(r.URL.Query().Get("days"), 30), 365)))

	rows, err := db.Select[row](r, query, days)
	if err != nil {
		return web.Fail(err)
	}
	if rows == nil {
		rows = []row{}
	}

	return inertia.Render("Reports/Sales", inertia.Props{"days": days, "rows": rows})
}
