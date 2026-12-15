package commission

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Money is an amount in integer minor units — paise in India, centavos in the
// Philippines. There is not a float anywhere in this tool's arithmetic and
// there is never going to be one.
//
// This matters more here than in most tools. A deposit is somebody else's
// money sitting in the maker's account, and the arithmetic that says how much
// of it is theirs has to be the same arithmetic every time it is run. A binary
// float cannot hold ₹1,250.10 exactly, so a tool that adds a few of them and
// subtracts a few others ends up a paisa out, and a paisa out on a deposit
// statement is the end of the conversation — the buyer stops trusting the
// whole sheet and asks for the lot back.
//
// Minor units also make the awkward cases behave. A 30 per cent deposit on
// ₹7,350 is ₹2,205 exactly; on ₹7,355 it is ₹2,206.50, and the tool rounds
// that to the paise it actually rounds to, once, in one place, rather than
// carrying a repeating fraction through four screens.
type Money int64

// MoneyLimit caps every amount the tool will accept, in minor units: one
// quadrillion, which is ₹10,000,00,00,00,000 — far beyond any craft commission
// and far inside the range where int64 addition cannot overflow after the
// hundreds of entries a ledger might hold.
//
// The cap is not politeness. Without it a pasted number with fifteen digits
// could be added to another and wrap round to a negative balance, and a
// negative balance in a deposit ledger reads as "we owe the buyer money".
const MoneyLimit Money = 1_000_000_000_000_000

// Currency is the three-letter code the amounts are quoted in. The tool does
// no conversion of any kind: one commission book is in one currency, and the
// code is carried so a statement cannot be read as the wrong one.
type Currency string

// The two currencies the catalogue's markets use. Any other three-letter code
// is accepted too — the tool does not police who its users are — but these are
// the ones the interface offers and the ones whose minor unit it knows.
const (
	INR Currency = "INR"
	PHP Currency = "PHP"
)

// Symbol is what to print in front of an amount.
func (c Currency) Symbol() string {
	switch c {
	case INR:
		return "₹"
	case PHP:
		return "₱"
	default:
		return string(c) + " "
	}
}

// MinorName is what one hundredth of this currency is called, used in the
// interface so the owner knows what unit the file holds.
func (c Currency) MinorName() string {
	switch c {
	case INR:
		return "paise"
	case PHP:
		return "centavos"
	default:
		return "minor units"
	}
}

// NormaliseCurrency upper-cases a code and falls back to the Indian rupee for
// an empty one. Three letters is the only shape accepted, because a book whose
// currency reads "Rs." cannot be reconciled against a bank statement.
func NormaliseCurrency(raw string) (Currency, error) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if code == "" {
		return INR, nil
	}
	if len(code) != 3 {
		return "", fmt.Errorf("%q is not a three-letter currency code", raw)
	}
	for _, r := range code {
		if r < 'A' || r > 'Z' {
			return "", fmt.Errorf("%q is not a three-letter currency code", raw)
		}
	}
	return Currency(code), nil
}

// ParseMoney reads a major-unit amount typed by a person — "1250", "1250.10",
// "1,250.10", " 1250.5 " — into exact minor units. It refuses more than two
// decimal places rather than rounding them away, because a third decimal in an
// amount means the person typing it has the wrong number in their head and
// would rather be told.
func ParseMoney(raw string) (Money, error) {
	text := strings.TrimSpace(raw)
	text = strings.ReplaceAll(text, ",", "")
	text = strings.ReplaceAll(text, " ", "")
	text = strings.TrimPrefix(text, "₹")
	text = strings.TrimPrefix(text, "₱")
	if text == "" {
		return 0, nil
	}

	negative := false
	switch text[0] {
	case '-':
		negative, text = true, text[1:]
	case '+':
		text = text[1:]
	}
	if text == "" {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}

	if strings.Count(text, ".") > 1 {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	whole, fraction, hasFraction := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFraction {
		if len(fraction) > 2 {
			return 0, fmt.Errorf("%q has more than two decimal places; money here is exact to the paisa or centavo", raw)
		}
		for len(fraction) < 2 {
			fraction += "0"
		}
	} else {
		fraction = "00"
	}

	units, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	minor, err := strconv.ParseInt(fraction, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	if units > int64(MoneyLimit)/100 {
		return 0, fmt.Errorf("%q is larger than this tool will hold", raw)
	}

	total := Money(units*100 + minor)
	if negative {
		total = -total
	}
	return total, nil
}

// MustParseMoney is for tests and for literals in this repository, where a bad
// amount is a bug rather than bad input.
func MustParseMoney(raw string) Money {
	m, err := ParseMoney(raw)
	if err != nil {
		panic(err)
	}
	return m
}

// String renders the amount in major units with two decimal places and no
// currency symbol: "1250.10", "-42.00", "0.00". It is the form the JSON file
// and the CSV exports use, so a spreadsheet reads it as a number.
func (m Money) String() string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// Format is the amount with the currency's symbol and thousands separators, as
// it is shown to a person. Indian grouping is deliberately not used — a craft
// book is read by buyers in two countries and the plain three-digit grouping is
// the one both read the same way.
func (m Money) Format(c Currency) string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign = "-"
		v = -v
	}
	whole := strconv.FormatInt(v/100, 10)
	var grouped strings.Builder
	for i, digit := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteRune(digit)
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, c.Symbol(), grouped.String(), v%100)
}

// MarshalJSON writes the amount as a JSON string of major units, so the data
// file is readable by a human looking for the figure they remember and cannot
// be silently mangled by a JSON reader that parses every number as a double.
// An amount written as the number 1250.10 and read back by such a reader comes
// back as 1250.0999999999999, which is exactly the class of bug this type
// exists to prevent.
func (m Money) MarshalJSON() ([]byte, error) { return json.Marshal(m.String()) }

// UnmarshalJSON accepts the string form, and also a bare integer of minor
// units so a file hand-edited with "125010" still loads.
func (m *Money) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		parsed, err := ParseMoney(s)
		if err != nil {
			return err
		}
		*m = parsed
		return nil
	}
	var minor int64
	if err := json.Unmarshal(raw, &minor); err != nil {
		return fmt.Errorf("could not read an amount from %s", string(raw))
	}
	*m = Money(minor)
	return nil
}

// ErrAmountRange is returned for an amount outside what the tool will hold.
var ErrAmountRange = errors.New("amount is outside the range this tool will hold")

// CheckAmount validates one amount before it is stored. Every entry that
// reaches the ledger has been through this, which is what lets the replay add
// amounts without re-checking for overflow at every step.
func CheckAmount(m Money) error {
	if m > MoneyLimit || m < -MoneyLimit {
		return fmt.Errorf("%s: %w", m.String(), ErrAmountRange)
	}
	return nil
}

// BasisPoints is a rate in hundredths of a per cent: 3000 is thirty per cent,
// 1850 is 18.5 per cent. A deposit percentage and a tax rate are both held
// this way so the whole tool stays in integers — a "30%" stored as 0.3 is a
// float, and 0.3 is not 0.3.
type BasisPoints int32

// Percent renders the rate the way a person wrote it: "30", "18.5", "0.25".
func (b BasisPoints) Percent() string {
	sign := ""
	v := int64(b)
	if v < 0 {
		sign = "-"
		v = -v
	}
	whole, hundredths := v/100, v%100
	switch {
	case hundredths == 0:
		return fmt.Sprintf("%s%d", sign, whole)
	case hundredths%10 == 0:
		return fmt.Sprintf("%s%d.%d", sign, whole, hundredths/10)
	default:
		return fmt.Sprintf("%s%d.%02d", sign, whole, hundredths)
	}
}

// ParseBasisPoints reads a percentage as a person types it — "30", "30%",
// "18.5" — into basis points.
func ParseBasisPoints(raw string) (BasisPoints, error) {
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if text == "" {
		return 0, nil
	}
	whole, fraction, hasFraction := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFraction {
		if len(fraction) > 2 {
			return 0, fmt.Errorf("%q is finer than a hundredth of a per cent", raw)
		}
		for len(fraction) < 2 {
			fraction += "0"
		}
	} else {
		fraction = "00"
	}
	// A hundred per cent is the most a rate here can be: a deposit cannot be
	// more than the price and a tax cannot be more than the amount taxed.
	units, err := strconv.ParseInt(whole, 10, 32)
	if err != nil || units < 0 || units > 100 {
		return 0, fmt.Errorf("%q is not a percentage between 0 and 100", raw)
	}
	hundredths, err := strconv.ParseInt(fraction, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%q is not a percentage", raw)
	}
	total := units*100 + hundredths
	if total > 10000 {
		return 0, fmt.Errorf("%q is not a percentage between 0 and 100", raw)
	}
	return BasisPoints(total), nil
}

// Apply works out a percentage of an amount in exact minor units, rounding
// half away from zero at the last step and nowhere else.
//
// Half away from zero is the rule a person checking the sum on paper applies:
// half a paisa goes up, and ₹1,250.005 becomes ₹1,250.01 rather than the
// ₹1,250.00 that banker's rounding would give. The tool rounds once, here, and
// every figure downstream is the rounded one, so the deposit shown on the
// quote is the deposit recorded in the ledger to the last paisa.
func (m Money) Apply(rate BasisPoints) Money {
	if rate == 0 || m == 0 {
		return 0
	}
	product := int64(m) * int64(rate)
	negative := product < 0
	if negative {
		product = -product
	}
	// +5000 then divide by 10000 is "round half up" on the 1/10000 scale.
	rounded := (product + 5000) / 10000
	if negative {
		return Money(-rounded)
	}
	return Money(rounded)
}

// Min and Max on amounts, so the clamping in the cancellation arithmetic reads
// as the sentence it is rather than as three lines of if.
func Min(a, b Money) Money {
	if a < b {
		return a
	}
	return b
}

// Max returns the larger of two amounts.
func Max(a, b Money) Money {
	if a > b {
		return a
	}
	return b
}

// AtLeastZero floors an amount at nought. A payable that has gone negative is
// a credit, and the two are reported as separate figures rather than as one
// signed one, because "you owe −₹2,000" is not a sentence anybody reads
// correctly.
func AtLeastZero(m Money) Money { return Max(0, m) }
