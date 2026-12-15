package commission

import (
	"encoding/csv"
	"io"
	"strconv"
)

// Export.
//
// Two sheets come out of this tool, and both are written so a spreadsheet
// reads them without being argued with: amounts as plain decimals with no
// symbol or separator, dates as YYYY-MM-DD, one header row.
//
// There is no import. A ledger that could be replaced from a spreadsheet would
// not be append-only — the whole protection would last exactly as long as it
// took somebody to open the CSV, change a figure and bring it back. The export
// is for the accountant, for the buyer and for a backup that can be read in
// twenty years; the record itself stays where the tool can keep its promises
// about it.

// WriteLedgerCSV writes one commission's ledger, with the three balances as
// they stood after each entry. It is the statement a buyer is given.
func WriteLedgerCSV(w io.Writer, c *Commission) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"commission", "entry", "seq", "on", "recorded_on", "kind", "what",
		"amount", "currency", "method", "reference", "milestone", "reverses",
		"reversed_by", "note", "recorded_by",
		"deposit_held_after", "earned_after", "payable_after",
	}); err != nil {
		return err
	}
	for _, row := range c.Ledger.Statement() {
		e := row.Entry
		if err := out.Write([]string{
			c.Ref, e.ID, strconv.Itoa(e.Seq), e.On.String(), e.RecordedOn.String(),
			string(e.Kind), row.What, e.Amount.String(), string(c.Currency),
			string(e.Method), e.Reference, e.Milestone, e.Reverses, row.ReversedBy,
			e.Note, e.By,
			row.DepositHeld.String(), row.Earned.String(), row.Payable.String(),
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteBookCSV writes one row per commission: the headline figures for the
// whole book, which is what an accountant asks for at the end of a year.
func WriteBookCSV(w io.Writer, r *Register, asOf Date) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"ref", "buyer", "title", "stage", "currency", "opened_on", "agreed_on",
		"delivered_on", "cancelled_on", "closed_on",
		"price", "deposit_due", "deposit_received", "deposit_held",
		"earned", "settled", "payable_by_buyer", "credit_to_buyer",
		"cash_received", "cash_refunded", "milestones", "approved",
		"reconciled", "next_action",
	}); err != nil {
		return err
	}
	for i := range r.Commissions {
		c := &r.Commissions[i]
		b := c.Balances()
		action, _ := c.NextAction(asOf)
		if err := out.Write([]string{
			c.Ref, c.Buyer.Name, c.Scope.Title, string(c.Stage()), string(c.Currency),
			c.OpenedOn.String(), c.AgreedOn.String(), c.DeliveredOn.String(),
			c.CancelledOn.String(), c.ClosedOn.String(),
			c.Total().String(), c.DepositDue().String(), b.DepositReceived.String(), b.DepositHeld.String(),
			b.Earned.String(), b.Settled.String(), b.PayableByBuyer.String(), b.CreditToBuyer.String(),
			b.CashReceived.String(), b.CashRefunded.String(),
			strconv.Itoa(len(c.Milestones)), strconv.Itoa(c.ApprovedCount()),
			strconv.FormatBool(c.Reconcile().Balanced), action,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
