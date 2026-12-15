package commission

import (
	"strings"
	"testing"
)

// A commission priced at a round figure, so the arithmetic in the table below
// can be checked in the head.
func testCommission(t *testing.T, price string, policy CancellationPolicy, feePercent string) *Commission {
	t.Helper()
	fee, err := ParseBasisPoints(feePercent)
	if err != nil {
		t.Fatal(err)
	}
	c := &Commission{
		Ref:      "C-001",
		Buyer:    Party{Name: "Lakshmi Iyer"},
		Currency: INR,
		OpenedOn: today,
		AgreedOn: today,
		Scope:    Scope{Title: "Hand-woven Kanjivaram, nine yards", DeliveryWeeksMin: 8, DeliveryWeeksMax: 12},
		Quote: Quote{Lines: []QuoteLine{
			{Kind: LineWork, What: "Weaving", Quantity: 1, UnitPrice: MustParseMoney(price)},
		}},
		Deposit: DepositTerms{Mode: DepositPercent, RateBps: 3000, Policy: policy, FeeBps: fee},
	}
	c.Normalise()
	return c
}

func record(t *testing.T, c *Commission, kind EntryKind, amount string, method Method, reference string) {
	t.Helper()
	if _, err := c.Record(Entry{
		Kind: kind, Amount: MustParseMoney(amount), Method: method, Reference: reference, On: today,
	}, today); err != nil {
		t.Fatalf("recording %s %s: %v", kind, amount, err)
	}
}

func TestCancellationArithmetic(t *testing.T) {
	cases := []struct {
		name   string
		policy CancellationPolicy
		fee    string
		// setup runs the entries that put the commission where the case needs it.
		setup func(t *testing.T, c *Commission)

		wantApplied   string
		wantForfeited string
		wantRefunded  string
		wantFeeCharge string
		wantBuyerPays string
		wantGetsBack  string
	}{
		{
			name:   "a fully refundable deposit with no work approved comes straight back",
			policy: Refundable, fee: "0",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "412233445566")
			},
			wantApplied: "0", wantForfeited: "0", wantRefunded: "3000",
			wantFeeCharge: "0", wantBuyerPays: "0", wantGetsBack: "3000",
		},
		{
			name:   "a capped fee takes its share and returns the rest — a partial forfeit",
			policy: CappedFee, fee: "15",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
			},
			// 15% of ₹10,000 is ₹1,500. No work approved, so the whole fee is
			// forfeited from the deposit and ₹1,500 goes back.
			wantApplied: "0", wantForfeited: "1500", wantRefunded: "1500",
			wantFeeCharge: "0", wantBuyerPays: "0", wantGetsBack: "1500",
		},
		{
			name:   "approved work beyond the fee swallows the deposit and leaves a balance",
			policy: CappedFee, fee: "15",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
				record(t, c, WorkEarned, "4000", MethodNone, "")
			},
			// ₹4,000 approved beats the ₹1,500 fee, so the fee is not charged
			// on top: the deposit settles ₹3,000 of it and ₹1,000 is still due.
			wantApplied: "3000", wantForfeited: "0", wantRefunded: "0",
			wantFeeCharge: "0", wantBuyerPays: "1000", wantGetsBack: "0",
		},
		{
			name:   "approved work under the fee: the fee tops it up, it is not added to it",
			policy: CappedFee, fee: "15",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
				record(t, c, WorkEarned, "900", MethodNone, "")
			},
			// The maker keeps ₹1,500 in all, not ₹900 + ₹1,500. ₹900 of the
			// deposit settles the approved work and ₹600 is the forfeited
			// top-up.
			wantApplied: "900", wantForfeited: "600", wantRefunded: "1500",
			wantFeeCharge: "0", wantBuyerPays: "0", wantGetsBack: "1500",
		},
		{
			name:   "a deposit too small to cover the fee leaves the rest to collect",
			policy: CappedFee, fee: "15",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "1000", MethodUPI, "1")
			},
			// ₹1,500 of fee against ₹1,000 in hand: the whole deposit is
			// forfeited and ₹500 is charged to the buyer.
			wantApplied: "0", wantForfeited: "1000", wantRefunded: "0",
			wantFeeCharge: "500", wantBuyerPays: "500", wantGetsBack: "0",
		},
		{
			name:   "a non-refundable deposit is kept in full",
			policy: NonRefundable, fee: "0",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
			},
			// The fee under this policy is the deposit asked for, ₹3,000.
			wantApplied: "0", wantForfeited: "3000", wantRefunded: "0",
			wantFeeCharge: "0", wantBuyerPays: "0", wantGetsBack: "0",
		},
		{
			name:   "a buyer who overpaid gets the excess back and is not billed again",
			policy: CappedFee, fee: "15",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
				record(t, c, WorkEarned, "1000", MethodNone, "")
				record(t, c, PaymentReceived, "2000", MethodBank, "NEFT-1")
			},
			// ₹1,000 approved and ₹2,000 already settled against it. The maker
			// is entitled to ₹1,500 IN TOTAL, and has ₹2,000. So nothing is
			// drawn from the deposit at all: the whole ₹3,000 goes back, ₹500
			// of the fee is charged against the money already in hand, and the
			// remaining ₹500 of overpayment is returned. The maker keeps
			// exactly ₹1,500 — not ₹1,000 of work plus a ₹1,500 fee.
			wantApplied: "0", wantForfeited: "0", wantRefunded: "3000",
			wantFeeCharge: "500", wantBuyerPays: "0", wantGetsBack: "3500",
		},
		{
			name:   "no deposit taken at all: the fee is simply charged",
			policy: CappedFee, fee: "15",
			setup:       func(t *testing.T, c *Commission) {},
			wantApplied: "0", wantForfeited: "0", wantRefunded: "0",
			wantFeeCharge: "1500", wantBuyerPays: "1500", wantGetsBack: "0",
		},
		{
			name:   "everything already settled: cancelling costs nobody anything",
			policy: CappedFee, fee: "15",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
				record(t, c, WorkEarned, "3000", MethodNone, "")
				record(t, c, DepositApplied, "3000", MethodNone, "")
			},
			// ₹3,000 of work approved beats the ₹1,500 fee and is fully
			// settled, so there is nothing to apply, forfeit or refund.
			wantApplied: "0", wantForfeited: "0", wantRefunded: "0",
			wantFeeCharge: "0", wantBuyerPays: "0", wantGetsBack: "0",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testCommission(t, "10000", tc.policy, tc.fee)
			tc.setup(t, c)

			s := c.Settle(Cancellation, today)
			for _, check := range []struct {
				name string
				got  Money
				want string
			}{
				{"deposit applied", s.DepositApplied, tc.wantApplied},
				{"deposit forfeited", s.DepositForfeited, tc.wantForfeited},
				{"deposit refunded", s.DepositRefunded, tc.wantRefunded},
				{"fee still to charge", s.FeeStillToCharge, tc.wantFeeCharge},
				{"buyer pays", s.BuyerPays, tc.wantBuyerPays},
				{"buyer gets back", s.BuyerGetsBack, tc.wantGetsBack},
			} {
				if check.got != MustParseMoney(check.want) {
					t.Errorf("%s = %s, want %s", check.name, check.got, check.want)
				}
			}

			// Settling is a pure function: asking twice gives the same answer.
			if again := c.Settle(Cancellation, today); again.BuyerPays != s.BuyerPays || again.DepositRefunded != s.DepositRefunded {
				t.Error("settling twice gave two different answers")
			}

			// Applying the proposal must leave the ledger consistent and the
			// headline figures must be what the proposal promised.
			if _, err := c.Apply(s, today); err != nil {
				t.Fatalf("applying the settlement: %v", err)
			}
			after := c.Balances()
			if after.PayableByBuyer != s.BuyerPays {
				t.Errorf("after applying, payable = %s but the settlement said the buyer pays %s", after.PayableByBuyer, s.BuyerPays)
			}
			if after.DepositHeld != 0 {
				t.Errorf("after a cancellation the deposit held should be nought, got %s", after.DepositHeld)
			}
			if after.CreditToBuyer != 0 {
				t.Errorf("after a cancellation nothing should be left owing back to the buyer, got %s", after.CreditToBuyer)
			}
			if r := c.Reconcile(); !r.Balanced {
				t.Errorf("the ledger does not reconcile after settling: out by %s", r.Difference)
			}
			if problems := c.Validate(); len(problems) > 0 {
				t.Errorf("the commission reports problems after settling: %v", problems)
			}
		})
	}
}

func TestFinalReleaseArithmetic(t *testing.T) {
	cases := []struct {
		name          string
		setup         func(t *testing.T, c *Commission)
		wantApplied   string
		wantRefunded  string
		wantBuyerPays string
		wantClosed    bool
	}{
		{
			name: "the deposit covers part and the buyer pays the rest",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
				record(t, c, WorkEarned, "10000", MethodNone, "")
			},
			wantApplied: "3000", wantRefunded: "0", wantBuyerPays: "7000", wantClosed: false,
		},
		{
			name: "the balance was already paid, so delivery closes it",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
				record(t, c, WorkEarned, "10000", MethodNone, "")
				record(t, c, PaymentReceived, "7000", MethodBank, "NEFT-2")
			},
			wantApplied: "3000", wantRefunded: "0", wantBuyerPays: "0", wantClosed: true,
		},
		{
			name: "a deposit larger than the final price after a scope reduction comes back",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "6000", MethodUPI, "1")
				record(t, c, WorkEarned, "10000", MethodNone, "")
				record(t, c, PriceAdjusted, "-5500", MethodNone, "")
			},
			// ₹4,500 earned against ₹6,000 held: ₹4,500 is applied and ₹1,500
			// goes back.
			wantApplied: "4500", wantRefunded: "1500", wantBuyerPays: "0", wantClosed: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testCommission(t, "10000", CappedFee, "15")
			tc.setup(t, c)
			s := c.Settle(FinalRelease, today)
			if s.CancellationFee != 0 {
				t.Errorf("a delivery charges no cancellation fee, got %s", s.CancellationFee)
			}
			for _, check := range []struct {
				name string
				got  Money
				want string
			}{
				{"deposit applied", s.DepositApplied, tc.wantApplied},
				{"deposit refunded", s.DepositRefunded, tc.wantRefunded},
				{"buyer pays", s.BuyerPays, tc.wantBuyerPays},
			} {
				if check.got != MustParseMoney(check.want) {
					t.Errorf("%s = %s, want %s", check.name, check.got, check.want)
				}
			}
			if s.DepositForfeited != 0 {
				t.Errorf("a delivery forfeits nothing, got %s", s.DepositForfeited)
			}
			if _, err := c.Apply(s, today); err != nil {
				t.Fatalf("applying: %v", err)
			}
			if c.DeliveredOn.Zero() {
				t.Error("applying a final release should mark the piece delivered")
			}
			if closed := !c.ClosedOn.Zero(); closed != tc.wantClosed {
				t.Errorf("closed = %t, want %t", closed, tc.wantClosed)
			}
			if r := c.Reconcile(); !r.Balanced {
				t.Errorf("does not reconcile after delivery: out by %s", r.Difference)
			}
		})
	}
}

func TestFinalReleaseIsBlockedByUnapprovedWork(t *testing.T) {
	c := testCommission(t, "10000", CappedFee, "15")
	if _, err := c.PutMilestone(Milestone{Name: "Warping the loom", Share: MustParseMoney("4000")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PutMilestone(Milestone{Name: "Weaving the body", Share: MustParseMoney("6000")}); err != nil {
		t.Fatal(err)
	}
	s := c.Settle(FinalRelease, today)
	if len(s.Blockers) == 0 {
		t.Fatal("a final release with unapproved milestones should be blocked")
	}
	if !strings.Contains(strings.Join(s.Blockers, " "), "not been approved") {
		t.Errorf("blockers do not mention the unapproved milestones: %v", s.Blockers)
	}
	if _, err := c.Apply(s, today); err == nil {
		t.Error("applying a blocked settlement should be refused")
	}
	if len(c.Ledger.Entries) != 0 {
		t.Error("a refused settlement put entries on the ledger")
	}
}

func TestSettlementRefusesToApplyAgainstAChangedLedger(t *testing.T) {
	c := testCommission(t, "10000", CappedFee, "15")
	record(t, c, DepositReceived, "3000", MethodUPI, "1")
	s := c.Settle(Cancellation, today)
	// The buyer pays something else in while the maker is still reading the
	// sheet. The settlement they were shown no longer describes the ledger.
	record(t, c, DepositReceived, "500", MethodUPI, "2")
	if _, err := c.Apply(s, today); err == nil || !strings.Contains(err.Error(), "has changed") {
		t.Fatalf("applying a stale settlement should be refused, got %v", err)
	}
	if got := c.Balances().DepositHeld; got != MustParseMoney("3500") {
		t.Errorf("the stale application changed the ledger: deposit held = %s", got)
	}
}

func TestCancelRecordsWhoAndWhy(t *testing.T) {
	c := testCommission(t, "10000", CappedFee, "15")
	record(t, c, DepositReceived, "3000", MethodUPI, "1")
	if _, _, err := c.Cancel("Lakshmi Iyer", "", today, today); err == nil {
		t.Error("cancelling with no reason should be refused")
	}
	s, entries, err := c.Cancel("Lakshmi Iyer", "moving abroad", today, today)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("expected a forfeit and a refund, got %d entries", len(entries))
	}
	if c.CancelReason != "moving abroad" || c.CancelledBy != "Lakshmi Iyer" {
		t.Errorf("the cancellation was not recorded: %q by %q", c.CancelReason, c.CancelledBy)
	}
	if c.Stage() != StageCancelled {
		t.Errorf("stage = %s, want cancelled", c.Stage())
	}
	if s.Note == "" {
		t.Error("a settlement should carry a one-line summary")
	}
	// Cancelling twice is refused rather than settling twice.
	if _, _, err := c.Cancel("Lakshmi Iyer", "again", today, today); err == nil {
		t.Error("cancelling an already cancelled commission should be refused")
	}
}

func TestSettlementStepsExplainThemselves(t *testing.T) {
	c := testCommission(t, "10000", CappedFee, "15")
	record(t, c, DepositReceived, "3000", MethodUPI, "1")
	record(t, c, WorkEarned, "900", MethodNone, "")
	s := c.Settle(Cancellation, today)
	if len(s.Steps) < 5 {
		t.Fatalf("expected the working to be set out in steps, got %d", len(s.Steps))
	}
	joined := ""
	for _, step := range s.Steps {
		if step.Why == "" {
			t.Errorf("step %d (%s) has no explanation", step.Step, step.What)
		}
		joined += step.Why + " "
	}
	if !strings.Contains(joined, "floor") {
		t.Error("the working should say the fee is a floor on the compensation, not an addition")
	}
}

func TestNonRefundableIsWarnedAbout(t *testing.T) {
	c := testCommission(t, "10000", NonRefundable, "0")
	record(t, c, DepositReceived, "3000", MethodUPI, "1")
	record(t, c, WorkEarned, "200", MethodNone, "")
	s := c.Settle(Cancellation, today)
	if len(s.Warnings) == 0 {
		t.Fatal("keeping ₹3,000 against ₹200 of approved work should be warned about")
	}
	if !strings.Contains(strings.Join(s.Warnings, " "), "reduces") {
		t.Errorf("the warning should say such a forfeit is the kind a court reduces: %v", s.Warnings)
	}
	if !strings.Contains(strings.Join(c.Warnings(), " "), "reasonable compensation") {
		t.Errorf("the commission itself should warn about the policy: %v", c.Warnings())
	}
}
