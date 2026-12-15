package commission

import (
	"errors"
	"strings"
	"testing"
)

// The balance arithmetic is the whole tool, so it is tested as a table of
// scripts: a sequence of entries, and the three balances the ledger must show
// once they have all been replayed.
//
// Every case also asserts that the ledger reconciles. That assertion is nearly
// free and it is the one that would catch a careless edit to the effect table:
// any change that makes an entry do the wrong thing to one balance without
// doing the matching thing to another breaks the identity, in every case at
// once.

var today = MustParseDate("2027-03-01")

type step struct {
	kind      EntryKind
	amount    string
	reverses  string
	method    Method
	reference string
	// wantErr is the fragment the refusal must mention. A step with it set is
	// expected to be refused and to leave the ledger untouched.
	wantErr string
}

type want struct {
	depositReceived string
	depositHeld     string
	earned          string
	settled         string
	payable         string
	credit          string
	cashNet         string
	makersShare     string
	live            int
	reversed        int
}

func runScript(t *testing.T, steps []step) *Ledger {
	t.Helper()
	ledger := &Ledger{}
	for i, s := range steps {
		before := len(ledger.Entries)
		draft := Entry{
			Kind:      s.kind,
			Amount:    MustParseMoney(s.amount),
			Reverses:  s.reverses,
			Method:    s.method,
			Reference: s.reference,
			On:        today,
		}
		if s.kind == Reversal {
			draft.Note = "corrected in the test"
		}
		_, err := ledger.Append(draft, INR, today)
		switch {
		case s.wantErr != "" && err == nil:
			t.Fatalf("step %d (%s %s): expected a refusal mentioning %q, got none", i+1, s.kind, s.amount, s.wantErr)
		case s.wantErr != "":
			if !strings.Contains(err.Error(), s.wantErr) {
				t.Fatalf("step %d (%s %s): refusal was %q, wanted it to mention %q", i+1, s.kind, s.amount, err, s.wantErr)
			}
			if len(ledger.Entries) != before {
				t.Fatalf("step %d: a refused entry was still appended; the ledger grew from %d to %d", i+1, before, len(ledger.Entries))
			}
		case err != nil:
			t.Fatalf("step %d (%s %s): %v", i+1, s.kind, s.amount, err)
		}
	}
	return ledger
}

func checkBalance(t *testing.T, got Balances, w want) {
	t.Helper()
	for _, c := range []struct {
		name string
		got  Money
		want string
	}{
		{"deposit received", got.DepositReceived, w.depositReceived},
		{"deposit held", got.DepositHeld, w.depositHeld},
		{"earned", got.Earned, w.earned},
		{"settled", got.Settled, w.settled},
		{"payable by buyer", got.PayableByBuyer, w.payable},
		{"credit to buyer", got.CreditToBuyer, w.credit},
		{"cash net", got.CashNet, w.cashNet},
		{"maker's share", got.MakersShare, w.makersShare},
	} {
		if c.want == "" {
			continue
		}
		if expected := MustParseMoney(c.want); c.got != expected {
			t.Errorf("%s = %s, want %s", c.name, c.got, expected)
		}
	}
	if w.live != 0 && got.Live != w.live {
		t.Errorf("live entries = %d, want %d", got.Live, w.live)
	}
	if w.reversed != 0 && got.Reversed != w.reversed {
		t.Errorf("reversed entries = %d, want %d", got.Reversed, w.reversed)
	}
}

func TestBalanceArithmetic(t *testing.T) {
	cases := []struct {
		name  string
		steps []step
		want  want
	}{
		{
			name:  "an empty ledger owes nobody anything",
			steps: nil,
			want:  want{depositHeld: "0", earned: "0", settled: "0", payable: "0", credit: "0", cashNet: "0"},
		},
		{
			name: "a deposit is held, not earned",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "412233445566"},
			},
			want: want{
				depositReceived: "3000", depositHeld: "3000", earned: "0", settled: "0",
				payable: "0", credit: "0", cashNet: "3000", makersShare: "0", live: 1,
			},
		},
		{
			name: "approving work makes it payable before any money moves",
			steps: []step{
				{kind: WorkEarned, amount: "4000"},
			},
			want: want{depositHeld: "0", earned: "4000", settled: "0", payable: "4000", cashNet: "0"},
		},
		{
			name: "a deposit applied to approved work stops being the buyer's",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: WorkEarned, amount: "4000"},
				{kind: DepositApplied, amount: "3000"},
			},
			want: want{
				depositReceived: "3000", depositHeld: "0", earned: "4000", settled: "3000",
				payable: "1000", credit: "0", cashNet: "3000", makersShare: "3000",
			},
		},
		{
			name: "the balance paid closes the payable",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: WorkEarned, amount: "4000"},
				{kind: DepositApplied, amount: "3000"},
				{kind: PaymentReceived, amount: "1000", method: MethodGCash, reference: "GC-77"},
			},
			want: want{
				depositHeld: "0", earned: "4000", settled: "4000", payable: "0", credit: "0",
				cashNet: "4000", makersShare: "4000",
			},
		},
		{
			name: "a deposit refunded in full leaves nothing anywhere",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: DepositRefunded, amount: "3000", method: MethodUPI, reference: "2"},
			},
			want: want{
				depositReceived: "3000", depositHeld: "0", earned: "0", settled: "0",
				payable: "0", credit: "0", cashNet: "0", makersShare: "0",
			},
		},
		{
			name: "a partial refund leaves the rest held",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodBank, reference: "NEFT-9"},
				{kind: DepositRefunded, amount: "1200.50", method: MethodBank, reference: "NEFT-10"},
			},
			want: want{
				depositHeld: "1799.50", earned: "0", settled: "0", payable: "0",
				cashNet: "1799.50", makersShare: "0",
			},
		},
		{
			name: "a partial forfeit earns and settles in the same breath",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: DepositForfeited, amount: "1500"},
				{kind: DepositRefunded, amount: "1500", method: MethodUPI, reference: "2"},
			},
			want: want{
				depositHeld: "0", earned: "1500", settled: "1500", payable: "0", credit: "0",
				cashNet: "1500", makersShare: "1500",
			},
		},
		{
			name: "a forfeit alongside approved work keeps the two apart",
			steps: []step{
				{kind: DepositReceived, amount: "5000", method: MethodUPI, reference: "1"},
				{kind: WorkEarned, amount: "2000"},
				{kind: DepositApplied, amount: "2000"},
				{kind: DepositForfeited, amount: "1000"},
				{kind: DepositRefunded, amount: "2000", method: MethodUPI, reference: "2"},
			},
			want: want{
				depositReceived: "5000", depositHeld: "0", earned: "3000", settled: "3000",
				payable: "0", credit: "0", cashNet: "3000", makersShare: "3000",
			},
		},
		{
			name: "an agreed scope increase raises what is owed",
			steps: []step{
				{kind: WorkEarned, amount: "4000"},
				{kind: PriceAdjusted, amount: "750"},
			},
			want: want{earned: "4750", settled: "0", payable: "4750"},
		},
		{
			name: "an agreed scope reduction lowers it",
			steps: []step{
				{kind: WorkEarned, amount: "4000"},
				{kind: PriceAdjusted, amount: "-750"},
			},
			want: want{earned: "3250", payable: "3250"},
		},
		{
			name: "an overpayment shows as a credit back to the buyer",
			steps: []step{
				{kind: WorkEarned, amount: "1000"},
				{kind: PaymentReceived, amount: "1500", method: MethodGCash, reference: "GC-1"},
			},
			want: want{
				earned: "1000", settled: "1500", payable: "0", credit: "500",
				cashNet: "1500", makersShare: "1500",
			},
		},
		{
			name: "refunding the overpayment clears the credit",
			steps: []step{
				{kind: WorkEarned, amount: "1000"},
				{kind: PaymentReceived, amount: "1500", method: MethodGCash, reference: "GC-1"},
				{kind: PaymentRefunded, amount: "500", method: MethodGCash, reference: "GC-2"},
			},
			want: want{earned: "1000", settled: "1000", payable: "0", credit: "0", cashNet: "1000"},
		},
		{
			name: "a write-off closes the payable without any cash",
			steps: []step{
				{kind: WorkEarned, amount: "1000"},
				{kind: PaymentReceived, amount: "900", method: MethodCash},
				{kind: WrittenOff, amount: "100"},
			},
			want: want{
				earned: "1000", settled: "1000", payable: "0", credit: "0",
				cashNet: "900", makersShare: "900",
			},
		},
		{
			name: "a correction takes a deposit back off the ledger without deleting it",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: Reversal, reverses: "e1"},
			},
			want: want{
				depositReceived: "0", depositHeld: "0", cashNet: "0", live: 1, reversed: 1,
			},
		},
		{
			name: "a correction to a mistyped deposit, then the right one",
			steps: []step{
				{kind: DepositReceived, amount: "30000", method: MethodUPI, reference: "1"},
				{kind: Reversal, reverses: "e1"},
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
			},
			want: want{depositReceived: "3000", depositHeld: "3000", cashNet: "3000", live: 2, reversed: 1},
		},
		{
			name: "a correction to an approval unwinds what it earned",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: WorkEarned, amount: "2000"},
				{kind: Reversal, reverses: "e2"},
			},
			want: want{depositHeld: "3000", earned: "0", settled: "0", payable: "0", credit: "0"},
		},
		{
			name: "the whole life of a commission, settled to nothing outstanding",
			steps: []step{
				{kind: DepositReceived, amount: "4000", method: MethodUPI, reference: "402211334455"},
				{kind: WorkEarned, amount: "4800"}, // milestone 1
				{kind: WorkEarned, amount: "4800"}, // milestone 2
				{kind: WorkEarned, amount: "2400"}, // milestone 3
				{kind: DepositApplied, amount: "4000"},
				{kind: PaymentReceived, amount: "8000", method: MethodBank, reference: "NEFT-311"},
			},
			want: want{
				depositReceived: "4000", depositHeld: "0", earned: "12000", settled: "12000",
				payable: "0", credit: "0", cashNet: "12000", makersShare: "12000",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ledger := runScript(t, tc.steps)
			checkBalance(t, ledger.Replay(), tc.want)
			if r := ledger.Reconcile(); !r.Balanced {
				t.Errorf("ledger does not reconcile: out by %s", r.Difference)
			}
			if problems := ledger.Validate(INR); len(problems) > 0 {
				t.Errorf("a ledger built only through Append reported problems: %v", problems)
			}
		})
	}
}

func TestOverdrawsAreRefused(t *testing.T) {
	cases := []struct {
		name  string
		steps []step
	}{
		{
			name: "a refund larger than the deposit held",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: DepositRefunded, amount: "3000.01", method: MethodUPI, reference: "2",
					wantErr: "the deposit held on trust"},
			},
		},
		{
			name: "the same deposit applied twice",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: WorkEarned, amount: "6000"},
				{kind: DepositApplied, amount: "3000"},
				{kind: DepositApplied, amount: "3000", wantErr: "the deposit held on trust"},
			},
		},
		{
			name: "a forfeit larger than the deposit held",
			steps: []step{
				{kind: DepositReceived, amount: "1000", method: MethodCash},
				{kind: DepositForfeited, amount: "1500", wantErr: "the deposit held on trust"},
			},
		},
		{
			name: "a deposit applied to work nobody has approved",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: DepositApplied, amount: "1000", wantErr: "can only be applied to work the buyer has approved"},
			},
		},
		{
			name: "a deposit applied beyond the work approved",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: WorkEarned, amount: "1000"},
				{kind: DepositApplied, amount: "1500", wantErr: "can only be applied to work the buyer has approved"},
			},
		},
		{
			name: "a refund of payments nobody made",
			steps: []step{
				{kind: PaymentRefunded, amount: "500", method: MethodUPI, reference: "9",
					wantErr: "the payments received"},
			},
		},
		{
			name: "a refund larger than the payments received",
			steps: []step{
				{kind: WorkEarned, amount: "2000"},
				{kind: PaymentReceived, amount: "500", method: MethodUPI, reference: "1"},
				{kind: PaymentRefunded, amount: "600", method: MethodUPI, reference: "2",
					wantErr: "the payments received"},
			},
		},
		{
			name: "writing off more than is owed",
			steps: []step{
				{kind: WorkEarned, amount: "1000"},
				{kind: PaymentReceived, amount: "900", method: MethodCash},
				{kind: WrittenOff, amount: "200", wantErr: "only ₹100.00 is still owed"},
			},
		},
		{
			name: "a scope reduction below what has been approved",
			steps: []step{
				{kind: WorkEarned, amount: "1000"},
				{kind: PriceAdjusted, amount: "-1500", wantErr: "the commission earned"},
			},
		},
		{
			name: "reversing a deposit that has already been spent on approved work",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: WorkEarned, amount: "3000"},
				{kind: DepositApplied, amount: "3000"},
				{kind: Reversal, reverses: "e1", wantErr: "the deposit held on trust"},
			},
		},
		{
			name: "reversing an approval whose deposit has already been applied to it",
			steps: []step{
				{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
				{kind: WorkEarned, amount: "3000"},
				{kind: DepositApplied, amount: "3000"},
				{kind: Reversal, reverses: "e2", wantErr: "can only be applied to work the buyer has approved"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ledger := runScript(t, tc.steps)
			if r := ledger.Reconcile(); !r.Balanced {
				t.Errorf("a ledger whose bad entry was refused does not reconcile: out by %s", r.Difference)
			}
		})
	}
}

func TestEntryValidation(t *testing.T) {
	cases := []struct {
		name  string
		steps []step
	}{
		{"a deposit of nothing", []step{{kind: DepositReceived, amount: "0", wantErr: "positive amount"}}},
		{"a negative deposit", []step{{kind: DepositReceived, amount: "-500", wantErr: "positive amount"}}},
		{"a scope change of nothing", []step{{kind: PriceAdjusted, amount: "0", wantErr: "not a change of scope"}}},
		{"a payment method on an entry where no money moves", []step{
			{kind: WorkEarned, amount: "100", method: MethodUPI, wantErr: "carries no payment method"},
		}},
		{"a payment reference on an entry where no money moves", []step{
			{kind: WorkEarned, amount: "100", reference: "UTR-1", wantErr: "carries no payment reference"},
		}},
		{"a correction that names nothing", []step{
			{kind: Reversal, amount: "0", wantErr: "which entry it reverses"},
		}},
		{"a correction naming an entry that is not there", []step{
			{kind: Reversal, reverses: "e9", wantErr: "no entry e9"},
		}},
		{"a correction of a correction", []step{
			{kind: DepositReceived, amount: "100", method: MethodCash},
			{kind: Reversal, reverses: "e1"},
			{kind: Reversal, reverses: "e2", wantErr: "itself a correction"},
		}},
		{"the same entry reversed twice", []step{
			{kind: DepositReceived, amount: "100", method: MethodCash},
			{kind: Reversal, reverses: "e1"},
			{kind: Reversal, reverses: "e1", wantErr: "already been reversed"},
		}},
		{"an unknown kind", []step{{kind: "deposit-stolen", amount: "100", wantErr: "not something this ledger records"}}},
		{"an unknown method", []step{
			{kind: DepositReceived, amount: "100", method: "bitcoin", wantErr: "not a payment method"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { runScript(t, tc.steps) })
	}
}

func TestCorrectionNeedsAReason(t *testing.T) {
	ledger := &Ledger{}
	if _, err := ledger.Append(Entry{Kind: DepositReceived, Amount: MustParseMoney("500"), Method: MethodCash}, INR, today); err != nil {
		t.Fatal(err)
	}
	_, err := ledger.Append(Entry{Kind: Reversal, Reverses: "e1"}, INR, today)
	if err == nil || !strings.Contains(err.Error(), "say why") {
		t.Fatalf("a correction with no note should be refused, got %v", err)
	}
}

func TestCorrectionTakesEverythingFromItsTarget(t *testing.T) {
	ledger := &Ledger{}
	if _, err := ledger.Append(Entry{
		Kind: DepositReceived, Amount: MustParseMoney("2500"), Method: MethodUPI,
		Reference: "412233445566", Milestone: "m2",
	}, INR, today); err != nil {
		t.Fatal(err)
	}
	// An amount, a method and a reference on a correction are all ignored: the
	// reversal is of the entry as it stands, not of whatever was typed here.
	saved, err := ledger.Append(Entry{
		Kind: Reversal, Reverses: "e1", Note: "entered against the wrong commission",
		Amount: MustParseMoney("99"), Method: MethodGCash, Reference: "nonsense",
	}, INR, today)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Amount != 0 || saved.Method != MethodNone || saved.Reference != "" {
		t.Errorf("a correction kept an amount, method or reference of its own: %+v", saved)
	}
	if saved.Milestone != "m2" {
		t.Errorf("a correction should carry its target's milestone, got %q", saved.Milestone)
	}
	if got := ledger.Replay().DepositHeld; got != 0 {
		t.Errorf("deposit held after the correction = %s, want 0", got)
	}
	if !ledger.IsReversed("e1") || ledger.ReversedBy("e1") != "e2" {
		t.Errorf("e1 should be marked reversed by e2")
	}
}

func TestEntriesAreNeverRewrittenOrReused(t *testing.T) {
	ledger := &Ledger{}
	for _, amount := range []string{"100", "200", "300"} {
		if _, err := ledger.Append(Entry{Kind: DepositReceived, Amount: MustParseMoney(amount), Method: MethodCash}, INR, today); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ledger.Append(Entry{Kind: Reversal, Reverses: "e2", Note: "duplicate"}, INR, today); err != nil {
		t.Fatal(err)
	}
	if got := ledger.NextID(); got != "e5" {
		t.Errorf("next id after a reversal = %q, want e5: an id is never reused", got)
	}
	// The reversed entry is still there, with its amount intact.
	e2, ok := ledger.Find("e2")
	if !ok || e2.Amount != MustParseMoney("200") {
		t.Errorf("the reversed entry was altered or removed: %+v", e2)
	}
	if n := len(ledger.Entries); n != 4 {
		t.Errorf("ledger has %d entries, want 4: nothing is ever deleted", n)
	}
}

func TestStatementBalancesAreReplayedNotAccumulated(t *testing.T) {
	ledger := runScript(t, []step{
		{kind: DepositReceived, amount: "3000", method: MethodUPI, reference: "1"},
		{kind: WorkEarned, amount: "4000"},
		{kind: DepositApplied, amount: "3000"},
		{kind: PaymentReceived, amount: "600", method: MethodCash},
	})
	rows := ledger.Statement()
	if len(rows) != 4 {
		t.Fatalf("statement has %d rows, want 4", len(rows))
	}
	for _, c := range []struct {
		row                          int
		depositHeld, earned, payable string
	}{
		{0, "3000", "0", "0"},
		{1, "3000", "4000", "4000"},
		{2, "0", "4000", "1000"},
		{3, "0", "4000", "400"},
	} {
		got := rows[c.row]
		if got.DepositHeld != MustParseMoney(c.depositHeld) {
			t.Errorf("row %d deposit held = %s, want %s", c.row+1, got.DepositHeld, c.depositHeld)
		}
		if got.Earned != MustParseMoney(c.earned) {
			t.Errorf("row %d earned = %s, want %s", c.row+1, got.Earned, c.earned)
		}
		if got.Payable != MustParseMoney(c.payable) {
			t.Errorf("row %d payable = %s, want %s", c.row+1, got.Payable, c.payable)
		}
	}
	// The last row of the statement must agree with the whole-ledger replay,
	// which is the property a stored running total would eventually break.
	final := ledger.Replay()
	if rows[len(rows)-1].DepositHeld != final.DepositHeld || rows[len(rows)-1].Earned != final.Earned {
		t.Error("the last statement row disagrees with the replayed balances")
	}
}

func TestUntraceableCashIsCounted(t *testing.T) {
	ledger := runScript(t, []step{
		{kind: DepositReceived, amount: "1000", method: MethodUPI, reference: "412233445566"},
		{kind: DepositReceived, amount: "1000", method: MethodGCash}, // no reference
		{kind: DepositReceived, amount: "1000", method: MethodCash},  // a counter payment, rightly has none
		{kind: DepositReceived, amount: "1000"},                      // no method at all
	})
	if got := ledger.Replay().Untraceable; got != 2 {
		t.Errorf("untraceable cash entries = %d, want 2 (the GCash one with no reference, and the one with no method)", got)
	}
}

func TestValidateReportsADamagedFile(t *testing.T) {
	// A file nobody could produce through Append: two entries with the same id,
	// an orphan correction and an impossible balance.
	ledger := &Ledger{Entries: []Entry{
		{ID: "e1", Kind: DepositReceived, Amount: MustParseMoney("1000")},
		{ID: "e1", Kind: DepositReceived, Amount: MustParseMoney("1000")},
		{ID: "e2", Kind: Reversal, Reverses: "e7"},
		{ID: "e3", Kind: DepositRefunded, Amount: MustParseMoney("9000")},
	}}
	problems := ledger.Validate(INR)
	if len(problems) < 3 {
		t.Fatalf("expected at least three problems, got %v", problems)
	}
	joined := strings.Join(problems, " | ")
	for _, fragment := range []string{"appears twice", "not on this ledger", "deposit held"} {
		if !strings.Contains(joined, fragment) {
			t.Errorf("problems %q do not mention %q", joined, fragment)
		}
	}
	// A replay over an orphan correction must not panic or invent an effect.
	if got := ledger.Replay().DepositReceived; got != MustParseMoney("2000") {
		t.Errorf("replay over a damaged file = %s, want 2000", got)
	}
}

func TestOverdrawErrorNamesTheAccount(t *testing.T) {
	ledger := &Ledger{}
	if _, err := ledger.Append(Entry{Kind: DepositReceived, Amount: MustParseMoney("100"), Method: MethodCash}, PHP, today); err != nil {
		t.Fatal(err)
	}
	_, err := ledger.Append(Entry{Kind: DepositRefunded, Amount: MustParseMoney("250"), Method: MethodCash}, PHP, today)
	var overdraw *OverdrawError
	if !errors.As(err, &overdraw) {
		t.Fatalf("expected an OverdrawError, got %T: %v", err, err)
	}
	if overdraw.Shortfall != MustParseMoney("150") {
		t.Errorf("shortfall = %s, want 150", overdraw.Shortfall)
	}
	if !strings.Contains(err.Error(), "₱150.00") {
		t.Errorf("the refusal should quote the shortfall in the book's own currency: %v", err)
	}
}
