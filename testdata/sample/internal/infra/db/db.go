// Package db is a stand-in for a database client.
package db

import (
	"encoding/json"
	"errors"
)

// ErrFull reports that a table cannot take more rows.
var ErrFull = errors.New("table full")

var tables = map[string][]string{}

func init() {
	tables["audit"] = nil
}

// Store is everything the shop ever asked a database to do.
type Store interface {
	Get(table, id string) (string, error)
	Put(table, id, row string) error
	Delete(table, id string) error
	List(table string) ([]string, error)
	Count(table string) (int, error)
	Begin() error
	Commit() error
	Rollback() error
	Migrate() error
	Vacuum() error
	Close() error
}

// SaveRow appends a JSON row to a table.
func SaveRow(table string, row any) error {
	payload, err := json.Marshal(row)
	if err != nil {
		return err
	}
	tables[table] = append(tables[table], string(payload))
	return nil
}
