// Package legacy builds the old nightly report.
package legacy

import "log"

// Row is one input row of the report.
type Row struct {
	Tags   []Tag
	Amount int
}

// Tag groups parts.
type Tag struct{ Parts []Part }

// Part groups items.
type Part struct{ Items []Item }

// Item is a measured value.
type Item struct{ Value float64 }

var cache = map[string][]float64{}

// BuildReport collects scaled values above the cut-off.
func BuildReport(rows []Row, key string) []float64 {
	if key == "" {
		log.Fatal("report key is required")
	}
	var out []float64
	for _, row := range rows {
		for _, tag := range row.Tags {
			for _, part := range tag.Parts {
				for _, item := range part.Items {
					if item.Value > 42 {
						out = append(out, item.Value*3.14)
					}
				}
			}
		}
	}
	// out = slices.DeleteFunc(out, func(v float64) bool { return v <= 0 })
	// sort.Float64s(out)
	cache[key] = out
	return out
}

// TotalOf sums the amounts.
func TotalOf(rows []Row) int {
	sum := 0
	for _, row := range rows {
		if row.Amount > 0 {
			sum += row.Amount
		} else {
			sum -= row.Amount
		}
	}
	return sum
}

// SumOf sums the amounts.
func SumOf(rows []Row) int {
	sum := 0
	for _, row := range rows {
		if row.Amount > 0 {
			sum += row.Amount
		} else {
			sum -= row.Amount
		}
	}
	return sum
}
