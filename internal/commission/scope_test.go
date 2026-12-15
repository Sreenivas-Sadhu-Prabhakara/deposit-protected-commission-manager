package commission

import (
	"strings"
	"testing"
)

func TestQuoteTotals(t *testing.T) {
	cases := []struct {
		name     string
		quote    Quote
		subtotal string
		discount string
		tax      string
		total    string
	}{
		{
			name: "lines add exactly, quantities multiply exactly",
			quote: Quote{Lines: []QuoteLine{
				{Kind: LineWork, What: "Weaving, 40 days", Quantity: 1, UnitPrice: MustParseMoney("48000")},
				{Kind: LineMaterial, What: "Mulberry silk", Quantity: 9, UnitPrice: MustParseMoney("1850.50")},
				{Kind: LineMaterial, What: "Zari", Quantity: 1, UnitPrice: MustParseMoney("6200")},
				{Kind: LineDelivery, What: "Insured courier", Quantity: 1, UnitPrice: MustParseMoney("850")},
			}},
			subtotal: "71704.50", discount: "0", tax: "0", total: "71704.50",
		},
		{
			name: "a discount comes off before the tax",
			quote: Quote{
				Lines:    []QuoteLine{{What: "Carved teak door", Quantity: 1, UnitPrice: MustParseMoney("100000")}},
				Discount: MustParseMoney("5000"),
				Tax:      TaxTerms{Registered: true, Label: "GST", RateBps: 1200},
			},
			subtotal: "100000", discount: "5000", tax: "11400", total: "106400",
		},
		{
			name: "an unregistered maker charges no tax whatever the rate says",
			quote: Quote{
				Lines: []QuoteLine{{What: "Portrait", Quantity: 1, UnitPrice: MustParseMoney("25000")}},
				Tax:   TaxTerms{Registered: false, RateBps: 1800},
			},
			subtotal: "25000", discount: "0", tax: "0", total: "25000",
		},
		{
			name: "tax on an awkward net rounds once, to the paisa",
			quote: Quote{
				Lines: []QuoteLine{{What: "Inlay work", Quantity: 3, UnitPrice: MustParseMoney("3333.33")}},
				Tax:   TaxTerms{Registered: true, Label: "GST", RateBps: 1800},
			},
			// 3 x 3333.33 = 9999.99; 18% of that is 1799.9982, which rounds to
			// 1800.00 and not to 1799.99.
			subtotal: "9999.99", discount: "0", tax: "1800", total: "11799.99",
		},
		{
			name:     "an empty quote comes to nothing",
			quote:    Quote{},
			subtotal: "0", discount: "0", tax: "0", total: "0",
		},
		{
			name: "a discount larger than the lines is clamped, not negative",
			quote: Quote{
				Lines:    []QuoteLine{{What: "Small piece", Quantity: 1, UnitPrice: MustParseMoney("500")}},
				Discount: MustParseMoney("900"),
			},
			subtotal: "500", discount: "500", tax: "0", total: "0",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.quote.Totals()
			for _, check := range []struct {
				name string
				got  Money
				want string
			}{
				{"subtotal", got.Subtotal, tc.subtotal},
				{"discount", got.Discount, tc.discount},
				{"tax", got.Tax, tc.tax},
				{"total", got.Total, tc.total},
			} {
				if check.got != MustParseMoney(check.want) {
					t.Errorf("%s = %s, want %s", check.name, check.got, check.want)
				}
			}
			if got.Work+got.Material+got.Delivery+got.Other != got.Subtotal {
				t.Error("the per-kind subtotals do not add up to the subtotal")
			}
		})
	}
}

func TestQuoteValidation(t *testing.T) {
	cases := []struct {
		name  string
		quote Quote
		fails string
	}{
		{"a line with no description", Quote{Lines: []QuoteLine{{Quantity: 1, UnitPrice: 100}}}, "what it is for"},
		{"a line of nought things", Quote{Lines: []QuoteLine{{What: "Silk", Quantity: 0, UnitPrice: 100}}}, "at least one of something"},
		{"a negative unit price", Quote{Lines: []QuoteLine{{What: "Silk", Quantity: 1, UnitPrice: -100}}}, "negative price"},
		{"a negative discount", Quote{Discount: -100}, "negative discount"},
		{"a tax with no name", Quote{Tax: TaxTerms{Registered: true, RateBps: 1200}}, "Name the tax"},
		{"an impossible tax rate", Quote{Tax: TaxTerms{Registered: true, Label: "GST", RateBps: 12000}}, "not a rate between 0 and 100"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.quote.Validate()
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.fails)) {
				t.Fatalf("got %v, wanted a refusal mentioning %q", err, tc.fails)
			}
		})
	}
	good := Quote{
		Lines: []QuoteLine{{Kind: LineWork, What: "Weaving", Quantity: 1, UnitPrice: MustParseMoney("48000")}},
		Tax:   TaxTerms{Registered: true, Label: "GST", RateBps: 500, Number: "29ABCDE1234F1Z5"},
	}
	if err := good.Validate(); err != nil {
		t.Errorf("a sound quote was refused: %v", err)
	}
}

func TestDepositDueAndCancellationFee(t *testing.T) {
	cases := []struct {
		name    string
		terms   DepositTerms
		price   string
		wantDue string
		wantFee string
	}{
		{
			name:  "a third up front, a tenth as the fee",
			terms: DefaultDepositTerms(), price: "10000",
			wantDue: "3333", wantFee: "1000",
		},
		{
			name:  "a third of an awkward price rounds once",
			terms: DefaultDepositTerms(), price: "7355",
			// 33.33% of 7355 = 2451.4215, to 2451.42
			wantDue: "2451.42", wantFee: "735.50",
		},
		{
			name:  "a fixed deposit is taken as typed",
			terms: DepositTerms{Mode: DepositFixed, Fixed: MustParseMoney("5000"), Policy: CappedFee, FeeFixed: MustParseMoney("1200")},
			price: "10000", wantDue: "5000", wantFee: "1200",
		},
		{
			name:  "a fixed deposit larger than the price is clamped to the price",
			terms: DepositTerms{Mode: DepositFixed, Fixed: MustParseMoney("50000"), Policy: Refundable},
			price: "10000", wantDue: "10000", wantFee: "0",
		},
		{
			name:  "no deposit means no deposit",
			terms: DepositTerms{Mode: DepositNone, Policy: CappedFee, FeeBps: 1000},
			price: "10000", wantDue: "0", wantFee: "1000",
		},
		{
			name:  "a non-refundable policy makes the fee the whole deposit",
			terms: DepositTerms{Mode: DepositPercent, RateBps: 4000, Policy: NonRefundable},
			price: "10000", wantDue: "4000", wantFee: "4000",
		},
		{
			name:  "a refundable policy has no fee at all",
			terms: DepositTerms{Mode: DepositPercent, RateBps: 4000, Policy: Refundable, FeeBps: 2500},
			price: "10000", wantDue: "4000", wantFee: "0",
		},
		{
			name:  "a fixed fee wins over a percentage one",
			terms: DepositTerms{Mode: DepositPercent, RateBps: 3000, Policy: CappedFee, FeeBps: 1000, FeeFixed: MustParseMoney("2000")},
			price: "10000", wantDue: "3000", wantFee: "2000",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			price := MustParseMoney(tc.price)
			if got := tc.terms.Due(price); got != MustParseMoney(tc.wantDue) {
				t.Errorf("deposit due = %s, want %s", got, tc.wantDue)
			}
			if got := tc.terms.CancellationFee(price); got != MustParseMoney(tc.wantFee) {
				t.Errorf("cancellation fee = %s, want %s", got, tc.wantFee)
			}
			if err := tc.terms.Validate(); err != nil {
				t.Errorf("sound terms were refused: %v", err)
			}
		})
	}
}

func TestSplitEvenlyAlwaysAddsBackUp(t *testing.T) {
	for _, total := range []string{"10000", "9999.99", "0.07", "1", "0", "123456.78", "-900"} {
		for n := 1; n <= 7; n++ {
			amount := MustParseMoney(total)
			shares, err := SplitEvenly(amount, n)
			if err != nil {
				t.Fatalf("SplitEvenly(%s, %d): %v", total, n, err)
			}
			var sum Money
			biggest, smallest := shares[0], shares[0]
			for _, s := range shares {
				sum += s
				if s > biggest {
					biggest = s
				}
				if s < smallest {
					smallest = s
				}
			}
			if sum != amount {
				t.Errorf("SplitEvenly(%s, %d) = %v, which adds to %s", total, n, shares, sum)
			}
			// No share may be more than one minor unit off any other, or the
			// split is not a split.
			if diff := biggest - smallest; diff > 1 || diff < -1 {
				t.Errorf("SplitEvenly(%s, %d) = %v: shares differ by %s", total, n, shares, diff)
			}
		}
	}
	if _, err := SplitEvenly(100, 0); err == nil {
		t.Error("splitting into nought parts should be refused")
	}
	if _, err := SplitEvenly(100, 500); err == nil {
		t.Error("splitting into five hundred parts should be refused")
	}
}

func TestSplitByBps(t *testing.T) {
	cases := []struct {
		name   string
		total  string
		shares []string
		want   []string
		fails  string
	}{
		{
			name: "a clean thirty, forty, thirty", total: "10000",
			shares: []string{"30", "40", "30"}, want: []string{"3000", "4000", "3000"},
		},
		{
			name: "three equal thirds put the residue on the last share", total: "10000",
			shares: []string{"33.33", "33.33", "33.34"},
			want:   []string{"3333", "3333", "3334"},
		},
		{
			name: "an awkward price still adds back up", total: "9999.99",
			shares: []string{"33.33", "33.33", "33.34"},
			// 33.33% of 9999.99 is 3332.9966..., to 3333.00, twice; the last
			// share takes whatever is left so the three add to the total.
			want: []string{"3333", "3333", "3333.99"},
		},
		{
			name: "one share of everything", total: "500",
			shares: []string{"100"}, want: []string{"500"},
		},
		{
			name: "shares that do not add to a hundred are refused", total: "500",
			shares: []string{"30", "30"}, fails: "add up to 60 per cent",
		},
		{
			name: "no shares at all", total: "500", shares: nil, fails: "no shares",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bps := make([]BasisPoints, 0, len(tc.shares))
			for _, raw := range tc.shares {
				parsed, err := ParseBasisPoints(raw)
				if err != nil {
					t.Fatal(err)
				}
				bps = append(bps, parsed)
			}
			got, err := SplitByBps(MustParseMoney(tc.total), bps)
			if tc.fails != "" {
				if err == nil || !strings.Contains(err.Error(), tc.fails) {
					t.Fatalf("got %v, %v; wanted a refusal mentioning %q", got, err, tc.fails)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var sum Money
			for i, share := range got {
				if share != MustParseMoney(tc.want[i]) {
					t.Errorf("share %d = %s, want %s", i+1, share, tc.want[i])
				}
				sum += share
			}
			if sum != MustParseMoney(tc.total) {
				t.Errorf("the shares add to %s, not to the total %s", sum, tc.total)
			}
		})
	}
}

func TestScopeValidation(t *testing.T) {
	cases := []struct {
		name  string
		scope Scope
		fails string
	}{
		{"no title", Scope{}, "what is being made"},
		{"negative revisions", Scope{Title: "A door", RevisionsIncluded: -1}, "negative number of revisions"},
		{"a backwards delivery window", Scope{Title: "A door", DeliveryWeeksMin: 12, DeliveryWeeksMax: 6}, "backwards"},
		{"a decade-long window", Scope{Title: "A door", DeliveryWeeksMax: 1000}, "longer than this tool will plan for"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.scope.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.fails) {
				t.Fatalf("got %v, wanted a refusal mentioning %q", err, tc.fails)
			}
		})
	}
	good := Scope{Title: "Carved teak door", RevisionsIncluded: 2, DeliveryWeeksMin: 8, DeliveryWeeksMax: 12}
	if err := good.Validate(); err != nil {
		t.Errorf("a sound scope was refused: %v", err)
	}
}
