// Package example is a form request package with generated rules; its
// test checks that the generator output compiles and validates.
package example

//go:generate go run ../../../../../cmd/golara gen rules .

// StoreOrder is a form request.
type StoreOrder struct {
	Email    string            `json:"email" validate:"required|email"`
	Tags     []string          `json:"tags" validate:"array" each:"string|max:5"`
	Shipping Address           `json:"shipping" validate:"required|array"`
	Lines    []Line            `json:"lines" validate:"required|array|min:1"`
	Billing  *Address          `json:"billing" validate:"sometimes|array"`
	Extra    map[string]string `json:"extra" validate:"nullable|array"`
}

// Address is nested.
type Address struct {
	City string `json:"city" validate:"required|string"`
	Zip  string `json:"zip" validate:"required|digits:5"`
}

// Line is a list item.
type Line struct {
	SKU string   `json:"sku" validate:"required"`
	Qty int      `json:"qty" validate:"required|integer|min:1"`
	Ptr *Line2   `json:"ptr"`
	All []*Line2 `json:"all"`
}

// Line2 is reached through pointers.
type Line2 struct {
	Note string `json:"note" validate:"string"`
}
