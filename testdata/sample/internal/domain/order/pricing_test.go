package order

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

var monday = time.Date(2026, time.November, 30, 12, 0, 0, 0, time.UTC)

func TestPriceOrderAppliesEUDiscount(t *testing.T) {
	t.Parallel()
	o := New("o1", []LineItem{{SKU: "a", Quantity: 2, UnitCents: 1000}})
	assert.Equal(t, 1900, PriceOrder(o, true, "eu", "", monday))
}
