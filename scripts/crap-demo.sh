#!/bin/bash
# Ratchet demo for crapgate, with go-crap on the same states for comparison.
# Usage: bash crap-demo.sh <folder containing sample/>; needs crapgate and go-crap on PATH.
set -uo pipefail
L="$1"; D="$L/crap-demo"
gitd() { git -C "$D" -c user.name=demo -c user.email=demo@example.invalid "$@"; }
rm -rf "$D"; mkdir -p "$D"
cp -R "$L/sample/cmd" "$L/sample/internal" "$L/sample/go.mod" "$L/sample/go.sum" "$D/"
rm -f "$D/internal/domain/order/pricing_branches_test.go" "$D/internal/domain/order/pricing_branches_test.go.txt"
printf 'coverage.out\ngo-crap-*.json\n' > "$D/.gitignore"
gitd init -q -b main; gitd add -A; gitd commit -qm "legacy state"
cd "$D" || exit 2
cover() { go test -coverprofile=coverage.out ./... >/dev/null 2>&1; }
gocrap() { go-crap scan --coverage-profile coverage.out "$@" ./... 2>&1 | grep -E 'BuildReport|ShippingCents|New |regress|Regress' | head -5; echo "go-crap exit=${PIPESTATUS[0]}"; }
cover
echo '$ crapgate                                  # whole codebase, no baseline'
crapgate; echo "exit=$?"
echo '$ crapgate -write-baseline -baseline crap-baseline.json'
crapgate -write-baseline -baseline crap-baseline.json; cat crap-baseline.json
echo '$ crapgate -baseline crap-baseline.json'
crapgate -baseline crap-baseline.json; echo "exit=$?"
go-crap scan --coverage-profile coverage.out --format json ./... > go-crap-baseline.json 2>/dev/null
gitd add -A; gitd commit -qm "record CRAP baseline"
gitd checkout -qb feature
cat > internal/domain/order/shipping.go <<'GO'
package order

// ShippingCents is the delivery charge for an order.
func ShippingCents(o Order, region string) int {
	count := len(o.Items)
	if count == 0 {
		return 0
	}
	if region == "us" {
		if count > 3 {
			return 0
		}
		return 500
	}
	if region == "eu" || region == "uk" {
		if count > 5 {
			return 900
		}
		return 1200
	}
	if o.Membership == MembershipVIP {
		return 300
	}
	if count > 10 {
		return 2500
	}
	return 4000
}
GO
gitd add -A; gitd commit -qm "add shipping rules"; cover
echo '# feature branch adds ShippingCents with no tests'
echo '$ crapgate -baseline crap-baseline.json'
crapgate -baseline crap-baseline.json; echo "exit=$?"
echo '$ crapgate -changed-since main'
crapgate -changed-since main; echo "exit=$?"
echo '$ go-crap scan --baseline go-crap-baseline.json --fail-regression'
gocrap --baseline go-crap-baseline.json --fail-regression
cat > internal/domain/order/shipping_test.go <<'GO'
package order

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestShippingCents(t *testing.T) {
	t.Parallel()
	order := func(count int, m Membership) Order {
		return Order{ID: "o", Items: make([]LineItem, count), Membership: m}
	}
	tests := []struct {
		name   string
		order  Order
		region string
		want   int
	}{
		{name: "empty order", order: order(0, MembershipNone), region: "us", want: 0},
		{name: "small US order", order: order(2, MembershipNone), region: "us", want: 500},
		{name: "large US order", order: order(4, MembershipNone), region: "us", want: 0},
		{name: "small EU order", order: order(2, MembershipNone), region: "eu", want: 1200},
		{name: "large UK order", order: order(6, MembershipNone), region: "uk", want: 900},
		{name: "VIP elsewhere", order: order(2, MembershipVIP), region: "jp", want: 300},
		{name: "small order elsewhere", order: order(2, MembershipNone), region: "jp", want: 4000},
		{name: "large order elsewhere", order: order(11, MembershipNone), region: "jp", want: 2500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, ShippingCents(tt.order, tt.region))
		})
	}
}
GO
gitd add -A; gitd commit -qm "test shipping rules"; cover
echo '# after adding tests for ShippingCents'
echo '$ crapgate -changed-since main'
crapgate -changed-since main; echo "exit=$?"
echo '$ crapgate -baseline crap-baseline.json'
crapgate -baseline crap-baseline.json; echo "exit=$?"
python3 -I -c "import sys; p=sys.argv[1]; s=open(p).read(); open(p,'w').write(s.replace('\tcache[key] = out\n','\tif len(out) > 100 {\n\t\tout = out[:100]\n\t}\n\tcache[key] = out\n',1))" internal/legacy/report.go
cover
echo '# a baselined function gets worse: one more branch, no new test'
echo '$ crapgate -baseline crap-baseline.json'
crapgate -baseline crap-baseline.json; echo "exit=$?"
echo '$ go-crap scan --baseline go-crap-baseline.json --fail-regression'
gocrap --baseline go-crap-baseline.json --fail-regression
gitd checkout -q -- internal/legacy/report.go
