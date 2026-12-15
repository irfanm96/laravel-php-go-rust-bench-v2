// Package bench holds what every page and endpoint of the benchmark shares.
package bench

import (
	"math"
	"strings"

	laravel "go.laravel.com"
)

// App is the props.app object of every page.
type App struct {
	Name      string `json:"name"`
	Framework string `json:"framework"`
}

// Info describes this application.
var Info = App{Name: "go", Framework: "Laravel for Go " + laravel.Version}

// PaymentsURL is the service GET /api/payments/{id} waits for. Set at startup from PAYMENTS_URL.
var PaymentsURL string

// QueryInt reads an integer query parameter the way the PHP reference app does
// ((int) of the trimmed value): a missing or blank value is fallback, and
// otherwise the leading integer counts ("7abc" is 7, "abc" is 0).
func QueryInt(raw string, fallback int64) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	neg := false
	if s[0] == '-' || s[0] == '+' {
		neg, s = s[0] == '-', s[1:]
	}
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		if n > (math.MaxInt64-9)/10 {
			n = math.MaxInt64
			break
		}
		n = n*10 + int64(c-'0')
	}
	if neg {
		return -n
	}

	return n
}
