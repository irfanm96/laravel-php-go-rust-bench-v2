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
)

// Request is one request a scenario sends.
type Request struct {
	Method  string
	Path    string
	Body    []byte
	Inertia bool // send X-Inertia + the app's version: the JSON page an Inertia visit gets
	Expect  int  // the status code that counts as success
}

// Scenario produces the next request for a client from its own deterministic random source.
type Scenario struct {
	Name        string
	Group       string // the part of the report it belongs to
	Description string
	Next        func(r *rand.Rand) Request
}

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

var allScenarios = []Scenario{
	{"up", "No database", "GET /up: plain text, no database (framework and network floor)",
		func(*rand.Rand) Request { return Request{Method: http.MethodGet, Path: "/up", Expect: 200} }},
	{"catalog", "No database", "JSON API: build, filter, sort and group 500 products in memory, no database (language and framework CPU)",
		func(r *rand.Rand) Request {
			return Request{Method: http.MethodGet, Path: fmt.Sprintf("/api/catalog?page=%d", 1+r.IntN(100)), Expect: 200}
		}},
	{"dashboard", "Pages", "Inertia page: stored totals + latest 10 orders joined to customers",
		func(*rand.Rand) Request { return page("/") }},
	{"products", "Pages", "Inertia page: 25 products after any point in the list (keyset pagination + stored total)",
		func(r *rand.Rand) Request { return page(fmt.Sprintf("/products?after_id=%d", 25*r.IntN(2000))) }},
	{"search", "Pages", "Inertia page: name prefix search, first page or continued (keyset over the name index)",
		search},
	{"order", "Pages", "Inertia page: one order with customer and items (2 indexed queries)",
		func(r *rand.Rand) Request { return page(fmt.Sprintf("/orders/%d", 1+r.IntN(orders))) }},
	{"order_html", "Pages", "First visit: the full HTML page of an order (Inertia root + Vite tags)",
		func(r *rand.Rand) Request {
			return Request{Method: http.MethodGet, Path: fmt.Sprintf("/orders/%d", 1+r.IntN(orders)), Expect: 200}
		}},
	{"sales", "Pages", "Inertia page: revenue per day for 7–90 days (from the daily rollup)",
		func(r *rand.Rand) Request {
			return page(fmt.Sprintf("/reports/sales?days=%d", []int{7, 30, 90}[r.IntN(3)]))
		}},
	{"customer", "API", "JSON API: a customer with order count and lifetime value",
		func(r *rand.Rand) Request {
			return Request{Method: http.MethodGet, Path: fmt.Sprintf("/api/customers/%d", 1+r.IntN(customers)), Expect: 200}
		}},
	{"create_order", "API", "JSON API: POST an order with 1–5 items in a transaction (writes)", newOrder},
	{"mixed", "Mixed traffic", "Realistic mix: 30% order, 20% products, 15% customer, 10% search, 10% dashboard, 10% create_order, 5% sales", nil},
	{"sales_live", "Slow report", "The sales report without the rollup: reads up to 120,000 orders per request (slow on purpose)",
		func(r *rand.Rand) Request {
			return page(fmt.Sprintf("/reports/sales/live?days=%d", []int{7, 30, 90}[r.IntN(3)]))
		}},
	{"mixed_slow", "Slow report", "The mix above with the slow report in it: do the fast pages wait behind it?", nil},
}

// The mixes pick from the other scenarios, so they are wired up after allScenarios exists.
func init() {
	for i := range allScenarios {
		switch allScenarios[i].Name {
		case "mixed":
			allScenarios[i].Next = func(r *rand.Rand) Request { return mixedRequest(r, "sales") }
		case "mixed_slow":
			allScenarios[i].Next = func(r *rand.Rand) Request { return mixedRequest(r, "sales_live") }
		}
	}
}

func mixedRequest(r *rand.Rand, report string) Request {
	n := r.IntN(100)
	pick := func(name string) Request { return scenarioByName(name).Next(r) }
	switch {
	case n < 30:
		return pick("order")
	case n < 50:
		return pick("products")
	case n < 65:
		return pick("customer")
	case n < 75:
		return pick("search")
	case n < 85:
		return pick("dashboard")
	case n < 95:
		return pick("create_order")
	default:
		return pick(report)
	}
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
	{Method: http.MethodGet, Path: "/api/customers/1", Expect: 200},
	{Method: http.MethodGet, Path: "/api/customers/123456", Expect: 200},
	{Method: http.MethodGet, Path: "/api/customers/9999999", Expect: 404},
	{Method: http.MethodGet, Path: "/orders/99999999", Inertia: true, Expect: 404},
	{Method: http.MethodPost, Path: "/api/orders", Body: []byte(`{"customer_id":1,"items":[]}`), Expect: 422},
	{Method: http.MethodPost, Path: "/api/orders", Body: []byte(`{"customer_id":7,"items":[{"product_id":9,"quantity":2},{"product_id":3,"quantity":1},{"product_id":9,"quantity":4}]}`), Expect: 201},
}

func (r Request) bodyReader() *bytes.Reader { return bytes.NewReader(r.Body) }
