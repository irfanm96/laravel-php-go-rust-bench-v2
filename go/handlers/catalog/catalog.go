// Package catalog answers GET /api/catalog: the same work in every language,
// without the database (SPEC.md).
package catalog

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/bench"
)

const rows = 500

var words = [20]string{"Ultra", "Classic", "Smart", "Eco", "Pro", "Mini", "Max", "Fresh", "Prime", "Urban",
	"Royal", "Swift", "Bright", "Pure", "Nova", "Solid", "Lunar", "Coral", "Amber", "Arctic"}

var nouns = [20]string{"Kettle", "Lamp", "Chair", "Bottle", "Backpack", "Charger", "Speaker", "Mug", "Blender",
	"Towel", "Notebook", "Headphones", "Jacket", "Sneakers", "Watch", "Wallet", "Pillow", "Toaster", "Fan", "Mixer"}

type product struct {
	ID         int64  `json:"id"`
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	Category   string `json:"category"`
	PriceCents int64  `json:"price_cents"`
	Stock      int64  `json:"stock"`
}

type category struct {
	Category   string `json:"category"`
	Products   int64  `json:"products"`
	ValueCents int64  `json:"value_cents"`
}

type page struct {
	Page       int64      `json:"page"`
	Total      int        `json:"total"`
	Data       []product  `json:"data"`
	Categories []category `json:"categories"`
}

// Show builds, filters, sorts, and groups 500 products.
func Show(r *web.Request) *web.Response {
	n := min(100, max(1, bench.QueryInt(r.URL.Query().Get("page"), 1)))

	products := make([]product, 0, rows)
	for i := int64(1); i <= rows; i++ {
		id := (n-1)*rows + i
		stock := 100 + id%400
		if stock < 200 {
			continue
		}
		c := 1 + id%50
		products = append(products, product{
			ID:         id,
			SKU:        fmt.Sprintf("SKU-%06d", id),
			Name:       fmt.Sprintf("%s %s %d", words[(id*7)%20], nouns[(id*13)%20], id),
			Category:   fmt.Sprintf("%ss %02d", nouns[(c-1)%20], c),
			PriceCents: 199 + (id*7919)%99800,
			Stock:      stock,
		})
	}
	slices.SortFunc(products, func(a, b product) int {
		return cmp.Or(cmp.Compare(a.PriceCents, b.PriceCents), cmp.Compare(a.ID, b.ID))
	})

	grouped := map[string]*category{}
	for _, p := range products {
		c, ok := grouped[p.Category]
		if !ok {
			c = &category{Category: p.Category}
			grouped[p.Category] = c
		}
		c.Products++
		c.ValueCents += p.PriceCents * p.Stock
	}
	categories := make([]category, 0, len(grouped))
	for _, c := range grouped {
		categories = append(categories, *c)
	}
	slices.SortFunc(categories, func(a, b category) int { return strings.Compare(a.Category, b.Category) })

	return web.JSON(page{Page: n, Total: len(products), Data: products[:min(100, len(products))], Categories: categories})
}
