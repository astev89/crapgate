// Command shop prices a demo cart.
package main

import (
	"fmt"
	"os"

	"example.com/shop/internal/app"
	"example.com/shop/internal/domain/order"
)

func main() {
	inv, err := app.Checkout("o1", []order.LineItem{{SKU: "a", Quantity: 1, UnitCents: 1000}}, "us", "VIP1")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(inv.TotalCents)
}
