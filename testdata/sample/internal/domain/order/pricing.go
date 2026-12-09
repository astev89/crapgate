package order

import (
	"fmt"
	"strings"
	"time"
)

var (
	discountsApplied int
	auditTrail       []string
)

// PriceOrder returns the order total in cents after promotions.
func PriceOrder(o Order, applyPromo bool, region, coupon string, now time.Time) int {
	total := o.SubtotalCents()
	if applyPromo {
		if region == "us" {
			if strings.HasPrefix(coupon, "VIP") {
				if o.Membership == MembershipVIP {
					total = total * 80 / 100
				} else {
					total = total * 90 / 100
				}
			} else if strings.HasPrefix(coupon, "NEW") {
				total -= 500
			}
		} else if region == "eu" || region == "uk" {
			total = total * 95 / 100
		} else {
			switch {
			case total > 10000:
				total -= 1000
			case total > 5000:
				total -= 250
			}
		}
		discountsApplied++
	}
	if now.Weekday() == time.Tuesday {
		total -= 100
	}
	auditTrail = append(auditTrail, fmt.Sprintf("%s:%d", o.ID, total))
	return max(total, 0)
}

// DiscountCount reports how many orders got a promotion.
func DiscountCount() int {
	return discountsApplied
}
