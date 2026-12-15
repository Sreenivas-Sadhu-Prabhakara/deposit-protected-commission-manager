package commission

import (
	"fmt"
	"strings"
)

// Settling up: what each side gets when a commission ends, whether it ended
// the way both sides wanted or not.
//
// This is the arithmetic the whole tool exists for, and it is written out step
// by step rather than as one expression, because the maker has to be able to
// hand the working to the buyer and have it read as reasonable. A figure
// nobody can follow is a figure nobody accepts.
//
// The rule, in one paragraph. Work the buyer has already approved is earned
// and is owed for, whatever happens next. The deposit is set against that
// first. What is left of the deposit is dealt with by the cancellation terms,
// and the agreed cancellation fee is a FLOOR on the maker's total
// compensation, never an addition to it — a maker who has already earned more
// than the fee does not also get the fee. Anything still left of the deposit
// goes back to the buyer, and if the buyer has paid more than they owe, that
// comes back too.
//
// The reason the fee is a floor and not an addition is not politeness. A
// forfeited advance is compensation for a loss, and in both of this tool's
// markets compensation is recoverable only so far as it is reasonable:
// section 74 of the Indian Contract Act, 1872 entitles the injured party to
// reasonable compensation not exceeding the sum named, whether or not actual
// damage is proved, and article 1229 of the Civil Code of the Philippines
// (Republic Act No. 386) lets a court reduce a penalty that is iniquitous or
// where the obligation has been partly performed. Charging the full value of
// the approved work AND a flat fee on top of it is the arrangement most likely
// to be reduced, so the tool does not produce it.

// SettlementMode is which of the two endings is being worked out.
type SettlementMode string

const (
	// Cancellation — the commission is being called off before delivery.
	Cancellation SettlementMode = "cancellation"
	// FinalRelease — the piece is finished and is being handed over.
	FinalRelease SettlementMode = "final-release"
)

// SettlementStep is one line of the working, in the order it is done.
type SettlementStep struct {
	Step   int    `json:"step"`
	What   string `json:"what"`
	Amount Money  `json:"amount"`
	Why    string `json:"why"`
}

// Settlement is what each side gets, the working behind it, and the exact
// entries that would put it on the ledger.
//
// Nothing here is written anywhere. A settlement is a proposal: the maker
// reads it, agrees it with the buyer, and only then applies it, at which point
// the entries below are appended to the ledger in the order they appear.
type Settlement struct {
	Mode     SettlementMode     `json:"mode"`
	AsOf     Date               `json:"asOf"`
	Currency Currency           `json:"currency"`
	Policy   CancellationPolicy `json:"policy"`

	// What it was worked out from.
	Price           Money `json:"price"`
	Earned          Money `json:"earned"`
	AlreadySettled  Money `json:"alreadySettled"`
	Due             Money `json:"due"`
	DepositHeld     Money `json:"depositHeld"`
	CancellationFee Money `json:"cancellationFee"`
	Compensation    Money `json:"compensation"`

	// What happens to the money.
	DepositApplied   Money `json:"depositApplied"`
	DepositForfeited Money `json:"depositForfeited"`
	DepositRefunded  Money `json:"depositRefunded"`
	FeeStillToCharge Money `json:"feeStillToCharge"`
	CreditRefunded   Money `json:"creditRefunded"`

	// The two headline figures.
	BuyerPays     Money `json:"buyerPays"`
	BuyerGetsBack Money `json:"buyerGetsBack"`

	Steps    []SettlementStep `json:"steps"`
	Proposed []Entry          `json:"proposed"`
	Blockers []string         `json:"blockers"`
	Warnings []string         `json:"warnings"`
	Note     string           `json:"note"`
}

// Settle works out the ending without changing anything.
//
// It is a pure function of the commission as it stands: the same commission
// settles to the same figures every time it is asked, which is what lets the
// maker show the buyer the sheet today and apply it next week.
func (c *Commission) Settle(mode SettlementMode, asOf Date) Settlement {
	b := c.Balances()
	s := Settlement{
		Mode:           mode,
		AsOf:           asOf,
		Currency:       c.Currency,
		Policy:         c.Deposit.Policy,
		Price:          c.Total(),
		Earned:         b.Earned,
		AlreadySettled: b.Settled,
		Due:            b.Earned - b.Settled,
		DepositHeld:    b.DepositHeld,
	}
	if s.AsOf.Zero() {
		s.AsOf = Today()
	}

	// Step 1 — work already approved is owed for, whatever happens next.
	s.Steps = append(s.Steps, SettlementStep{
		Step: 1, What: "Approved work still to be paid for", Amount: AtLeastZero(s.Due),
		Why: fmt.Sprintf("%s of this commission has been approved by the buyer, and %s of it has already been settled.",
			s.Earned.Format(c.Currency), s.AlreadySettled.Format(c.Currency)),
	})

	// Step 2 — the compensation the maker is entitled to IN TOTAL for this
	// commission. On a cancellation that is the greater of everything the work
	// has earned and the agreed fee; on a delivery there is no fee, only what
	// the work earned.
	//
	// The floor is on the total, not on the part still unpaid, and that
	// distinction is the whole of the rule. Measured against the unpaid part, a
	// maker who had already been paid in full for ₹3,000 of approved work could
	// still charge a ₹1,500 fee on top of it — which is precisely the "the work
	// and the fee" double charge the floor exists to prevent.
	if mode == Cancellation {
		s.CancellationFee = c.CancellationFee()
		s.Compensation = Max(s.Earned, s.CancellationFee)
		s.Steps = append(s.Steps, SettlementStep{
			Step: 2, What: "Compensation the terms entitle the maker to, in total", Amount: AtLeastZero(s.Compensation),
			Why: fmt.Sprintf("The terms are %q, which sets an agreed cancellation fee of %s. The fee is a floor on the maker's total compensation, not an addition to the approved work: they keep the greater of the two, never both.",
				strings.ToLower(c.Deposit.Policy.Label()), s.CancellationFee.Format(c.Currency)),
		})
	} else {
		s.Compensation = s.Earned
		s.Steps = append(s.Steps, SettlementStep{
			Step: 2, What: "Compensation the terms entitle the maker to, in total", Amount: AtLeastZero(s.Compensation),
			Why: "The piece is being delivered, so there is no cancellation fee: what is owed is the approved work and nothing else.",
		})
	}

	// What of that compensation is still to be collected, and how much of it
	// the deposit in hand can cover.
	draw := AtLeastZero(s.Compensation - s.AlreadySettled)
	fromDeposit := Min(s.DepositHeld, draw)

	// Step 3 — the held deposit is set against the approved work first. This
	// part settles a payable and earns nothing new.
	s.DepositApplied = Min(fromDeposit, AtLeastZero(s.Due))
	// Step 4 — whatever of the draw the approved work did not account for is
	// the forfeited part: it earns the fee and settles it in the same breath,
	// because the cash is already in the maker's hands.
	s.DepositForfeited = fromDeposit - s.DepositApplied
	// Step 5 — the rest of the deposit is the buyer's and goes back.
	s.DepositRefunded = s.DepositHeld - fromDeposit
	// Step 6 — compensation over and above what the work earned, which the
	// forfeited deposit did not already account for, is charged as a fee.
	s.FeeStillToCharge = AtLeastZero(s.Compensation - s.Earned - s.DepositForfeited)

	s.Steps = append(s.Steps,
		SettlementStep{Step: 3, What: "Deposit set against the approved work", Amount: s.DepositApplied,
			Why: "The deposit was taken to protect this work, so it pays for it before anything else happens."},
		SettlementStep{Step: 4, What: "Deposit kept as the agreed compensation", Amount: s.DepositForfeited,
			Why: "The part of the fee the approved work did not already cover, taken from the deposit that is in hand."},
		SettlementStep{Step: 5, What: "Deposit returned to the buyer", Amount: s.DepositRefunded,
			Why: "Whatever is left of the deposit once the maker's compensation is taken out is the buyer's money."},
	)

	// What the buyer still has to pay, and what comes back to them.
	//
	// Both come from the balance the ledger would show AFTER the entries
	// above, not from the draw on the deposit. The difference matters in
	// exactly one case and it is the case that catches people out: a buyer who
	// has already overpaid. Working "what the buyer pays" from the fee alone
	// would bill them again for money they had already handed over, and then
	// refund it in the next line.
	payableAfter := s.Due - s.DepositApplied + s.FeeStillToCharge
	s.BuyerPays = AtLeastZero(payableAfter)
	// A buyer who has paid more than they owe gets the excess back, up to the
	// cash they actually put in — a balance written off by the maker is not
	// cash and cannot be refunded.
	s.CreditRefunded = Min(AtLeastZero(-payableAfter), b.PaymentsNet)
	s.BuyerGetsBack = s.DepositRefunded + s.CreditRefunded

	if s.FeeStillToCharge > 0 {
		s.Steps = append(s.Steps, SettlementStep{
			Step: 6, What: "Compensation the deposit could not cover", Amount: s.FeeStillToCharge,
			Why: "The agreed fee is larger than the deposit in hand, so the difference is charged and falls due from the buyer.",
		})
	}
	if s.CreditRefunded > 0 {
		s.Steps = append(s.Steps, SettlementStep{
			Step: len(s.Steps) + 1, What: "Overpayment returned to the buyer", Amount: s.CreditRefunded,
			Why: "The buyer has paid more than the commission earned, and the excess is theirs.",
		})
	}

	s.Proposed = s.entries(mode)
	s.Blockers = c.settlementBlockers(mode)
	s.Warnings = c.settlementWarnings(s, b)
	s.Note = s.summary(c.Currency)
	return s
}

// entries turns the figures into the exact ledger entries, in the order they
// must be appended: the deposit is applied before it is forfeited, because the
// ledger will not let a deposit be set against work that is not yet earned,
// and a forfeit earns as it settles.
func (s Settlement) entries(mode SettlementMode) []Entry {
	what := "cancellation"
	if mode == FinalRelease {
		what = "final release on delivery"
	}
	ref := fmt.Sprintf("Settlement on %s (%s)", s.AsOf, what)

	out := []Entry{}
	if s.DepositApplied > 0 {
		out = append(out, Entry{Kind: DepositApplied, On: s.AsOf, Amount: s.DepositApplied,
			Note: ref + ": deposit set against approved work"})
	}
	if s.DepositForfeited > 0 {
		out = append(out, Entry{Kind: DepositForfeited, On: s.AsOf, Amount: s.DepositForfeited,
			Note: ref + ": deposit kept as the agreed compensation"})
	}
	if s.FeeStillToCharge > 0 {
		// The shortfall is its own kind rather than a change of scope, so the
		// agreed price of the piece stays the agreed price of the piece. A
		// cancellation fee is not a price rise and should not read as one on
		// the sheet the buyer is given.
		out = append(out, Entry{Kind: FeeCharged, On: s.AsOf, Amount: s.FeeStillToCharge,
			Note: ref + ": agreed cancellation fee the deposit could not cover"})
	}
	if s.DepositRefunded > 0 {
		out = append(out, Entry{Kind: DepositRefunded, On: s.AsOf, Amount: s.DepositRefunded,
			Method: MethodNone, Note: ref + ": deposit returned to the buyer"})
	}
	if s.CreditRefunded > 0 {
		out = append(out, Entry{Kind: PaymentRefunded, On: s.AsOf, Amount: s.CreditRefunded,
			Method: MethodNone, Note: ref + ": overpayment returned to the buyer"})
	}
	return out
}

func (s Settlement) summary(currency Currency) string {
	switch {
	case s.BuyerPays > 0 && s.BuyerGetsBack > 0:
		return fmt.Sprintf("The buyer pays a further %s and gets %s back.", s.BuyerPays.Format(currency), s.BuyerGetsBack.Format(currency))
	case s.BuyerPays > 0:
		return fmt.Sprintf("The buyer owes a further %s.", s.BuyerPays.Format(currency))
	case s.BuyerGetsBack > 0:
		return fmt.Sprintf("The buyer gets %s back and owes nothing further.", s.BuyerGetsBack.Format(currency))
	default:
		return "Nothing moves either way: the deposit and the payments exactly cover what was earned."
	}
}

// settlementBlockers are the reasons a settlement should not be applied yet.
// They do not stop the figures being shown — a maker is entitled to see what
// cancelling today would cost — but applying one over a blocker is almost
// always a mistake.
func (c *Commission) settlementBlockers(mode SettlementMode) []string {
	var out []string
	if !c.CancelledOn.Zero() {
		out = append(out, fmt.Sprintf("This commission was already cancelled on %s.", c.CancelledOn))
	}
	if !c.ClosedOn.Zero() {
		out = append(out, fmt.Sprintf("This commission was closed on %s.", c.ClosedOn))
	}
	if mode == FinalRelease {
		var waiting []string
		for _, m := range c.Milestones {
			if m.State() != Approved {
				waiting = append(waiting, fmt.Sprintf("%s (%s)", m.Name, strings.ToLower(m.State().Label())))
			}
		}
		if len(waiting) > 0 {
			out = append(out, fmt.Sprintf("%d milestone%s not been approved by the buyer: %s.",
				len(waiting), map[bool]string{true: " has", false: "s have"}[len(waiting) == 1], strings.Join(waiting, "; ")))
		}
		// Only a commission that HAS milestones has to have them add up. One
		// settled in a single lump at delivery is a legitimate arrangement and
		// the tool does not stand in its way.
		if un := c.Unallocated(); un > 0 && len(c.Milestones) > 0 {
			out = append(out, fmt.Sprintf("%s of the price is not covered by any milestone, so approving every milestone still leaves it unearned. Add a final milestone for it, or adjust the price.",
				un.Format(c.Currency)))
		}
	}
	return out
}

func (c *Commission) settlementWarnings(s Settlement, b Balances) []string {
	var out []string
	if s.Mode == Cancellation && c.Deposit.Policy == NonRefundable && s.DepositForfeited > 0 {
		out = append(out, fmt.Sprintf("These terms keep %s of the buyer's deposit as compensation against %s of work they approved. A forfeit far beyond the loss actually suffered is the kind a court reduces — see the named rules on the agreement sheet.",
			s.DepositForfeited.Format(c.Currency), s.Earned.Format(c.Currency)))
	}
	if s.Mode == Cancellation && s.DepositHeld == 0 && s.Compensation > 0 {
		out = append(out, "There is no deposit in hand, so nothing protects the compensation: the whole of it has to be collected from the buyer after the event.")
	}
	if b.Untraceable > 0 {
		out = append(out, "Some payments on this ledger have no reference against them, so the cash side of this settlement cannot be matched to a statement.")
	}
	if s.Mode == FinalRelease && s.Earned < c.Total() {
		out = append(out, fmt.Sprintf("Only %s of the %s agreed price has been earned, so this release collects only that. If the rest is still to be charged, record it before delivering.",
			s.Earned.Format(c.Currency), c.Total().Format(c.Currency)))
	}
	if s.Mode == FinalRelease && s.DepositRefunded > 0 {
		out = append(out, fmt.Sprintf("The deposit in hand is %s more than the final price, which happens after a change of scope reduced it. The difference goes back to the buyer.",
			s.DepositRefunded.Format(c.Currency)))
	}
	return out
}

// Apply appends a settlement's entries to the ledger and records the ending.
// It refuses if the ledger has moved since the settlement was worked out, so a
// figure shown to a buyer cannot be applied against a different balance.
func (c *Commission) Apply(s Settlement, today Date) ([]Entry, error) {
	if len(s.Blockers) > 0 {
		return nil, fmt.Errorf("%s", s.Blockers[0])
	}
	current := c.Balances()
	if current.Earned != s.Earned || current.Settled != s.AlreadySettled || current.DepositHeld != s.DepositHeld {
		return nil, fmt.Errorf("the ledger has changed since this settlement was worked out: work it out again before applying it")
	}

	applied := make([]Entry, 0, len(s.Proposed))
	// The entries are appended to a copy first. A settlement is several
	// entries that only make sense together, and half of one on the ledger
	// would be worse than none.
	trial := Ledger{Entries: make([]Entry, len(c.Ledger.Entries), len(c.Ledger.Entries)+len(s.Proposed))}
	copy(trial.Entries, c.Ledger.Entries)
	for _, draft := range s.Proposed {
		saved, err := trial.Append(draft, c.Currency, today)
		if err != nil {
			return nil, fmt.Errorf("settling up: %w", err)
		}
		applied = append(applied, saved)
	}
	c.Ledger = trial

	switch s.Mode {
	case Cancellation:
		if c.CancelledOn.Zero() {
			c.CancelledOn = s.AsOf
		}
	case FinalRelease:
		if c.DeliveredOn.Zero() {
			c.DeliveredOn = s.AsOf
		}
		if c.Balances().PayableByBuyer == 0 && c.Balances().DepositHeld == 0 {
			c.ClosedOn = s.AsOf
		}
	}
	return applied, nil
}

// Cancel works a cancellation out and applies it in one step, recording who
// called it off and why.
func (c *Commission) Cancel(by, why string, asOf, today Date) (Settlement, []Entry, error) {
	if strings.TrimSpace(why) == "" {
		return Settlement{}, nil, fmt.Errorf("record why the commission was cancelled: it is the first thing either side will look for")
	}
	s := c.Settle(Cancellation, asOf)
	entries, err := c.Apply(s, today)
	if err != nil {
		return s, nil, err
	}
	c.CancelledBy = strings.TrimSpace(by)
	c.CancelReason = strings.TrimSpace(why)
	return s, entries, nil
}

// Deliver works the final release out and applies it, marking the piece
// delivered. The commission is closed only if nothing is left outstanding
// either way — a delivery with a balance still to collect stays open.
func (c *Commission) Deliver(asOf, today Date) (Settlement, []Entry, error) {
	s := c.Settle(FinalRelease, asOf)
	entries, err := c.Apply(s, today)
	if err != nil {
		return s, nil, err
	}
	return s, entries, nil
}
