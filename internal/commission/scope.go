package commission

import (
	"fmt"
	"strings"
)

// The quote, the scope and the deposit terms.
//
// A commission that falls apart almost never falls apart over the money. It
// falls apart because the two sides were picturing different objects, and the
// money was the first place the difference showed. So the agreement sheet this
// tool produces starts with what is being made, down to the awkward details
// nobody enjoys raising — who supplies the silk, how many changes are included
// before a change costs money, what happens if the buyer walks away in week
// three — and only then gets to the price.

// LineKind separates the parts of a price a buyer reads differently. Materials
// are the line a buyer accepts without argument; labour is the one they
// question; and a tool that merges them invites the question.
type LineKind string

const (
	LineWork     LineKind = "work"
	LineMaterial LineKind = "material"
	LineDelivery LineKind = "delivery"
	LineOther    LineKind = "other"
)

// AllLineKinds is every line kind, in the order a quote reads.
func AllLineKinds() []LineKind { return []LineKind{LineWork, LineMaterial, LineDelivery, LineOther} }

// Label is the line kind in words.
func (k LineKind) Label() string {
	switch k {
	case LineWork:
		return "Work"
	case LineMaterial:
		return "Materials"
	case LineDelivery:
		return "Delivery and packing"
	case LineOther:
		return "Other"
	default:
		return string(k)
	}
}

// ParseLineKind reads a line kind, defaulting to work.
func ParseLineKind(raw string) (LineKind, error) {
	candidate := LineKind(strings.ToLower(strings.TrimSpace(raw)))
	if candidate == "" {
		return LineWork, nil
	}
	for _, k := range AllLineKinds() {
		if k == candidate {
			return k, nil
		}
	}
	return "", fmt.Errorf("%q is not a kind of quote line", raw)
}

// QuoteLine is one priced row. The quantity is a whole number and the unit
// price is in minor units, so the line total is an exact product and never a
// rounded one.
type QuoteLine struct {
	Kind      LineKind `json:"kind"`
	What      string   `json:"what"`
	Quantity  int      `json:"quantity"`
	UnitPrice Money    `json:"unitPrice"`
}

// Total is the line's exact amount.
func (l QuoteLine) Total() Money { return Money(int64(l.Quantity)) * l.UnitPrice }

// Validate checks one line before it goes on a quote.
func (l QuoteLine) Validate() error {
	if strings.TrimSpace(l.What) == "" {
		return fmt.Errorf("a quote line needs to say what it is for")
	}
	if l.Quantity <= 0 {
		return fmt.Errorf("%q has a quantity of %d: a quote line is at least one of something", l.What, l.Quantity)
	}
	if l.Quantity > 1_000_000 {
		return fmt.Errorf("%q has a quantity of %d, which is more than this tool will hold", l.What, l.Quantity)
	}
	if l.UnitPrice < 0 {
		return fmt.Errorf("%q has a negative price; record a reduction as a discount, not as a negative line", l.What)
	}
	if err := CheckAmount(l.Total()); err != nil {
		return fmt.Errorf("%q: %w", l.What, err)
	}
	if _, err := ParseLineKind(string(l.Kind)); err != nil {
		return err
	}
	return nil
}

// TaxTerms is whatever indirect tax the maker is actually registered for.
//
// This tool ships no rate and no threshold, and that is deliberate. An Indian
// craft maker may be below the GST registration threshold and charge no GST at
// all; above it, the rate on a handicraft, a textile or a work of art depends
// on what the thing is and on a schedule that changes. A Philippine maker may
// be VAT-registered, or liable to percentage tax instead, or neither. None of
// that can be guessed from the little this tool knows, so the rate is a field
// the maker fills in from what their own accountant or RDO told them, and the
// label is theirs too.
type TaxTerms struct {
	Registered bool        `json:"registered"`
	Label      string      `json:"label"`
	RateBps    BasisPoints `json:"rateBps"`
	// Number is the GSTIN or the BIR TIN, printed on the agreement sheet
	// because an invoice without it is not an invoice.
	Number string `json:"number"`
	Note   string `json:"note"`
}

// Validate checks the tax terms.
func (t TaxTerms) Validate() error {
	if t.RateBps < 0 || t.RateBps > 10000 {
		return fmt.Errorf("a tax rate of %s per cent is not a rate between 0 and 100", t.RateBps.Percent())
	}
	if t.Registered && strings.TrimSpace(t.Label) == "" {
		return fmt.Errorf("name the tax you are registered for, so the agreement sheet can print it")
	}
	return nil
}

// Quote is the priced scope. Every figure is derived from the lines: the
// subtotal, the discount, the tax and the total are recomputed whenever they
// are asked for, so a line edited after the quote was first drawn cannot leave
// a stale total behind it.
type Quote struct {
	Lines    []QuoteLine `json:"lines"`
	Discount Money       `json:"discount"`
	// DiscountWhy is printed next to the discount. A discount with no reason
	// on it is the one line a buyer comes back to.
	DiscountWhy string   `json:"discountWhy"`
	Tax         TaxTerms `json:"tax"`
}

// QuoteTotals is the quote added up.
type QuoteTotals struct {
	Work     Money `json:"work"`
	Material Money `json:"material"`
	Delivery Money `json:"delivery"`
	Other    Money `json:"other"`
	Subtotal Money `json:"subtotal"`
	Discount Money `json:"discount"`
	Net      Money `json:"net"`
	Tax      Money `json:"tax"`
	Total    Money `json:"total"`
}

// Totals adds the quote up. The tax is worked out on the net of discount,
// because a discount reduces the consideration and the tax follows the
// consideration.
func (q Quote) Totals() QuoteTotals {
	var t QuoteTotals
	for _, line := range q.Lines {
		amount := line.Total()
		switch line.Kind {
		case LineMaterial:
			t.Material += amount
		case LineDelivery:
			t.Delivery += amount
		case LineOther:
			t.Other += amount
		default:
			t.Work += amount
		}
		t.Subtotal += amount
	}
	t.Discount = Min(AtLeastZero(q.Discount), t.Subtotal)
	t.Net = t.Subtotal - t.Discount
	if q.Tax.Registered {
		t.Tax = t.Net.Apply(q.Tax.RateBps)
	}
	t.Total = t.Net + t.Tax
	return t
}

// Total is the figure the deposit and the milestones are worked out from.
func (q Quote) Total() Money { return q.Totals().Total }

// Validate checks the whole quote.
func (q Quote) Validate() error {
	for _, line := range q.Lines {
		if err := line.Validate(); err != nil {
			return err
		}
	}
	if q.Discount < 0 {
		return fmt.Errorf("a negative discount is a surcharge; add it as a quote line instead")
	}
	if err := q.Tax.Validate(); err != nil {
		return err
	}
	totals := q.Totals()
	if q.Discount > totals.Subtotal {
		return fmt.Errorf("the discount of %s is more than the %s the lines come to", q.Discount.String(), totals.Subtotal.String())
	}
	return CheckAmount(totals.Total)
}

// DepositMode is how the deposit is worked out from the price.
type DepositMode string

const (
	DepositPercent DepositMode = "percent"
	DepositFixed   DepositMode = "fixed"
	DepositNone    DepositMode = "none"
)

// CancellationPolicy is what happens to the deposit if the commission is
// called off. It is the term that causes the arguments, so the tool makes the
// maker choose one deliberately and prints it on the agreement sheet in the
// buyer's own words.
type CancellationPolicy string

const (
	// Refundable — the held deposit comes back, less anything owed for work
	// already approved.
	Refundable CancellationPolicy = "refundable"
	// CappedFee — the maker keeps an agreed cancellation fee, or the value of
	// the work already approved, whichever is the greater; the rest comes back.
	CappedFee CancellationPolicy = "capped-fee"
	// NonRefundable — the maker keeps the whole deposit.
	NonRefundable CancellationPolicy = "non-refundable"
)

// AllPolicies is every policy the interface offers.
func AllPolicies() []CancellationPolicy {
	return []CancellationPolicy{Refundable, CappedFee, NonRefundable}
}

// Label is the policy in words.
func (p CancellationPolicy) Label() string {
	switch p {
	case Refundable:
		return "Refundable, less work already approved"
	case CappedFee:
		return "An agreed cancellation fee, or approved work, whichever is greater"
	case NonRefundable:
		return "Non-refundable in full"
	default:
		return string(p)
	}
}

// ParsePolicy reads a policy, defaulting to the capped fee, which is the only
// one of the three that is fair to both sides in the ordinary case.
func ParsePolicy(raw string) (CancellationPolicy, error) {
	candidate := CancellationPolicy(strings.ToLower(strings.TrimSpace(raw)))
	if candidate == "" {
		return CappedFee, nil
	}
	for _, p := range AllPolicies() {
		if p == candidate {
			return p, nil
		}
	}
	return "", fmt.Errorf("%q is not a cancellation policy this tool records", raw)
}

// DepositTerms is what the deposit is and what happens to it.
type DepositTerms struct {
	Mode    DepositMode `json:"mode"`
	RateBps BasisPoints `json:"rateBps"`
	Fixed   Money       `json:"fixed"`

	Policy CancellationPolicy `json:"policy"`
	// FeeBps and FeeFixed set the cancellation fee under the capped-fee
	// policy. Whichever is non-zero is used; if both are, the fixed amount
	// wins, because a maker who typed an amount meant an amount.
	FeeBps   BasisPoints `json:"feeBps"`
	FeeFixed Money       `json:"feeFixed"`

	// DueBefore is what the deposit has to be in hand before. It is a sentence,
	// not a date: "before any silk is cut".
	DueBefore string `json:"dueBefore"`
	Note      string `json:"note"`
}

// DefaultDepositTerms is what a new commission starts with: a third up front,
// a cancellation fee capped at a tenth of the price, and nothing asserted
// about what anybody's law requires. Both figures are this tool's own
// suggestion and the maker changes them.
func DefaultDepositTerms() DepositTerms {
	return DepositTerms{
		Mode:      DepositPercent,
		RateBps:   3333,
		Policy:    CappedFee,
		FeeBps:    1000,
		DueBefore: "before any material is bought or cut",
	}
}

// Due is the deposit the terms ask for on a given price.
func (d DepositTerms) Due(total Money) Money {
	switch d.Mode {
	case DepositFixed:
		return Min(AtLeastZero(d.Fixed), AtLeastZero(total))
	case DepositNone:
		return 0
	default:
		return AtLeastZero(total).Apply(d.RateBps)
	}
}

// CancellationFee is the agreed compensation the maker may keep if the buyer
// calls the commission off, under the terms as they stand. Under a refundable
// policy it is nothing; under a non-refundable one it is the whole deposit
// asked for, which is why the tool warns about that policy wherever it appears.
func (d DepositTerms) CancellationFee(total Money) Money {
	switch d.Policy {
	case Refundable:
		return 0
	case NonRefundable:
		return d.Due(total)
	default:
		if d.FeeFixed > 0 {
			return Min(d.FeeFixed, AtLeastZero(total))
		}
		return AtLeastZero(total).Apply(d.FeeBps)
	}
}

// Validate checks the deposit terms.
func (d DepositTerms) Validate() error {
	switch d.Mode {
	case DepositPercent, DepositFixed, DepositNone, "":
	default:
		return fmt.Errorf("%q is not a way of working out a deposit", d.Mode)
	}
	if d.RateBps < 0 || d.RateBps > 10000 {
		return fmt.Errorf("a deposit of %s per cent is not a percentage between 0 and 100", d.RateBps.Percent())
	}
	if d.FeeBps < 0 || d.FeeBps > 10000 {
		return fmt.Errorf("a cancellation fee of %s per cent is not a percentage between 0 and 100", d.FeeBps.Percent())
	}
	if d.Fixed < 0 || d.FeeFixed < 0 {
		return fmt.Errorf("a negative deposit or fee is not one")
	}
	if err := CheckAmount(d.Fixed); err != nil {
		return err
	}
	if err := CheckAmount(d.FeeFixed); err != nil {
		return err
	}
	if _, err := ParsePolicy(string(d.Policy)); err != nil {
		return err
	}
	return nil
}

// Scope is what is being made, written so that neither side can later claim it
// meant something else. Every field here exists because it is a thing craft
// commissions actually argue about.
type Scope struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Includes    []string `json:"includes"`
	Excludes    []string `json:"excludes"`
	// Dimensions, material, colour and finish: the four facts a photograph
	// cannot settle after the event.
	Dimensions string `json:"dimensions"`
	Material   string `json:"material"`
	Colour     string `json:"colour"`
	Finish     string `json:"finish"`
	// MaterialsBy is who supplies the material. A buyer who sends their own
	// silk and a maker who buys it are two different commissions.
	MaterialsBy string `json:"materialsBy"`
	// RevisionsIncluded is how many rounds of changes the price covers, and
	// what a further one costs. "Unlimited changes" is how a commission eats a
	// maker alive.
	RevisionsIncluded int   `json:"revisionsIncluded"`
	ExtraRevisionFee  Money `json:"extraRevisionFee"`
	// Delivery is the window in weeks from the day the deposit clears, quoted
	// as a range because that is how it is honestly quoted.
	DeliveryWeeksMin int `json:"deliveryWeeksMin"`
	DeliveryWeeksMax int `json:"deliveryWeeksMax"`
	// DeliveryBy is who carries the risk of the thing in transit.
	DeliveryBy string `json:"deliveryBy"`
	Notes      string `json:"notes"`
}

// Validate checks the scope. It insists on a title and on a delivery window
// that is a window, and otherwise lets a maker say as little or as much as they
// like — an under-described scope is a worse agreement, not an invalid one.
func (s Scope) Validate() error {
	if strings.TrimSpace(s.Title) == "" {
		return fmt.Errorf("the commission needs a title: what is being made?")
	}
	if s.RevisionsIncluded < 0 {
		return fmt.Errorf("a negative number of revisions is not a number of revisions")
	}
	if s.ExtraRevisionFee < 0 {
		return fmt.Errorf("a negative fee for a further revision is not a fee")
	}
	if err := CheckAmount(s.ExtraRevisionFee); err != nil {
		return err
	}
	if s.DeliveryWeeksMin < 0 || s.DeliveryWeeksMax < 0 {
		return fmt.Errorf("a delivery window cannot be a negative number of weeks")
	}
	if s.DeliveryWeeksMax > 0 && s.DeliveryWeeksMin > s.DeliveryWeeksMax {
		return fmt.Errorf("the delivery window runs from %d weeks to %d, which is backwards", s.DeliveryWeeksMin, s.DeliveryWeeksMax)
	}
	if s.DeliveryWeeksMax > 520 {
		return fmt.Errorf("a delivery window of %d weeks is longer than this tool will plan for", s.DeliveryWeeksMax)
	}
	return nil
}

// SplitEvenly divides an amount into n shares that add back up to exactly the
// amount.
//
// It cannot be done by dividing and rounding: ₹10,000 in three is ₹3,333.33
// three times, which is ₹9,999.99, and the missing paisa is the sort of thing
// that makes a buyer ask what else is wrong. So the remainder is spread one
// minor unit at a time over the earliest shares, and the shares add up.
func SplitEvenly(total Money, n int) ([]Money, error) {
	if n <= 0 {
		return nil, fmt.Errorf("cannot split an amount into %d parts", n)
	}
	if n > 200 {
		return nil, fmt.Errorf("%d milestones is more than this tool will plan for", n)
	}
	negative := total < 0
	value := int64(total)
	if negative {
		value = -value
	}
	base, remainder := value/int64(n), value%int64(n)
	shares := make([]Money, n)
	for i := range shares {
		share := base
		if int64(i) < remainder {
			share++
		}
		if negative {
			share = -share
		}
		shares[i] = Money(share)
	}
	return shares, nil
}

// SplitByBps divides an amount by a list of percentages that must add to a
// hundred per cent. Each share is rounded once, and whatever the rounding
// leaves over is put on the LAST share, so the shares add up to the total
// exactly.
//
// Putting the residue on the last share rather than the first is deliberate:
// the last milestone is the one settled at delivery, when both sides are
// looking at the finished object and a few paise either way is the least
// contentious place for it to land.
func SplitByBps(total Money, shares []BasisPoints) ([]Money, error) {
	if len(shares) == 0 {
		return nil, fmt.Errorf("no shares to split by")
	}
	var sum BasisPoints
	for i, bps := range shares {
		if bps < 0 {
			return nil, fmt.Errorf("share %d is %s per cent, which is not a share", i+1, bps.Percent())
		}
		sum += bps
	}
	if sum != 10000 {
		return nil, fmt.Errorf("the shares add up to %s per cent, not 100", sum.Percent())
	}
	out := make([]Money, len(shares))
	var allocated Money
	for i, bps := range shares[:len(shares)-1] {
		out[i] = total.Apply(bps)
		allocated += out[i]
	}
	out[len(out)-1] = total - allocated
	return out, nil
}
