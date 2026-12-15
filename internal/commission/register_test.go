package commission

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestOpenUsesTheRegistersOwnDefaults(t *testing.T) {
	r := New()
	r.Currency = PHP
	r.DefaultDeposit = DepositTerms{Mode: DepositPercent, RateBps: 5000, Policy: CappedFee, FeeBps: 1500}
	r.DefaultRevisions = 3
	r.DefaultDeliveryMin, r.DefaultDeliveryMax = 4, 6

	c, err := r.Open(Party{Name: "Maria Santos"}, Scope{Title: "Carved narra chest"}, today)
	if err != nil {
		t.Fatal(err)
	}
	if c.Ref != "C-001" {
		t.Errorf("ref = %q, want C-001", c.Ref)
	}
	if c.Currency != PHP {
		t.Errorf("currency = %q, want PHP", c.Currency)
	}
	if c.Scope.RevisionsIncluded != 3 || c.Scope.DeliveryWeeksMax != 6 {
		t.Errorf("the register's scope defaults were not applied: %+v", c.Scope)
	}
	if c.Deposit.RateBps != 5000 {
		t.Errorf("the register's deposit terms were not applied: %+v", c.Deposit)
	}
	if len(c.Ledger.Entries) != 0 {
		t.Error("a new commission starts with an empty ledger")
	}

	second, err := r.Open(Party{Name: "Juan Dela Cruz"}, Scope{Title: "Inlaid table"}, today)
	if err != nil {
		t.Fatal(err)
	}
	if second.Ref != "C-002" {
		t.Errorf("second ref = %q, want C-002", second.Ref)
	}
	if _, err := r.Open(Party{Name: ""}, Scope{Title: "Nothing"}, today); err == nil {
		t.Error("a commission with no buyer should be refused")
	}
}

func TestACommissionWithALedgerIsNeverDeleted(t *testing.T) {
	r := New()
	c, err := r.Open(Party{Name: "Lakshmi Iyer"}, Scope{Title: "Kanjivaram"}, today)
	if err != nil {
		t.Fatal(err)
	}
	// An empty one can go: nothing has happened on it.
	if err := r.Remove(c.Ref); err != nil {
		t.Fatalf("an empty commission should be removable: %v", err)
	}
	c, err = r.Open(Party{Name: "Lakshmi Iyer"}, Scope{Title: "Kanjivaram"}, today)
	if err != nil {
		t.Fatal(err)
	}
	record(t, c, DepositReceived, "3000", MethodUPI, "1")
	err = r.Remove(c.Ref)
	if err == nil || !strings.Contains(err.Error(), "cannot be deleted") {
		t.Fatalf("a commission holding a deposit record should not be deletable, got %v", err)
	}
	if len(r.Commissions) != 1 {
		t.Error("the commission was removed anyway")
	}
	if err := r.Remove("C-999"); err == nil {
		t.Error("removing a commission that is not there should say so")
	}
}

func TestNextActionSaysWhoseCourtTheBallIsIn(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(t *testing.T, c *Commission)
		want    string
		urgency string
	}{
		{
			name:    "a draft needs agreeing",
			setup:   func(t *testing.T, c *Commission) { c.AgreedOn = Date{} },
			want:    "Agree the scope",
			urgency: "act",
		},
		{
			name:    "an agreed commission waits on the deposit",
			setup:   func(t *testing.T, c *Commission) {},
			want:    "Waiting for ₹3,000.00 of deposit",
			urgency: "chase",
		},
		{
			name: "once the deposit is in, the milestones are next",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
			},
			want:    "Set the milestones",
			urgency: "act",
		},
		{
			name: "a submitted milestone waits on the buyer",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
				if _, err := c.PutMilestone(Milestone{Name: "Design", Share: MustParseMoney("10000")}); err != nil {
					t.Fatal(err)
				}
				if err := c.SubmitMilestone("m1", "design.jpg", today, today); err != nil {
					t.Fatal(err)
				}
			},
			want:    "with the buyer for approval",
			urgency: "waiting",
		},
		{
			name: "approved work with a balance has to be chased",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
				record(t, c, WorkEarned, "8000", MethodNone, "")
			},
			want:    "is payable by the buyer",
			urgency: "chase",
		},
		{
			name: "an overpayment needs dealing with",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
				record(t, c, WorkEarned, "1000", MethodNone, "")
				record(t, c, PaymentReceived, "1500", MethodUPI, "2")
			},
			want:    "has overpaid",
			urgency: "act",
		},
		{
			name: "a delivered piece with a deposit still held is not finished",
			setup: func(t *testing.T, c *Commission) {
				record(t, c, DepositReceived, "3000", MethodUPI, "1")
				c.DeliveredOn = today
			},
			want:    "still held on trust",
			urgency: "act",
		},
		{
			name: "a closed commission is done",
			setup: func(t *testing.T, c *Commission) {
				c.ClosedOn = today
			},
			want:    "Nothing outstanding",
			urgency: "done",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testCommission(t, "10000", CappedFee, "10")
			tc.setup(t, c)
			action, urgency := c.NextAction(today)
			if !strings.Contains(action, tc.want) {
				t.Errorf("next action = %q, wanted it to mention %q", action, tc.want)
			}
			if urgency != tc.urgency {
				t.Errorf("urgency = %q, want %q", urgency, tc.urgency)
			}
		})
	}
}

func TestSumKeepsCurrenciesApart(t *testing.T) {
	r := New()
	r.Currency = INR
	first, err := r.Open(Party{Name: "Lakshmi Iyer"}, Scope{Title: "Kanjivaram"}, today)
	if err != nil {
		t.Fatal(err)
	}
	first.Quote.Lines = []QuoteLine{{What: "Weaving", Quantity: 1, UnitPrice: MustParseMoney("10000")}}
	record(t, first, DepositReceived, "3000", MethodUPI, "1")

	second, err := r.Open(Party{Name: "Maria Santos"}, Scope{Title: "Narra chest"}, today)
	if err != nil {
		t.Fatal(err)
	}
	second.Currency = PHP
	second.Quote.Lines = []QuoteLine{{What: "Carving", Quantity: 1, UnitPrice: MustParseMoney("40000")}}
	record(t, second, DepositReceived, "12000", MethodGCash, "GC-1")

	totals := r.Sum(today)
	if totals.Open != 2 {
		t.Errorf("open commissions = %d, want 2", totals.Open)
	}
	if got := totals.DepositHeld; got != MustParseMoney("3000") {
		t.Errorf("deposit held = %s, want 3000: a peso deposit must not be added to a rupee one", got)
	}
	if len(r.Currencies()) != 2 {
		t.Errorf("currencies = %v, want two", r.Currencies())
	}
}

func TestBoardPutsWhatNeedsDoingFirst(t *testing.T) {
	r := New()
	steady, err := r.Open(Party{Name: "Steady"}, Scope{Title: "In progress"}, today)
	if err != nil {
		t.Fatal(err)
	}
	steady.AgreedOn = today
	steady.Quote.Lines = []QuoteLine{{What: "Work", Quantity: 1, UnitPrice: MustParseMoney("10000")}}
	record(t, steady, DepositReceived, "3333", MethodUPI, "1")
	if _, err := steady.PutMilestone(Milestone{Name: "Stage one", Share: MustParseMoney("10000")}); err != nil {
		t.Fatal(err)
	}

	draft, err := r.Open(Party{Name: "Draft"}, Scope{Title: "Not agreed"}, today)
	if err != nil {
		t.Fatal(err)
	}
	_ = draft

	rows := r.Board(today)
	if len(rows) != 2 {
		t.Fatalf("board has %d rows, want 2", len(rows))
	}
	if rows[0].Urgency != "act" {
		t.Errorf("the board should lead with what needs acting on, got %q for %s", rows[0].Urgency, rows[0].Ref)
	}
	for _, row := range rows {
		if !row.Reconciled {
			t.Errorf("%s does not reconcile", row.Ref)
		}
	}
}

func TestRegisterRoundTripsThroughJSON(t *testing.T) {
	r := New()
	c, err := r.Open(Party{Name: "Lakshmi Iyer", Contact: "+91 98xxxxxx12"}, Scope{Title: "Kanjivaram"}, today)
	if err != nil {
		t.Fatal(err)
	}
	c.Quote.Lines = []QuoteLine{{Kind: LineWork, What: "Weaving", Quantity: 1, UnitPrice: MustParseMoney("48000.55")}}
	record(t, c, DepositReceived, "16000.18", MethodUPI, "412233445566")
	record(t, c, WorkEarned, "20000", MethodNone, "")
	record(t, c, DepositApplied, "16000.18", MethodNone, "")

	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	loaded := New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		t.Fatal(err)
	}
	loaded.Normalise()

	before, after := r.Commissions[0].Balances(), loaded.Commissions[0].Balances()
	if before != after {
		t.Errorf("balances changed across a save and load:\n before %+v\n after  %+v", before, after)
	}
	if !loaded.Commissions[0].Reconcile().Balanced {
		t.Error("the loaded commission does not reconcile")
	}
	if problems := loaded.Validate(); len(problems) > 0 {
		t.Errorf("the loaded register reports problems: %v", problems)
	}
}

func TestValidateCatchesADuplicateReference(t *testing.T) {
	r := New()
	for i := 0; i < 2; i++ {
		c, err := r.Open(Party{Name: "Lakshmi Iyer"}, Scope{Title: "Kanjivaram"}, today)
		if err != nil {
			t.Fatal(err)
		}
		c.Ref = "C-001"
		c.Quote.Lines = []QuoteLine{{What: "Weaving", Quantity: 1, UnitPrice: MustParseMoney("1000")}}
	}
	problems := r.Validate()
	if len(problems["C-001"]) == 0 {
		t.Fatalf("a duplicate reference should be reported, got %v", problems)
	}
}

func TestExports(t *testing.T) {
	r := New()
	r.Maker = Party{Name: "Ramesh Handlooms", Contact: "+91 98xxxxxx00", Place: "Kanchipuram"}
	c, err := r.Open(Party{Name: "Lakshmi Iyer", Contact: "+91 98xxxxxx12"}, Scope{
		Title: "Hand-woven Kanjivaram, nine yards", Material: "Mulberry silk", Colour: "Arakku and mustard",
		Includes: []string{"Hand-woven zari border"}, Excludes: []string{"Blouse stitching"},
		MaterialsBy: "the maker", RevisionsIncluded: 2, ExtraRevisionFee: MustParseMoney("1500"),
	}, today)
	if err != nil {
		t.Fatal(err)
	}
	c.AgreedOn = today
	c.Supply = SupplyGoods
	c.Quote.Lines = []QuoteLine{
		{Kind: LineWork, What: "Weaving, 40 days", Quantity: 1, UnitPrice: MustParseMoney("48000")},
		{Kind: LineMaterial, What: "Mulberry silk", Quantity: 9, UnitPrice: MustParseMoney("1850")},
	}
	c.Quote.Tax = TaxTerms{Registered: true, Label: "GST", RateBps: 500, Number: "33ABCDE1234F1Z5"}
	if _, err := c.PutMilestone(Milestone{Name: "Design approved", Share: MustParseMoney("10000")}); err != nil {
		t.Fatal(err)
	}
	record(t, c, DepositReceived, "20000", MethodUPI, "412233445566")
	record(t, c, WorkEarned, "10000", MethodNone, "")
	record(t, c, DepositApplied, "10000", MethodNone, "")
	if _, err := c.Record(Entry{Kind: Reversal, Reverses: "e3", Note: "applied to the wrong commission"}, today); err != nil {
		t.Fatal(err)
	}

	var ledger bytes.Buffer
	if err := WriteLedgerCSV(&ledger, c); err != nil {
		t.Fatal(err)
	}
	csvText := ledger.String()
	for _, want := range []string{"deposit_held_after", "412233445566", "deposit-received", "20000.00", "e4", "e3"} {
		if !strings.Contains(csvText, want) {
			t.Errorf("the ledger CSV does not contain %q", want)
		}
	}
	if lines := strings.Count(strings.TrimSpace(csvText), "\n"); lines != 4 {
		t.Errorf("the ledger CSV has %d rows after the header, want 4", lines)
	}

	var book bytes.Buffer
	if err := WriteBookCSV(&book, r, today); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(book.String(), "Lakshmi Iyer") || !strings.Contains(book.String(), "C-001") {
		t.Errorf("the book CSV is missing the commission:\n%s", book.String())
	}

	var sheet bytes.Buffer
	if err := AgreementSheet(&sheet, r.Maker, c); err != nil {
		t.Fatal(err)
	}
	text := sheet.String()
	for _, want := range []string{
		"COMMISSION AGREEMENT — C-001",
		"Ramesh Handlooms",
		"Hand-woven Kanjivaram",
		"NOT included  Blouse stitching",
		"GST at 5 per cent",
		"33ABCDE1234F1Z5",
		"Indian Contract Act, 1872, section 74",
		"article 1229",
		"MOVES NO MONEY",
		"Notification No. 66/2017",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the agreement sheet does not contain %q", want)
		}
	}
	if strings.Contains(text, "Finish:") {
		t.Error("the sheet should leave out fields nobody filled in")
	}
}
