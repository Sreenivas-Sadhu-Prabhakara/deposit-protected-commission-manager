package commission

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseMoney(t *testing.T) {
	cases := []struct {
		in    string
		want  Money
		fails string
	}{
		{in: "", want: 0},
		{in: "0", want: 0},
		{in: "1250", want: 125000},
		{in: "1250.1", want: 125010},
		{in: "1250.10", want: 125010},
		{in: "1250.05", want: 125005},
		{in: "1,250.10", want: 125010},
		{in: " 1250.50 ", want: 125050},
		{in: "₹1250.50", want: 125050},
		{in: "₱1250.50", want: 125050},
		{in: "-42", want: -4200},
		{in: "+42", want: 4200},
		{in: ".75", want: 75},
		{in: "0.01", want: 1},
		{in: "1250.123", fails: "more than two decimal places"},
		{in: "abc", fails: "not an amount"},
		{in: "12.3.4", fails: "not an amount"},
		{in: "-", fails: "not an amount"},
		{in: "99999999999999999", fails: "larger than this tool will hold"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := ParseMoney(tc.in)
			if tc.fails != "" {
				if err == nil || !strings.Contains(err.Error(), tc.fails) {
					t.Fatalf("ParseMoney(%q) = %v, %v; wanted a refusal mentioning %q", tc.in, got, err, tc.fails)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMoney(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Errorf("ParseMoney(%q) = %d minor units, want %d", tc.in, got, tc.want)
			}
		})
	}
}

func TestMoneyRoundTripsThroughJSONExactly(t *testing.T) {
	// The whole reason money is an integer: a value that cannot be held in a
	// binary float must survive being written and read back.
	for _, in := range []string{"1250.10", "0.01", "-0.07", "99999.99", "0.00"} {
		amount := MustParseMoney(in)
		raw, err := json.Marshal(amount)
		if err != nil {
			t.Fatal(err)
		}
		var back Money
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatal(err)
		}
		if back != amount {
			t.Errorf("%s round-tripped to %s through %s", in, back, raw)
		}
	}
	// A hand-edited file carrying bare minor units still loads.
	var back Money
	if err := json.Unmarshal([]byte("125010"), &back); err != nil {
		t.Fatal(err)
	}
	if back != MustParseMoney("1250.10") {
		t.Errorf("bare minor units loaded as %s", back)
	}
}

func TestMoneyFormat(t *testing.T) {
	cases := []struct {
		amount   string
		currency Currency
		want     string
	}{
		{"1250.10", INR, "₹1,250.10"},
		{"1250.10", PHP, "₱1,250.10"},
		{"0", INR, "₹0.00"},
		{"-500.05", INR, "-₹500.05"},
		{"1234567.89", PHP, "₱1,234,567.89"},
		{"100", "USD", "USD 100.00"},
	}
	for _, tc := range cases {
		if got := MustParseMoney(tc.amount).Format(tc.currency); got != tc.want {
			t.Errorf("%s in %s = %q, want %q", tc.amount, tc.currency, got, tc.want)
		}
	}
}

func TestApplyRoundsHalfAwayFromZeroOnce(t *testing.T) {
	cases := []struct {
		amount string
		rate   string
		want   string
		why    string
	}{
		{"7350", "30", "2205", "a clean third-ish of a clean number"},
		{"7355", "30", "2206.50", "an exact half-paisa-free result"},
		{"1000", "33.33", "333.30", "a rate finer than a whole per cent"},
		{"0.05", "50", "0.03", "half a paisa rounds up, not to even"},
		{"0.01", "50", "0.01", "half of one paisa rounds up to a paisa"},
		{"100", "0", "0", "no rate is no amount"},
		{"0", "30", "0", "no amount is no amount"},
		{"-100", "50", "-50", "a negative amount keeps its sign"},
		{"999.99", "18", "180", "a tax rate on an awkward net"},
		{"12345.67", "12.5", "1543.21", "a rate with a half per cent in it"},
	}
	for _, tc := range cases {
		t.Run(tc.why, func(t *testing.T) {
			rate, err := ParseBasisPoints(tc.rate)
			if err != nil {
				t.Fatal(err)
			}
			if got := MustParseMoney(tc.amount).Apply(rate); got != MustParseMoney(tc.want) {
				t.Errorf("%s%% of %s = %s, want %s", tc.rate, tc.amount, got, tc.want)
			}
		})
	}
}

func TestParseBasisPoints(t *testing.T) {
	cases := []struct {
		in    string
		want  BasisPoints
		fails string
	}{
		{in: "", want: 0},
		{in: "30", want: 3000},
		{in: "30%", want: 3000},
		{in: "18.5", want: 1850},
		{in: "0.25", want: 25},
		{in: "100", want: 10000},
		{in: "33.33", want: 3333},
		{in: "101", fails: "between 0 and 100"},
		{in: "-5", fails: "percentage"},
		{in: "1.234", fails: "finer than a hundredth"},
		{in: "many", fails: "percentage"},
	}
	for _, tc := range cases {
		got, err := ParseBasisPoints(tc.in)
		if tc.fails != "" {
			if err == nil || !strings.Contains(err.Error(), tc.fails) {
				t.Errorf("ParseBasisPoints(%q) = %v, %v; wanted a refusal mentioning %q", tc.in, got, err, tc.fails)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseBasisPoints(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseBasisPoints(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestBasisPointsPercent(t *testing.T) {
	for _, tc := range []struct {
		bps  BasisPoints
		want string
	}{{3000, "30"}, {1850, "18.5"}, {25, "0.25"}, {10000, "100"}, {0, "0"}, {3333, "33.33"}} {
		if got := tc.bps.Percent(); got != tc.want {
			t.Errorf("%d bps = %q, want %q", tc.bps, got, tc.want)
		}
	}
}

func TestNormaliseCurrency(t *testing.T) {
	for _, tc := range []struct {
		in    string
		want  Currency
		fails bool
	}{
		{in: "", want: INR},
		{in: "inr", want: INR},
		{in: " php ", want: PHP},
		{in: "Rs.", fails: true},
		{in: "RUPEE", fails: true},
		{in: "IN1", fails: true},
	} {
		got, err := NormaliseCurrency(tc.in)
		if tc.fails {
			if err == nil {
				t.Errorf("NormaliseCurrency(%q) = %q, wanted a refusal", tc.in, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("NormaliseCurrency(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestCheckAmountRefusesWhatCannotBeAddedSafely(t *testing.T) {
	if err := CheckAmount(MoneyLimit); err != nil {
		t.Errorf("the limit itself should be accepted: %v", err)
	}
	if err := CheckAmount(MoneyLimit + 1); err == nil {
		t.Error("an amount over the limit should be refused")
	}
	if err := CheckAmount(-MoneyLimit - 1); err == nil {
		t.Error("a large negative amount should be refused")
	}
}
