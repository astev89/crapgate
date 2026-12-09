// Package order models orders and their prices.
package order

// Membership is the customer's loyalty tier.
type Membership int

// Membership tiers.
const (
	MembershipNone Membership = iota
	MembershipMember
	MembershipVIP
)

// LineItem is one product line in an order.
type LineItem struct {
	SKU       string
	Quantity  int
	UnitCents int
}

// Order is a customer's order.
type Order struct {
	ID         string
	Items      []LineItem
	Membership Membership
}

// New creates an order with no membership discount.
func New(id string, items []LineItem) Order {
	return Order{ID: id, Items: items, Membership: MembershipNone}
}

// SubtotalCents is the order total before discounts.
func (o Order) SubtotalCents() int {
	total := 0
	for _, item := range o.Items {
		total += item.Quantity * item.UnitCents
	}
	return total
}

// Label names the membership tier for receipts.
func (m Membership) Label() string {
	switch m {
	case MembershipVIP:
		return "vip"
	case MembershipMember:
		return "member"
	}
	return "none"
}
