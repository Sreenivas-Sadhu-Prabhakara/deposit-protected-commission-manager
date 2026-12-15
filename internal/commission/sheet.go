package commission

import (
	"fmt"
	"io"
)

// The agreement sheet: the record both sides keep.
//
// It is plain text on purpose. A maker can paste it into a WhatsApp message,
// print it on the one sheet of paper they will put in the file, or put it at
// the top of an email, and it will still open in twenty years. A PDF would
// need a dependency, and a dependency to print a page a buyer reads once is
// not a trade worth making.

// sheet is a printer that latches the first write error, so the body below
// reads as the document it produces rather than as a hundred error checks.
// Nothing is written after a failure, and the error comes back at the end.
type sheet struct {
	w   io.Writer
	err error
}

func (s *sheet) line(format string, args ...any) {
	if s.err != nil {
		return
	}
	_, s.err = fmt.Fprintf(s.w, format+"\n", args...)
}

// field prints a label and a value, skipping the line entirely when the value
// is empty — an agreement with eleven em-dashes on it looks like a form nobody
// filled in, which is what it would be.
func (s *sheet) field(label, value string) {
	if value == "" {
		return
	}
	s.line("  %-30s %s", label+":", value)
}

func (s *sheet) amount(label, value string) { s.line("  %-34s %16s", label, value) }

// AgreementSheet writes the agreement for one commission: what is being made,
// what it costs, what the deposit is, what the buyer approves, what happens if
// it ends early, and where the money stands today.
func AgreementSheet(w io.Writer, maker Party, c *Commission) error {
	s := &sheet{w: w}
	cur := c.Currency
	totals := c.Quote.Totals()

	s.line("COMMISSION AGREEMENT — %s", c.Ref)
	s.line("======================================================================")
	s.line("  Maker    %s", orDash(maker.Name))
	s.field("           contact", maker.Contact)
	s.line("  Buyer    %s", orDash(c.Buyer.Name))
	s.field("           contact", c.Buyer.Contact)
	s.line("  Opened   %-14s   Agreed  %s", orDash(c.OpenedOn.String()), orDash(c.AgreedOn.String()))
	s.line("  Stage    %s", c.Stage().Label())

	s.line("\nWHAT IS BEING MADE")
	s.line("  %s", orDash(c.Scope.Title))
	if c.Scope.Description != "" {
		s.line("  %s", c.Scope.Description)
	}
	s.field("Dimensions", c.Scope.Dimensions)
	s.field("Material", c.Scope.Material)
	s.field("Colour", c.Scope.Colour)
	s.field("Finish", c.Scope.Finish)
	s.field("Material supplied by", c.Scope.MaterialsBy)
	s.field("Delivery and risk in transit", c.Scope.DeliveryBy)
	for _, include := range c.Scope.Includes {
		s.line("  included      %s", include)
	}
	for _, exclude := range c.Scope.Excludes {
		s.line("  NOT included  %s", exclude)
	}
	s.line("  %-30s %d included, then %s each", "Changes to the design:",
		c.Scope.RevisionsIncluded, c.Scope.ExtraRevisionFee.Format(cur))
	if from, to, ok := c.DeliveryWindow(); ok {
		s.line("  %-30s %s to %s (%d–%d weeks from the deposit)", "Delivery window:",
			from, to, c.Scope.DeliveryWeeksMin, c.Scope.DeliveryWeeksMax)
	} else if c.Scope.DeliveryWeeksMax > 0 {
		s.line("  %-30s %d–%d weeks from the day the deposit arrives", "Delivery window:",
			c.Scope.DeliveryWeeksMin, c.Scope.DeliveryWeeksMax)
	}
	if c.Scope.Notes != "" {
		s.line("  %s", c.Scope.Notes)
	}

	s.line("\nTHE PRICE")
	for _, line := range c.Quote.Lines {
		s.line("  %-32s %5d x %13s = %14s", trim(line.What, 32), line.Quantity,
			line.UnitPrice.Format(cur), line.Total().Format(cur))
	}
	s.line("  %-54s %14s", "Subtotal", totals.Subtotal.Format(cur))
	if totals.Discount > 0 {
		s.line("  %-54s %14s", "Less discount — "+orDash(c.Quote.DiscountWhy), "-"+totals.Discount.Format(cur))
	}
	if c.Quote.Tax.Registered {
		s.line("  %-54s %14s", fmt.Sprintf("%s at %s per cent (registration %s)",
			orDash(c.Quote.Tax.Label), c.Quote.Tax.RateBps.Percent(), orDash(c.Quote.Tax.Number)),
			totals.Tax.Format(cur))
	}
	s.line("  %-54s %14s", "TOTAL", totals.Total.Format(cur))

	s.line("\nTHE DEPOSIT")
	switch c.Deposit.Mode {
	case DepositNone:
		s.line("  No deposit is being taken on this commission.")
	case DepositFixed:
		s.line("  %s, payable %s.", c.DepositDue().Format(cur), orDash(c.Deposit.DueBefore))
	default:
		s.line("  %s per cent of the price — %s — payable %s.",
			c.Deposit.RateBps.Percent(), c.DepositDue().Format(cur), orDash(c.Deposit.DueBefore))
	}
	s.line("  If the commission is called off: %s.", c.Deposit.Policy.Label())
	switch c.Deposit.Policy {
	case CappedFee:
		s.line("  The agreed cancellation fee is %s. The maker keeps the GREATER of that fee", c.CancellationFee().Format(cur))
		s.line("  and the value of the work the buyer has already approved — never both — and")
		s.line("  the rest of the deposit comes back.")
	case Refundable:
		s.line("  The deposit comes back in full, less the value of work already approved.")
	case NonRefundable:
		s.line("  The whole deposit is kept. Note that a forfeited advance is recoverable only")
		s.line("  so far as it is reasonable compensation for the loss actually suffered, under")
		s.line("  section 74 of the Indian Contract Act, 1872 and article 1229 of the Civil Code")
		s.line("  of the Philippines (Republic Act No. 386). This is the term most often reduced.")
	}
	if c.Deposit.Note != "" {
		s.line("  %s", c.Deposit.Note)
	}

	if len(c.Milestones) > 0 {
		s.line("\nWHAT THE BUYER APPROVES, AND WHAT EACH APPROVAL EARNS")
		for _, m := range c.Milestones {
			s.line("  %-4s %-32s %14s   %s", m.ID, trim(m.Name, 32), m.Share.Format(cur), m.State().Label())
			if m.What != "" {
				s.line("       %s", m.What)
			}
			if m.State() == Approved {
				s.line("       approved by %s on %s", orDash(m.ApprovedBy), m.ApprovedOn)
			}
		}
		if un := c.Unallocated(); un != 0 {
			s.line("  %-37s %14s", "Not covered by any milestone", un.Format(cur))
		}
		s.line("  Approval is given against a photograph of the stage. The photograph stays on")
		s.line("  the maker's own machine; this tool records only where it is kept.")
	}

	b := c.Balances()
	s.line("\nWHERE THE MONEY STANDS")
	s.amount("Deposit received", b.DepositReceived.Format(cur))
	s.amount("Deposit still held on trust", b.DepositHeld.Format(cur))
	s.amount("Approved work earned to date", b.Earned.Format(cur))
	s.amount("Settled so far", b.Settled.Format(cur))
	s.amount("Payable by the buyer", b.PayableByBuyer.Format(cur))
	s.amount("Credit owed back to the buyer", b.CreditToBuyer.Format(cur))
	s.line("  Ledger: %d %s, %d reversed by a correction. Reconciled: %t.",
		b.Entries, plural(b.Entries, "entry", "entries"), b.Reversed, c.Reconcile().Balanced)

	if !c.CancelledOn.Zero() {
		s.line("\nCANCELLED on %s by %s", c.CancelledOn, orDash(c.CancelledBy))
		s.line("  %s", orDash(c.CancelReason))
	}

	s.line("\nTHE NAMED RULES BEHIND THESE TERMS")
	for _, r := range AllRules() {
		if r.Basis != Statute {
			continue
		}
		s.line("  %-22s %s", r.Topic, r.Instrument)
	}
	s.line("\n  %s", AdvanceNote(c.Quote.Tax.Registered, c.Supply, c.Quote.Tax.Label))
	s.line("\n  This sheet is a record of what the two sides agreed, produced by a tool that")
	s.line("  records and computes but MOVES NO MONEY. No payment is taken, sent, held or")
	s.line("  verified by it. It is not legal advice and it is not a contract drafted by")
	s.line("  anybody qualified to draft one. Have it checked before you rely on it.")
	return s.err
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func trim(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	if n <= 1 {
		return string(runes[:n])
	}
	return string(runes[:n-1]) + "…"
}
