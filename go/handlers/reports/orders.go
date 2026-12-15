package reports

import (
	"cmp"
	"maps"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/bench"
)

const orderRows = 20_000

type order struct {
	CustomerID int64
	Status     string
	TotalCents int64
	CreatedAt  string
}

type statusTotal struct {
	Status       string `json:"status"`
	Orders       int64  `json:"orders"`
	RevenueCents int64  `json:"revenue_cents"`
}

type monthTotal struct {
	Month        string `json:"month"`
	Orders       int64  `json:"orders"`
	RevenueCents int64  `json:"revenue_cents"`
}

type customerTotal struct {
	CustomerID   int64 `json:"customer_id"`
	Orders       int64 `json:"orders"`
	RevenueCents int64 `json:"revenue_cents"`
}

type ordersReport struct {
	Page         int64           `json:"page"`
	Orders       int             `json:"orders"`
	RevenueCents int64           `json:"revenue_cents"`
	Statuses     []statusTotal   `json:"statuses"`
	Months       []monthTotal    `json:"months"`
	Customers    []customerTotal `json:"customers"`
}

// Orders reads 20,000 orders and groups them here, not in SQL (SPEC.md).
func Orders(r *web.Request) *web.Response {
	page := min(50, max(1, bench.QueryInt(r.URL.Query().Get("page"), 1)))

	rows, err := db.Select[order](r, `SELECT o.customer_id, o.status, o.total_cents,
			DATE_FORMAT(o.created_at, '%Y-%m-%d %H:%i:%s') AS created_at
		FROM orders o
		WHERE o.id > ? AND o.id <= ?`, (page-1)*orderRows, page*orderRows)
	if err != nil {
		return web.Fail(err)
	}

	var revenue int64
	statuses, months, customers := map[string]statusTotal{}, map[string]monthTotal{}, map[int64]customerTotal{}
	for _, o := range rows {
		revenue += o.TotalCents

		s := statuses[o.Status]
		statuses[o.Status] = statusTotal{o.Status, s.Orders + 1, s.RevenueCents + o.TotalCents}

		month := o.CreatedAt[:7]
		m := months[month]
		months[month] = monthTotal{month, m.Orders + 1, m.RevenueCents + o.TotalCents}

		c := customers[o.CustomerID]
		customers[o.CustomerID] = customerTotal{o.CustomerID, c.Orders + 1, c.RevenueCents + o.TotalCents}
	}
	top := slices.SortedFunc(maps.Values(customers), func(a, b customerTotal) int {
		return cmp.Or(cmp.Compare(b.RevenueCents, a.RevenueCents), cmp.Compare(a.CustomerID, b.CustomerID))
	})

	return web.JSON(ordersReport{
		Page: page, Orders: len(rows), RevenueCents: revenue,
		Statuses:  slices.SortedFunc(maps.Values(statuses), func(a, b statusTotal) int { return cmp.Compare(a.Status, b.Status) }),
		Months:    slices.SortedFunc(maps.Values(months), func(a, b monthTotal) int { return cmp.Compare(a.Month, b.Month) }),
		Customers: top[:min(10, len(top))],
	})
}
