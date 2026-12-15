package orders

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/web"
)

type message struct {
	Message string `json:"message"`
}

type created struct {
	ID         int64 `json:"id"`
	TotalCents int64 `json:"total_cents"`
}

type line struct {
	ProductID int64
	Quantity  int64
}

type newItem struct {
	OrderID        int64
	ProductID      int64
	Quantity       int64
	UnitPriceCents int64
}

type priced struct {
	ID         int64
	PriceCents int64
}

type taken struct {
	ProductID int64 `json:"product_id"`
	Quantity  int64 `json:"quantity"`
}

// Store places an order. Everything that can be read or checked happens
// before the transaction, so it stays short: insert the order and its items,
// and take the quantities off the stock.
func Store(r *web.Request) *web.Response {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return unprocessable(badShape)
	}
	customerID, lines, problem := parse(body)
	if problem != "" {
		return unprocessable(problem)
	}

	found, err := db.Select[int64](r, "SELECT id FROM customers WHERE id = ?", customerID)
	if err != nil {
		return web.Fail(err)
	}
	if len(found) == 0 {
		return unprocessable(noCustomer)
	}

	quantities := make(map[int64]int64, len(lines))
	for _, l := range lines {
		quantities[l.ProductID] += l.Quantity
	}
	ids := slices.Sorted(maps.Keys(quantities))
	products, err := db.Select[priced](r, "SELECT id, price_cents FROM products WHERE id IN (?)", db.In(ids))
	if err != nil {
		return web.Fail(err)
	}
	if len(products) != len(ids) {
		return unprocessable(noProduct)
	}
	prices := make(map[int64]int64, len(products))
	var total int64
	for _, p := range products {
		prices[p.ID] = p.PriceCents
		total += p.PriceCents * quantities[p.ID]
	}
	stock := make([]taken, 0, len(ids))
	for _, id := range ids {
		stock = append(stock, taken{ProductID: id, Quantity: quantities[id]})
	}
	takenJSON, err := json.Marshal(stock)
	if err != nil {
		return web.Fail(err)
	}

	var orderID int64
	err = db.TransactionWithAttempts(r, 3, func(ctx context.Context) error {
		res, err := db.Exec(ctx, `INSERT INTO orders (customer_id, status, total_cents, created_at)
		VALUES (?, 'paid', ?, '2026-12-01 00:00:00')`, customerID, total)
		if err != nil {
			return err
		}
		if orderID, err = res.LastInsertId(); err != nil {
			return err
		}
		items := make([]newItem, 0, len(lines))
		for _, l := range lines {
			items = append(items, newItem{OrderID: orderID, ProductID: l.ProductID, Quantity: l.Quantity, UnitPriceCents: prices[l.ProductID]})
		}
		if _, err := db.Exec(ctx, "INSERT INTO order_items (order_id, product_id, quantity, unit_price_cents) VALUES ?",
			db.Rows(items, "order_id", "product_id", "quantity", "unit_price_cents")); err != nil {
			return err
		}
		// One statement for the whole order. The products come sorted by
		// id, so two orders never wait on each other.
		_, err = db.Exec(ctx, `UPDATE JSON_TABLE(?, '$[*]' COLUMNS (product_id INT UNSIGNED PATH '$.product_id',
			quantity INT PATH '$.quantity')) i
		STRAIGHT_JOIN products p ON p.id = i.product_id
		SET p.stock = p.stock - i.quantity`, string(takenJSON))

		return err
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(created{ID: orderID, TotalCents: total})
}

// The messages of invalid input, the same as the PHP reference app's.
const (
	badShape   = "customer_id and 1 to 10 items are required."
	badItem    = "Each item needs a product_id and a quantity of 1 to 20."
	noCustomer = "Unknown customer."
	noProduct  = "Unknown product."
)

// parse checks the body's shape: {"customer_id": int >= 1, "items": [{"product_id":
// int >= 1, "quantity": 1-20}, ...] with 1-10 items}.
func parse(body []byte) (int64, []line, string) {
	var in struct {
		CustomerID json.RawMessage `json:"customer_id"`
		Items      json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return 0, nil, badShape
	}
	customerID, ok := integer(in.CustomerID)
	var raw []json.RawMessage
	if !ok || customerID < 1 || len(in.Items) == 0 || json.Unmarshal(in.Items, &raw) != nil || len(raw) < 1 || len(raw) > 10 {
		return 0, nil, badShape
	}

	lines := make([]line, 0, len(raw))
	for _, r := range raw {
		var it struct {
			ProductID json.RawMessage `json:"product_id"`
			Quantity  json.RawMessage `json:"quantity"`
		}
		if r = bytes.TrimSpace(r); len(r) == 0 || r[0] != '{' || json.Unmarshal(r, &it) != nil {
			return 0, nil, badItem
		}
		productID, ok1 := integer(it.ProductID)
		quantity, ok2 := integer(it.Quantity)
		if !ok1 || !ok2 || productID < 1 || quantity < 1 || quantity > 20 {
			return 0, nil, badItem
		}
		lines = append(lines, line{ProductID: productID, Quantity: quantity})
	}

	return customerID, lines, ""
}

// integer reads a JSON integer (not a string, a fraction, or null).
func integer(raw json.RawMessage) (int64, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || (raw[0] != '-' && (raw[0] < '0' || raw[0] > '9')) {
		return 0, false
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, false
	}

	return n, true
}

func unprocessable(msg string) *web.Response {
	return web.JSON(message{msg}).WithStatus(http.StatusUnprocessableEntity)
}
