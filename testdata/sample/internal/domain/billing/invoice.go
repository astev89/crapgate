// Package billing issues invoices for priced orders.
package billing

import (
	"time"

	"example.com/shop/internal/domain/order"
	"example.com/shop/internal/infra/db"
)

// Address is where an invoice is sent.
type Address struct{ postcode string }

// Postcode is the postal code of the address.
func (a Address) Postcode() string { return a.postcode }

// Customer is who pays an invoice.
type Customer struct{ address Address }

// Address is the customer's billing address.
func (c Customer) Address() Address { return c.address }

// Invoice is a priced, issued order.
type Invoice struct {
	OrderID    string
	TotalCents int
	IssuedAt   time.Time
	customer   Customer
}

// Customer is who the invoice is for.
func (i Invoice) Customer() Customer { return i.customer }

// Issue prices the order with promotions and records the invoice.
func Issue(o order.Order, region, coupon string) Invoice {
	inv := Invoice{OrderID: o.ID, TotalCents: order.PriceOrder(o, true, region, coupon, time.Now()), IssuedAt: time.Now()}
	db.SaveRow("invoices", inv)
	return inv
}

// ShippingLabel is the postcode printed on the parcel.
func ShippingLabel(i Invoice) string {
	return i.Customer().Address().Postcode()
}
