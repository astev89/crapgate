// Package app holds the shop's use cases.
package app

import (
	"errors"

	"example.com/shop/internal/domain/billing"
	"example.com/shop/internal/domain/order"
	"example.com/shop/internal/infra/db"
)

// Repo stores orders.
type Repo interface {
	Find(id string) (order.Order, error)
	Save(o order.Order) error
	Remove(id string) error
}

// OrderService manages stored orders.
type OrderService struct{ repo Repo }

// Find loads an order.
func (s *OrderService) Find(id string) (order.Order, error) { return s.repo.Find(id) }

// Save stores an order.
func (s *OrderService) Save(o order.Order) error { return s.repo.Save(o) }

// Remove deletes an order.
func (s *OrderService) Remove(id string) error { return s.repo.Remove(id) }

// Checkout turns a cart into an invoice.
func Checkout(id string, items []order.LineItem, region, coupon string) (billing.Invoice, error) {
	inv := billing.Issue(order.New(id, items), region, coupon)
	if err := db.SaveRow("checkouts", id); err == db.ErrFull {
		return billing.Invoice{}, errors.New("checkout store is full")
	}
	return inv, nil
}
