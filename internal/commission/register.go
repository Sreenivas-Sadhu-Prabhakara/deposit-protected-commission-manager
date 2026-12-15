package commission

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The book: every commission the maker has taken, and the one figure that
// matters across all of them — how much of the money in the bank account is
// not theirs yet.

// Register is the whole data file: who the maker is, what they default to, and
// every commission.
type Register struct {
	Maker    Party    `json:"maker"`
	Currency Currency `json:"currency"`
	Tax      TaxTerms `json:"tax"`
	// Defaults a new commission starts from, so a maker sets their own terms
	// once rather than on every piece.
	DefaultDeposit     DepositTerms `json:"defaultDeposit"`
	DefaultRevisions   int          `json:"defaultRevisions"`
	DefaultDeliveryMin int          `json:"defaultDeliveryMin"`
	DefaultDeliveryMax int          `json:"defaultDeliveryMax"`

	Commissions []Commission `json:"commissions"`
}

// New is an empty register with this tool's starting suggestions in it.
func New() *Register {
	return &Register{
		Currency:           INR,
		DefaultDeposit:     DefaultDepositTerms(),
		DefaultRevisions:   2,
		DefaultDeliveryMin: 6,
		DefaultDeliveryMax: 10,
		Commissions:        []Commission{},
	}
}

// Normalise fills in what a loaded file may be missing. It never changes an
// amount, a date, a kind or a ledger entry.
func (r *Register) Normalise() {
	if r.Currency == "" {
		r.Currency = INR
	}
	if r.DefaultDeposit.Mode == "" {
		r.DefaultDeposit = DefaultDepositTerms()
	}
	if r.Commissions == nil {
		r.Commissions = []Commission{}
	}
	for i := range r.Commissions {
		if r.Commissions[i].Currency == "" {
			r.Commissions[i].Currency = r.Currency
		}
		r.Commissions[i].Normalise()
	}
}

// Find returns a commission by reference.
func (r *Register) Find(ref string) (*Commission, bool) {
	ref = strings.TrimSpace(ref)
	for i := range r.Commissions {
		if strings.EqualFold(r.Commissions[i].Ref, ref) {
			return &r.Commissions[i], true
		}
	}
	return nil, false
}

// NextRef is the next commission reference: C-001, C-002. A maker who uses
// their own numbering types it in and the tool keeps theirs.
func (r *Register) NextRef() string {
	highest := 0
	for _, c := range r.Commissions {
		if n, err := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(c.Ref), "C-")); err == nil && n > highest {
			highest = n
		}
	}
	return fmt.Sprintf("C-%03d", highest+1)
}

// Open starts a commission from the register's defaults. The ledger starts
// empty and every balance it will ever show comes from entries added to it.
func (r *Register) Open(buyer Party, scope Scope, today Date) (*Commission, error) {
	if strings.TrimSpace(buyer.Name) == "" {
		return nil, fmt.Errorf("a commission needs a buyer: who is it for?")
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if scope.RevisionsIncluded == 0 {
		scope.RevisionsIncluded = r.DefaultRevisions
	}
	if scope.DeliveryWeeksMin == 0 && scope.DeliveryWeeksMax == 0 {
		scope.DeliveryWeeksMin, scope.DeliveryWeeksMax = r.DefaultDeliveryMin, r.DefaultDeliveryMax
	}
	c := Commission{
		Ref:        r.NextRef(),
		Buyer:      buyer,
		Currency:   r.Currency,
		OpenedOn:   today,
		Scope:      scope,
		Quote:      Quote{Lines: []QuoteLine{}, Tax: r.Tax},
		Deposit:    r.DefaultDeposit,
		Milestones: []Milestone{},
		Ledger:     Ledger{Entries: []Entry{}},
	}
	c.Normalise()
	r.Commissions = append(r.Commissions, c)
	return &r.Commissions[len(r.Commissions)-1], nil
}

// Remove deletes a commission that has no ledger entries.
//
// A commission with entries on it is never deleted. The entries are the record
// of somebody's money, and a tool that lets the person holding the money make
// the record disappear is not a tool either side should trust. A finished
// commission is closed, not removed.
func (r *Register) Remove(ref string) error {
	for i := range r.Commissions {
		if !strings.EqualFold(r.Commissions[i].Ref, strings.TrimSpace(ref)) {
			continue
		}
		if n := len(r.Commissions[i].Ledger.Entries); n > 0 {
			return fmt.Errorf("%s has %d %s on its ledger and cannot be deleted. Close it instead: the record of a deposit is not the maker's to erase",
				r.Commissions[i].Ref, n, plural(n, "entry", "entries"))
		}
		r.Commissions = append(r.Commissions[:i], r.Commissions[i+1:]...)
		return nil
	}
	return fmt.Errorf("there is no commission %s in this book", ref)
}

// Row is one commission as it appears on the board, with the figures already
// worked out so the interface adds nothing up for itself.
type Row struct {
	Ref         string   `json:"ref"`
	Buyer       string   `json:"buyer"`
	Title       string   `json:"title"`
	Stage       Stage    `json:"stage"`
	StageLabel  string   `json:"stageLabel"`
	Currency    Currency `json:"currency"`
	Price       Money    `json:"price"`
	DepositDue  Money    `json:"depositDue"`
	DepositHeld Money    `json:"depositHeld"`
	Earned      Money    `json:"earned"`
	Payable     Money    `json:"payable"`
	Credit      Money    `json:"credit"`
	Approved    int      `json:"approved"`
	Milestones  int      `json:"milestones"`
	NextAction  string   `json:"nextAction"`
	Urgency     string   `json:"urgency"`
	Warnings    int      `json:"warnings"`
	Reconciled  bool     `json:"reconciled"`
}

// Board is every commission, worst first: the ones waiting on the maker before
// the ones waiting on somebody else.
func (r *Register) Board(asOf Date) []Row {
	rows := make([]Row, 0, len(r.Commissions))
	for i := range r.Commissions {
		rows = append(rows, r.Commissions[i].Row(asOf))
	}
	order := map[string]int{"act": 0, "chase": 1, "waiting": 2, "steady": 3, "done": 4}
	sort.SliceStable(rows, func(a, b int) bool {
		if order[rows[a].Urgency] != order[rows[b].Urgency] {
			return order[rows[a].Urgency] < order[rows[b].Urgency]
		}
		return rows[a].Ref < rows[b].Ref
	})
	return rows
}

// Row is one commission's board line.
func (c *Commission) Row(asOf Date) Row {
	b := c.Balances()
	row := Row{
		Ref:         c.Ref,
		Buyer:       c.Buyer.Name,
		Title:       c.Scope.Title,
		Stage:       c.Stage(),
		Currency:    c.Currency,
		Price:       c.Total(),
		DepositDue:  c.DepositOutstanding(),
		DepositHeld: b.DepositHeld,
		Earned:      b.Earned,
		Payable:     b.PayableByBuyer,
		Credit:      b.CreditToBuyer,
		Approved:    c.ApprovedCount(),
		Milestones:  len(c.Milestones),
		Warnings:    len(c.Warnings()),
		Reconciled:  c.Reconcile().Balanced,
	}
	row.StageLabel = row.Stage.Label()
	row.NextAction, row.Urgency = c.NextAction(asOf)
	return row
}

// NextAction is the one thing to do about this commission now, and whose court
// the ball is in. It is derived, never stored, so it cannot be out of date.
func (c *Commission) NextAction(asOf Date) (action, urgency string) {
	b := c.Balances()
	if !c.Reconcile().Balanced {
		return "This ledger does not reconcile. Check the data file — see the warnings.", "act"
	}
	if !c.CancelledOn.Zero() {
		if b.DepositHeld > 0 {
			return fmt.Sprintf("Cancelled, and %s of deposit is still held. Settle it.", b.DepositHeld.Format(c.Currency)), "act"
		}
		if b.PayableByBuyer > 0 {
			return fmt.Sprintf("Cancelled with %s still to collect from the buyer.", b.PayableByBuyer.Format(c.Currency)), "chase"
		}
		return "Cancelled and settled.", "done"
	}
	if !c.ClosedOn.Zero() {
		return "Closed. Nothing outstanding either way.", "done"
	}
	if c.AgreedOn.Zero() {
		return "Draft. Agree the scope and the deposit terms with the buyer, then mark it agreed.", "act"
	}
	if len(c.Quote.Lines) == 0 {
		return "No priced lines on the quote yet.", "act"
	}
	if due := c.DepositOutstanding(); due > 0 {
		return fmt.Sprintf("Waiting for %s of deposit before the work starts.", due.Format(c.Currency)), "chase"
	}
	for _, m := range c.Milestones {
		if m.State() == Submitted {
			return fmt.Sprintf("%s is with the buyer for approval since %s.", m.Name, m.SubmittedOn), "waiting"
		}
	}
	for _, m := range c.Milestones {
		if m.State() == Rejected {
			return fmt.Sprintf("%s came back with changes asked for: %s", m.Name, m.RejectionNote), "act"
		}
	}
	if b.PayableByBuyer > 0 {
		return fmt.Sprintf("%s is payable by the buyer for work they have approved.", b.PayableByBuyer.Format(c.Currency)), "chase"
	}
	if b.CreditToBuyer > 0 {
		return fmt.Sprintf("The buyer has overpaid by %s. Refund it or set it against the next milestone.", b.CreditToBuyer.Format(c.Currency)), "act"
	}
	if !c.DeliveredOn.Zero() {
		if b.DepositHeld > 0 {
			return fmt.Sprintf("Delivered, with %s of deposit still held on trust. Apply it or refund it, then close.", b.DepositHeld.Format(c.Currency)), "act"
		}
		return "Delivered and paid for. Close it.", "act"
	}
	if len(c.Milestones) == 0 {
		return "Agreed and the deposit is in. Set the milestones the buyer will approve.", "act"
	}
	if c.ApprovedCount() == len(c.Milestones) && c.Unallocated() <= 0 {
		return "Every milestone is approved. Work out the final release and deliver.", "act"
	}
	for _, m := range c.Milestones {
		if m.State() == Planned {
			if !m.DueOn.Zero() && !asOf.Zero() && !m.DueOn.After(asOf) {
				return fmt.Sprintf("%s was due on %s and has not been submitted to the buyer.", m.Name, m.DueOn), "act"
			}
			return fmt.Sprintf("Next: make %s and send the buyer a photograph.", m.Name), "steady"
		}
	}
	return "In progress.", "steady"
}

// Totals is the figure a maker needs before they spend anything: how much of
// the money in the account belongs to buyers, how much has been earned, and
// how much is still to come in.
type Totals struct {
	Currency  Currency `json:"currency"`
	Open      int      `json:"open"`
	Closed    int      `json:"closed"`
	Cancelled int      `json:"cancelled"`

	DepositHeld    Money `json:"depositHeld"`
	Earned         Money `json:"earned"`
	Payable        Money `json:"payable"`
	Credit         Money `json:"credit"`
	DepositDue     Money `json:"depositDue"`
	Committed      Money `json:"committed"`
	Unreconciled   int   `json:"unreconciled"`
	NeedsAttention int   `json:"needsAttention"`
}

// Sum adds the book up. Commissions in a different currency from the book's
// own are counted but their amounts are left out of the money totals, because
// adding two currencies together is how a tool starts lying.
func (r *Register) Sum(asOf Date) Totals {
	t := Totals{Currency: r.Currency}
	for i := range r.Commissions {
		c := &r.Commissions[i]
		switch c.Stage() {
		case StageSettled:
			t.Closed++
		case StageCancelled:
			t.Cancelled++
		default:
			t.Open++
		}
		if !c.Reconcile().Balanced {
			t.Unreconciled++
		}
		if _, urgency := c.NextAction(asOf); urgency == "act" {
			t.NeedsAttention++
		}
		if c.Currency != r.Currency {
			continue
		}
		b := c.Balances()
		t.DepositHeld += b.DepositHeld
		t.Earned += b.Earned
		t.Payable += b.PayableByBuyer
		t.Credit += b.CreditToBuyer
		t.DepositDue += c.DepositOutstanding()
		if c.CancelledOn.Zero() && c.ClosedOn.Zero() {
			t.Committed += AtLeastZero(c.Total() - b.Earned)
		}
	}
	return t
}

// Currencies is every currency in the book, so the interface can say plainly
// when a total covers only some of it.
func (r *Register) Currencies() []Currency {
	seen := map[Currency]bool{r.Currency: true}
	out := []Currency{r.Currency}
	for _, c := range r.Commissions {
		if !seen[c.Currency] {
			seen[c.Currency] = true
			out = append(out, c.Currency)
		}
	}
	return out
}

// Validate checks the whole book and reports every problem it found, keyed by
// commission reference.
func (r *Register) Validate() map[string][]string {
	out := map[string][]string{}
	seen := map[string]bool{}
	for i := range r.Commissions {
		c := &r.Commissions[i]
		key := strings.ToUpper(c.Ref)
		if seen[key] {
			out[c.Ref] = append(out[c.Ref], "this reference appears twice in the book")
		}
		seen[key] = true
		if problems := c.Validate(); len(problems) > 0 {
			out[c.Ref] = append(out[c.Ref], problems...)
		}
	}
	return out
}
