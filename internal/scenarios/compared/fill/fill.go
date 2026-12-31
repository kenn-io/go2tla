// Package fill is a library of the module that stores into what it is given.
package fill

import (
	"encoding/json"
	"strconv"
	"time"
)

type Part struct{ Code int }

type Order struct {
	Part Part
	Name string
}

// Reset replaces the part of an order.
func Reset(o *Order, code string) {
	n, _ := strconv.Atoi(code)
	o.Part = Part{Code: n}
}

type Limits struct {
	Size int
	Wait time.Duration
}

// Load gives the limits written in text.
func Load(text string) (*Limits, error) {
	l := new(Limits)
	return l, json.Unmarshal([]byte(text), l)
}
