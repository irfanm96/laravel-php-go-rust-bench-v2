package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Request is one request a scenario sends.
type Request struct {
	Method  string
	Path    string
	Body    []byte
	Inertia bool // send X-Inertia + the app's version: the JSON page an Inertia visit gets
	Expect  int  // the status code that counts as success
	Slow    bool // the slow part of a steady mix: counted apart from the fast pages
}

// Scenario produces the next request for a client from its own deterministic random source.
type Scenario struct {
	Name        string
	Group       string // the part of the report it belongs to
	Description string
	Next        func(r *rand.Rand) Request

	Steady     bool          // send Config.Steady requests per second instead of as many as possible
	ManyClient bool          // 8 times the clients: the requests mostly wait, so few clients would be the limit
	Wait       time.Duration // how long the payment service takes
}

// needsPayments: the scenario calls the payment service.
func (s Scenario) needsPayments() bool { return s.Wait > 0 }

// The seeded product names (SPEC.md), so a search can continue from any product.
var words = []string{"Ultra", "Classic", "Smart", "Eco", "Pro", "Mini", "Max", "Fresh", "Prime", "Urban",
	"Royal", "Swift", "Bright", "Pure", "Nova", "Solid", "Lunar", "Coral", "Amber", "Arctic"}

var nouns = []string{"Kettle", "Lamp", "Chair", "Bottle", "Backpack", "Charger", "Speaker", "Mug", "Blender", "Towel",
	"Notebook", "Headphones", "Jacket", "Sneakers", "Watch", "Wallet", "Pillow", "Toaster", "Fan", "Mixer"}

const (
	products  = 50_000
	customers = 200_000
	orders    = 1_000_000
)

func page(path string) Request {
	return Request{Method: http.MethodGet, Path: path, Inertia: true, Expect: 200}
}

// search starts at the first page of a word half of the time, and continues after a random match otherwise.
func search(r *rand.Rand) Request {
	id := 1 + r.IntN(products)
	q := url.Values{"q": {words[(id*7)%20]}}
	if r.IntN(2) == 1 {
		q.Set("after_name", fmt.Sprintf("%s %s %d", words[(id*7)%20], nouns[(id*13)%20], id))
		q.Set("after_id", strconv.Itoa(id))
	}
	return page("/products?" + q.Encode())
}

func newOrder(r *rand.Rand) Request {
	n := 1 + r.IntN(5)
	items := make([]map[string]int, n)
	for i := range items {
		items[i] = map[string]int{"product_id": 1 + r.IntN(products), "quantity": 1 + r.IntN(5)}
	}
	body, _ := json.Marshal(map[string]any{"customer_id": 1 + r.IntN(customers), "items": items})
	return Request{Method: http.MethodPost, Path: "/api/orders", Body: body, Expect: 201}
}

const (
	normalWait = 200 * time.Millisecond
	outageWait = 5 * time.Second
)

const (
	groupNone   = "No database"
	groupPages  = "Pages (database reads)"
	groupRead   = "JSON API: database read"
	groupWrite  = "JSON API: database write"
	groupMixed  = "Mixed traffic"
	groupSlow   = "Slow requests"
	groupSteady = "Fast pages next to slow requests"
)

func get(path string) Request { return Request{Method: http.MethodGet, Path: path, Expect: 200} }

var allScenarios = []Scenario{
	{Name: "up", Group: groupNone, Description: "GET /up: plain text (framework and network floor)",
		Next: func(*rand.Rand) Request { return get("/up") }},
	{Name: "catalog", Group: groupNone, Description: "JSON: build, filter, sort and group 500 products in memory (language and framework CPU)",
		Next: func(r *rand.Rand) Request { return get(fmt.Sprintf("/api/catalog?page=%d", 1+r.IntN(100))) }},
	{Name: "dashboard", Group: groupPages, Description: "Inertia page: stored totals + latest 10 orders joined to customers",
		Next: func(*rand.Rand) Request { return page("/") }},
	{Name: "products", Group: groupPages, Description: "Inertia page: 25 products after any point in the list (keyset pagination + stored total)",
		Next: func(r *rand.Rand) Request { return page(fmt.Sprintf("/products?after_id=%d", 25*r.IntN(2000))) }},
	{Name: "search", Group: groupPages, Description: "Inertia page: name prefix search, first page or continued (keyset over the name index)",
		Next: search},
	{Name: "order", Group: groupPages, Description: "Inertia page: one order with customer and items (2 indexed queries)",
		Next: func(r *rand.Rand) Request { return page(fmt.Sprintf("/orders/%d", 1+r.IntN(orders))) }},
	{Name: "order_html", Group: groupPages, Description: "First visit: the full HTML page of an order (Inertia root + Vite tags)",
		Next: func(r *rand.Rand) Request { return get(fmt.Sprintf("/orders/%d", 1+r.IntN(orders))) }},
	{Name: "sales", Group: groupPages, Description: "Inertia page: revenue per day for 7–90 days (from the daily rollup)",
		Next: func(r *rand.Rand) Request { return page(fmt.Sprintf("/reports/sales?days=%d", reportDays(r))) }},
	{Name: "customer", Group: groupRead, Description: "A customer with order count and lifetime value (1 query)",
		Next: func(r *rand.Rand) Request { return get(fmt.Sprintf("/api/customers/%d", 1+r.IntN(customers))) }},
	{Name: "create_order", Group: groupWrite, Description: "POST an order with 1–5 items in a transaction", Next: newOrder},
	{Name: "mixed", Group: groupMixed, Description: "30% order, 20% products, 15% customer, 10% search, 10% dashboard, 10% create_order, 5% sales",
		Next: func(r *rand.Rand) Request { return mixedRequest(r, "sales") }},

	{Name: "sales_live", Group: groupSlow, Description: "Slow in the database: the sales report without the rollup, reading up to 120,000 orders",
		Next: func(r *rand.Rand) Request { return page(fmt.Sprintf("/reports/sales/live?days=%d", reportDays(r))) }},
	{Name: "orders_report", Group: groupSlow, Description: "Slow in the application: read 20,000 orders and group them in code",
		Next: func(r *rand.Rand) Request { return get(fmt.Sprintf("/api/reports/orders?page=%d", 1+r.IntN(50))) }},
	{Name: "payment", Group: groupSlow, Description: "Slow elsewhere: wait 200 ms for another service (8 times the clients, because they only wait)",
		Next: func(r *rand.Rand) Request { return get(fmt.Sprintf("/api/payments/%d", 1+r.IntN(orders))) }, Wait: normalWait, ManyClient: true},

	{Name: "steady", Group: groupSteady, Description: "The mix at a steady rate, nothing slow in it: what the next ones compare to",
		Next: func(r *rand.Rand) Request { return steadyRequest(r, "sales") }, Steady: true},
	{Name: "steady_sales_live", Group: groupSteady, Description: "5% of the requests are sales_live",
		Next: func(r *rand.Rand) Request { return steadyRequest(r, "sales_live") }, Steady: true},
	{Name: "steady_orders_report", Group: groupSteady, Description: "5% of the requests are orders_report",
		Next: func(r *rand.Rand) Request { return steadyRequest(r, "orders_report") }, Steady: true},
	{Name: "steady_payment", Group: groupSteady, Description: "5% of the requests wait 200 ms for another service",
		Next: func(r *rand.Rand) Request { return steadyRequest(r, "payment") }, Steady: true, Wait: normalWait},
	{Name: "steady_outage", Group: groupSteady, Description: "5% of the requests wait 5 seconds: the other service has a bad day",
		Next: func(r *rand.Rand) Request { return steadyRequest(r, "payment") }, Steady: true, Wait: outageWait},
}

func reportDays(r *rand.Rand) int { return []int{7, 30, 90}[r.IntN(3)] }

const lastPart = 95 // of 100: from here on, a mix sends its report

func mixedRequest(r *rand.Rand, report string) Request {
	return mixedPart(r, r.IntN(100), report)
}

// steadyRequest marks the last 5%, also when it is a fast report, so the fast pages of every steady mix are the same.
func steadyRequest(r *rand.Rand, report string) Request {
	n := r.IntN(100)
	req := mixedPart(r, n, report)
	req.Slow = n >= lastPart
	return req
}

// The requests of the mixes. Not from allScenarios: that would be an initialization cycle.
func mixedPart(r *rand.Rand, n int, report string) Request {
	switch {
	case n < 30:
		return page(fmt.Sprintf("/orders/%d", 1+r.IntN(orders)))
	case n < 50:
		return page(fmt.Sprintf("/products?after_id=%d", 25*r.IntN(2000)))
	case n < 65:
		return get(fmt.Sprintf("/api/customers/%d", 1+r.IntN(customers)))
	case n < 75:
		return search(r)
	case n < 85:
		return page("/")
	case n < lastPart:
		return newOrder(r)
	}
	switch report {
	case "sales":
		return page(fmt.Sprintf("/reports/sales?days=%d", reportDays(r)))
	case "sales_live":
		return page(fmt.Sprintf("/reports/sales/live?days=%d", reportDays(r)))
	case "orders_report":
		return get(fmt.Sprintf("/api/reports/orders?page=%d", 1+r.IntN(50)))
	case "payment":
		return get(fmt.Sprintf("/api/payments/%d", 1+r.IntN(orders)))
	}
	panic("unknown report " + report)
}

func scenarioNames() []string {
	names := make([]string, len(allScenarios))
	for i, s := range allScenarios {
		names[i] = s.Name
	}
	return names
}

func scenarioByName(name string) Scenario {
	for _, s := range allScenarios {
		if s.Name == name {
			return s
		}
	}
	panic("unknown scenario " + name)
}

func pickScenarios(list string) ([]Scenario, error) {
	if list == "" || list == "all" {
		return allScenarios, nil
	}
	var out []Scenario
	for _, name := range strings.Split(list, ",") {
		name = strings.TrimSpace(name)
		if !slices.Contains(scenarioNames(), name) {
			return nil, fmt.Errorf("unknown scenario %q (known: %s)", name, strings.Join(scenarioNames(), ", "))
		}
		out = append(out, scenarioByName(name))
	}
	return out, nil
}

// checkRequests are the fixed requests whose answers must be identical across apps (props.app removed).
var checkRequests = []Request{
	page("/"),
	page("/products"),
	page("/products?after_id=30825"),
	page("/products?after_id=49975"),
	page("/products?q=Ultra"),
	page("/products?q=Ultra&after_name=Ultra+Kettle+2500&after_id=2500"),
	page("/products?q=100%25"),
	page("/products?q=nothing-matches"),
	page("/orders/1"),
	page("/orders/12345"),
	page("/orders/999999"),
	page("/reports/sales?days=7"),
	page("/reports/sales?days=90"),
	page("/reports/sales/live?days=90"),
	{Method: http.MethodGet, Path: "/api/catalog", Expect: 200},
	{Method: http.MethodGet, Path: "/api/catalog?page=77", Expect: 200},
	get("/api/reports/orders"),
	get("/api/reports/orders?page=37"),
	get("/api/reports/orders?page=999"),
	get("/api/payments/123456"), // left out without --payments
	{Method: http.MethodGet, Path: "/api/customers/1", Expect: 200},
	{Method: http.MethodGet, Path: "/api/customers/123456", Expect: 200},
	{Method: http.MethodGet, Path: "/api/customers/9999999", Expect: 404},
	{Method: http.MethodGet, Path: "/orders/99999999", Inertia: true, Expect: 404},
	{Method: http.MethodPost, Path: "/api/orders", Body: []byte(`{"customer_id":1,"items":[]}`), Expect: 422},
	{Method: http.MethodPost, Path: "/api/orders", Body: []byte(`{"customer_id":7,"items":[{"product_id":9,"quantity":2},{"product_id":3,"quantity":1},{"product_id":9,"quantity":4}]}`), Expect: 201},
}

func (r Request) bodyReader() *bytes.Reader { return bytes.NewReader(r.Body) }
