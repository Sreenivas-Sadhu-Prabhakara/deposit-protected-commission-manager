package commission

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The deposit ledger.
//
// This is the part of the tool that has to be right. A deposit is somebody
// else's money held on trust while a piece of work is made, and the only thing
// that makes the arrangement safe for either side is a record neither of them
// can quietly alter.
//
// So the ledger is APPEND-ONLY. Nothing in it is ever edited and nothing is
// ever deleted. A mistake is corrected the way a bookkeeper corrects one — by
// adding a new entry that reverses the wrong one and leaving both on the
// record. The wrong entry stays visible, marked as reversed, with the entry
// that reversed it pointing back at it. A buyer who was shown a statement last
// month can hold it against this month's and see every difference accounted
// for.
//
// And every balance in this tool is DERIVED BY REPLAYING the entries from the
// beginning. Not one running total is stored anywhere. A stored total is a
// second source of truth, and the day it disagrees with the entries — because
// a write was interrupted, or a field was renamed, or somebody edited the JSON
// file — there is no way to tell which one is lying. Replaying a few hundred
// entries costs microseconds and removes the question.
//
// The same replay is how an entry is validated. A candidate entry is appended
// to a copy, the copy is replayed, and the entry is refused if any balance came
// out impossible — a deposit applied twice, a refund larger than the deposit,
// a reversal that would leave the maker having spent money they never had. The
// arithmetic that decides what an entry means and the arithmetic that decides
// whether it is allowed are therefore the same arithmetic, and cannot drift.

// EntryKind is what an entry records. Each kind has exactly one effect on the
// balances, set out in effectOf, and nowhere else.
type EntryKind string

const (
	// DepositReceived — the buyer paid a deposit. Cash comes in and is held;
	// on paper it is still the buyer's until work earns it.
	DepositReceived EntryKind = "deposit-received"
	// DepositApplied — part of the held deposit is set against work the buyer
	// has approved. No cash moves; the money the maker already had stops being
	// the buyer's.
	DepositApplied EntryKind = "deposit-applied"
	// DepositRefunded — the maker returned part of the held deposit. Cash goes
	// out.
	DepositRefunded EntryKind = "deposit-refunded"
	// DepositForfeited — the buyer cancelled and part of the deposit is kept
	// as the agreed compensation. No cash moves; the amount becomes earned and
	// is settled in the same breath, because the money is already in hand.
	DepositForfeited EntryKind = "deposit-forfeited"
	// WorkEarned — the buyer approved a milestone, so its share of the price
	// is now owed. No cash moves.
	WorkEarned EntryKind = "work-earned"
	// PriceAdjusted — an agreed change of scope, up or down. Signed. No cash
	// moves.
	PriceAdjusted EntryKind = "price-adjusted"
	// PaymentReceived — the buyer paid against the balance due, not a deposit.
	// Cash comes in and settles immediately.
	PaymentReceived EntryKind = "payment-received"
	// PaymentRefunded — the maker returned an overpayment. Cash goes out.
	PaymentRefunded EntryKind = "payment-refunded"
	// FeeCharged — an agreed fee that is not part of the quoted price: the
	// part of a cancellation fee the deposit could not cover. It is owed as
	// soon as it is charged. No cash moves.
	FeeCharged EntryKind = "fee-charged"
	// WrittenOff — the maker forgave part of the balance due. No cash moves
	// and nothing is earned; the payable simply closes.
	WrittenOff EntryKind = "written-off"
	// Reversal — this entry corrects an earlier one. It carries no amount of
	// its own: the replay applies the exact opposite of whatever the entry it
	// names did.
	Reversal EntryKind = "reversal"
)

// AllKinds is every kind an entry may carry, in the order the interface offers
// them.
func AllKinds() []EntryKind {
	return []EntryKind{
		DepositReceived, DepositApplied, DepositRefunded, DepositForfeited,
		WorkEarned, PriceAdjusted, FeeCharged, PaymentReceived, PaymentRefunded, WrittenOff, Reversal,
	}
}

// Label is the kind in words, for a statement a buyer reads.
func (k EntryKind) Label() string {
	switch k {
	case DepositReceived:
		return "Deposit received"
	case DepositApplied:
		return "Deposit applied to approved work"
	case DepositRefunded:
		return "Deposit refunded"
	case DepositForfeited:
		return "Deposit forfeited as agreed compensation"
	case WorkEarned:
		return "Approved work earned"
	case PriceAdjusted:
		return "Agreed change of scope"
	case FeeCharged:
		return "Agreed fee charged"
	case PaymentReceived:
		return "Payment received"
	case PaymentRefunded:
		return "Overpayment refunded"
	case WrittenOff:
		return "Balance written off by the maker"
	case Reversal:
		return "Correction reversing an earlier entry"
	default:
		return string(k)
	}
}

// MovesCash reports whether the kind means money actually changed hands, as
// against a bookkeeping move between balances. Only these four kinds should
// ever carry a payment reference.
func (k EntryKind) MovesCash() bool {
	switch k {
	case DepositReceived, DepositRefunded, PaymentReceived, PaymentRefunded:
		return true
	default:
		return false
	}
}

// Signed reports whether the kind takes a signed amount. Only a scope change
// does: everything else is a positive amount whose direction is the kind.
func (k EntryKind) Signed() bool { return k == PriceAdjusted }

// ParseKind reads a kind from a request and refuses anything else, so a typo
// cannot land an entry the replay does not understand.
func ParseKind(raw string) (EntryKind, error) {
	candidate := EntryKind(strings.ToLower(strings.TrimSpace(raw)))
	for _, k := range AllKinds() {
		if k == candidate {
			return k, nil
		}
	}
	return "", fmt.Errorf("%q is not something this ledger records", raw)
}

// Method is how the money moved. The tool records the method and the reference
// and does nothing else with them: it never contacts UPI, GCash, a bank or
// anyone else, and it cannot confirm that a payment arrived. The reference is
// there so the entry can be matched against a statement by a human.
type Method string

const (
	MethodNone     Method = ""
	MethodUPI      Method = "upi"
	MethodGCash    Method = "gcash"
	MethodBank     Method = "bank"
	MethodCash     Method = "cash"
	MethodCheque   Method = "cheque"
	MethodCard     Method = "card"
	MethodOther    Method = "other"
	MethodInternal Method = "none"
)

// AllMethods is every method the interface offers.
func AllMethods() []Method {
	return []Method{MethodUPI, MethodGCash, MethodBank, MethodCash, MethodCheque, MethodCard, MethodOther}
}

// Label is the method in words.
func (m Method) Label() string {
	switch m {
	case MethodUPI:
		return "UPI"
	case MethodGCash:
		return "GCash"
	case MethodBank:
		return "Bank transfer"
	case MethodCash:
		return "Cash"
	case MethodCheque:
		return "Cheque"
	case MethodCard:
		return "Card"
	case MethodOther:
		return "Other"
	case MethodInternal, MethodNone:
		return "No money moved"
	default:
		return string(m)
	}
}

// ParseMethod reads a method, treating an empty one as none.
func ParseMethod(raw string) (Method, error) {
	candidate := Method(strings.ToLower(strings.TrimSpace(raw)))
	if candidate == MethodNone || candidate == MethodInternal {
		return MethodNone, nil
	}
	for _, m := range AllMethods() {
		if m == candidate {
			return m, nil
		}
	}
	return "", fmt.Errorf("%q is not a payment method this tool knows", raw)
}

// Traceable reports whether a reference should be expected for this method. A
// cash payment across a counter has no reference and never will; a UPI or
// GCash transfer always has one, and an entry without it is an entry nobody
// can match against a statement later.
func (m Method) Traceable() bool {
	switch m {
	case MethodUPI, MethodGCash, MethodBank, MethodCard, MethodCheque:
		return true
	default:
		return false
	}
}

// Entry is one line of the ledger. Once appended it is never modified: the
// only fields the tool ever writes afterwards are set by the replay into a
// derived view, never back into the stored entry.
type Entry struct {
	ID   string    `json:"id"`
	Seq  int       `json:"seq"`
	Kind EntryKind `json:"kind"`
	// On is the day the money moved or the approval was given, as written on
	// the receipt. RecordedOn is the day it was typed in. They differ whenever
	// a maker catches up with a week's paperwork on a Sunday, and a ledger
	// that keeps only one of them cannot answer either question.
	On         Date   `json:"on"`
	RecordedOn Date   `json:"recordedOn"`
	Amount     Money  `json:"amount"`
	Method     Method `json:"method"`
	Reference  string `json:"reference"`
	// Milestone is the milestone this entry came from, for a work-earned entry
	// raised by an approval.
	Milestone string `json:"milestone"`
	Note      string `json:"note"`
	// Reverses is the id of the entry a correction reverses. Empty on every
	// other kind.
	Reverses string `json:"reverses"`
	By       string `json:"by"`
}

// effect is what one entry does to each balance. Every arrow in this tool goes
// through this struct, which is why a reversal can be the exact negation of
// anything without knowing what it reverses.
type effect struct {
	depositIn        Money
	depositApplied   Money
	depositRefunded  Money
	depositForfeited Money
	earned           Money
	paymentIn        Money
	paymentRefunded  Money
	writtenOff       Money
}

func (e effect) negate() effect {
	return effect{
		depositIn:        -e.depositIn,
		depositApplied:   -e.depositApplied,
		depositRefunded:  -e.depositRefunded,
		depositForfeited: -e.depositForfeited,
		earned:           -e.earned,
		paymentIn:        -e.paymentIn,
		paymentRefunded:  -e.paymentRefunded,
		writtenOff:       -e.writtenOff,
	}
}

// effectOf is the single table that says what each kind means. Nothing else in
// this package decides what an entry does to a balance.
//
// A forfeit is the one kind with two effects, and it is right that it has
// them: the agreed compensation becomes earned, and it is settled in the same
// instant because the cash is already in the maker's hands. Its net effect on
// what the buyer still owes is therefore nought, which is the whole point.
func effectOf(kind EntryKind, amount Money) effect {
	switch kind {
	case DepositReceived:
		return effect{depositIn: amount}
	case DepositApplied:
		return effect{depositApplied: amount}
	case DepositRefunded:
		return effect{depositRefunded: amount}
	case DepositForfeited:
		return effect{depositForfeited: amount, earned: amount}
	case WorkEarned:
		return effect{earned: amount}
	case PriceAdjusted:
		return effect{earned: amount}
	case FeeCharged:
		return effect{earned: amount}
	case PaymentReceived:
		return effect{paymentIn: amount}
	case PaymentRefunded:
		return effect{paymentRefunded: amount}
	case WrittenOff:
		return effect{writtenOff: amount}
	default:
		return effect{}
	}
}

// Balances is every figure this tool shows, all of them produced by one pass
// over the entries. Nothing here is stored: it is recomputed every time it is
// asked for, from the entries and from nothing else.
//
// Three balances are kept apart on purpose, because they answer three
// different questions and a tool that merges them cannot be reconciled:
//
//   - the DEPOSIT balance — how much of the buyer's money is still being held
//     on trust;
//   - the COMMISSION balance — how much of the work has been approved and is
//     therefore earned;
//   - the PAYABLE balance — what is still owed, by whom, after the deposit and
//     the payments are set against the earned work.
type Balances struct {
	Entries  int `json:"entries"`
	Live     int `json:"live"`
	Reversed int `json:"reversed"`

	// The deposit balance.
	DepositReceived  Money `json:"depositReceived"`
	DepositApplied   Money `json:"depositApplied"`
	DepositRefunded  Money `json:"depositRefunded"`
	DepositForfeited Money `json:"depositForfeited"`
	DepositHeld      Money `json:"depositHeld"`

	// The commission balance.
	WorkApproved   Money `json:"workApproved"`
	ScopeAdjusted  Money `json:"scopeAdjusted"`
	ForfeitsEarned Money `json:"forfeitsEarned"`
	FeesCharged    Money `json:"feesCharged"`
	Earned         Money `json:"earned"`

	// The payable balance.
	PaymentsReceived Money `json:"paymentsReceived"`
	PaymentsRefunded Money `json:"paymentsRefunded"`
	PaymentsNet      Money `json:"paymentsNet"`
	WrittenOff       Money `json:"writtenOff"`
	Settled          Money `json:"settled"`
	PayableByBuyer   Money `json:"payableByBuyer"`
	CreditToBuyer    Money `json:"creditToBuyer"`

	// Cash, which ties the three together.
	CashReceived Money `json:"cashReceived"`
	CashRefunded Money `json:"cashRefunded"`
	CashNet      Money `json:"cashNet"`
	MakersShare  Money `json:"makersShare"`

	// Traceability: cash-bearing entries with no reference against them.
	Untraceable int `json:"untraceable"`
}

// Replay walks the entries from the first and derives every balance. It is the
// only place a balance is ever produced.
func (l *Ledger) Replay() Balances {
	var b Balances
	byID := l.index()
	reversed := l.reversedSet()

	// A reversal's effect comes from the entry it names, so the work-approved
	// and scope-adjusted split has to be tracked by the original kind rather
	// than by the reversing entry's own kind.
	for i := range l.Entries {
		entry := l.Entries[i]
		b.Entries++
		if reversed[entry.ID] {
			b.Reversed++
		} else {
			b.Live++
		}
		// A cash movement nobody can match to a statement later: either no
		// method was recorded at all, or the method is one that always carries a
		// reference and none was given. Cash across a counter is neither.
		if entry.Kind.MovesCash() && !reversed[entry.ID] &&
			(entry.Method == MethodNone || (entry.Method.Traceable() && strings.TrimSpace(entry.Reference) == "")) {
			b.Untraceable++
		}

		kind, amount := entry.Kind, entry.Amount
		sign := Money(1)
		if entry.Kind == Reversal {
			target, ok := byID[entry.Reverses]
			if !ok {
				// An orphan reversal cannot happen through Append, which
				// refuses one. A hand-edited file can still carry one, and the
				// honest answer is to ignore it rather than to guess: Validate
				// reports it so the owner sees it.
				continue
			}
			kind, amount, sign = target.Kind, target.Amount, -1
		}

		e := effectOf(kind, amount)
		if sign < 0 {
			e = e.negate()
		}

		b.DepositReceived += e.depositIn
		b.DepositApplied += e.depositApplied
		b.DepositRefunded += e.depositRefunded
		b.DepositForfeited += e.depositForfeited
		b.PaymentsReceived += e.paymentIn
		b.PaymentsRefunded += e.paymentRefunded
		b.WrittenOff += e.writtenOff

		// The earned total is split by where it came from so the commission
		// balance can be read line by line.
		switch kind {
		case WorkEarned:
			b.WorkApproved += e.earned
		case PriceAdjusted:
			b.ScopeAdjusted += e.earned
		case FeeCharged:
			b.FeesCharged += e.earned
		case DepositForfeited:
			b.ForfeitsEarned += e.earned
		}
	}

	b.DepositHeld = b.DepositReceived - b.DepositApplied - b.DepositRefunded - b.DepositForfeited
	b.Earned = b.WorkApproved + b.ScopeAdjusted + b.ForfeitsEarned + b.FeesCharged
	b.PaymentsNet = b.PaymentsReceived - b.PaymentsRefunded
	b.Settled = b.DepositApplied + b.DepositForfeited + b.PaymentsNet + b.WrittenOff
	b.PayableByBuyer = AtLeastZero(b.Earned - b.Settled)
	b.CreditToBuyer = AtLeastZero(b.Settled - b.Earned)

	b.CashReceived = b.DepositReceived + b.PaymentsReceived
	b.CashRefunded = b.DepositRefunded + b.PaymentsRefunded
	b.CashNet = b.CashReceived - b.CashRefunded
	b.MakersShare = b.DepositApplied + b.DepositForfeited + b.PaymentsNet
	return b
}

// ReconLine is one balance set out as its own components and a total, so each
// of the three can be checked on its own against a bank statement or an
// agreement.
type ReconLine struct {
	Name       string      `json:"name"`
	Question   string      `json:"question"`
	Components []ReconPart `json:"components"`
	Total      Money       `json:"total"`
	TotalLabel string      `json:"totalLabel"`
}

// ReconPart is one signed component of a balance.
type ReconPart struct {
	Label  string `json:"label"`
	Amount Money  `json:"amount"`
	Sign   int    `json:"sign"`
}

// Reconciliation is the three balances set out component by component, plus the
// identity that ties them to the cash.
type Reconciliation struct {
	Lines      []ReconLine `json:"lines"`
	Balanced   bool        `json:"balanced"`
	Difference Money       `json:"difference"`
	Identity   string      `json:"identity"`
}

// Reconcile sets out each balance as its parts and checks the one identity
// that must hold if the replay is correct:
//
//	cash in hand = deposit still held + the maker's own share
//
// It holds by construction, which is exactly why it is worth asserting: it is
// a cheap, total check that the effect table and the replay still agree, and
// it fails loudly if either is ever edited carelessly.
func (l *Ledger) Reconcile() Reconciliation {
	b := l.Replay()
	r := Reconciliation{
		Identity: "cash received − cash refunded = deposit still held + the maker's own share",
		Lines: []ReconLine{
			{
				Name:     "Deposit held on trust",
				Question: "How much of the buyer's money is still being held, and not yet earned?",
				Components: []ReconPart{
					{Label: "Deposits received", Amount: b.DepositReceived, Sign: 1},
					{Label: "Applied to approved work", Amount: b.DepositApplied, Sign: -1},
					{Label: "Refunded to the buyer", Amount: b.DepositRefunded, Sign: -1},
					{Label: "Forfeited as agreed compensation", Amount: b.DepositForfeited, Sign: -1},
				},
				Total:      b.DepositHeld,
				TotalLabel: "Still held on trust",
			},
			{
				Name:     "Commission earned",
				Question: "How much of this commission has been approved and is therefore earned?",
				Components: []ReconPart{
					{Label: "Approved milestones", Amount: b.WorkApproved, Sign: 1},
					{Label: "Agreed changes of scope", Amount: b.ScopeAdjusted, Sign: 1},
					{Label: "Agreed fees charged", Amount: b.FeesCharged, Sign: 1},
					{Label: "Forfeited deposit kept as compensation", Amount: b.ForfeitsEarned, Sign: 1},
				},
				Total:      b.Earned,
				TotalLabel: "Earned to date",
			},
			{
				Name:     "Still payable",
				Question: "After the deposit and the payments, what is still owed, and by whom?",
				Components: []ReconPart{
					{Label: "Earned to date", Amount: b.Earned, Sign: 1},
					{Label: "Settled from the deposit", Amount: b.DepositApplied + b.DepositForfeited, Sign: -1},
					{Label: "Settled by payment", Amount: b.PaymentsNet, Sign: -1},
					{Label: "Written off by the maker", Amount: b.WrittenOff, Sign: -1},
				},
				Total:      b.Earned - b.Settled,
				TotalLabel: "Payable by the buyer (negative is a credit back to them)",
			},
			{
				Name:     "Cash in hand",
				Question: "Does the money actually received match what the three balances say it should be?",
				Components: []ReconPart{
					{Label: "Cash received", Amount: b.CashReceived, Sign: 1},
					{Label: "Cash refunded", Amount: b.CashRefunded, Sign: -1},
					{Label: "Less deposit still held on trust", Amount: b.DepositHeld, Sign: -1},
					{Label: "Less the maker's own share", Amount: b.MakersShare, Sign: -1},
				},
				Total:      b.CashNet - b.DepositHeld - b.MakersShare,
				TotalLabel: "Difference, which must be nought",
			},
		},
	}
	r.Difference = b.CashNet - b.DepositHeld - b.MakersShare
	r.Balanced = r.Difference == 0
	return r
}

// Ledger is the append-only record for one commission.
type Ledger struct {
	Entries []Entry `json:"entries"`
}

func (l *Ledger) index() map[string]Entry {
	byID := make(map[string]Entry, len(l.Entries))
	for _, e := range l.Entries {
		byID[e.ID] = e
	}
	return byID
}

func (l *Ledger) reversedSet() map[string]bool {
	out := make(map[string]bool, len(l.Entries))
	for _, e := range l.Entries {
		if e.Kind == Reversal && e.Reverses != "" {
			out[e.Reverses] = true
			out[e.ID] = false
		}
	}
	return out
}

// Find returns the entry with an id.
func (l *Ledger) Find(id string) (Entry, bool) {
	for _, e := range l.Entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// IsReversed reports whether an entry has already been corrected.
func (l *Ledger) IsReversed(id string) bool {
	for _, e := range l.Entries {
		if e.Kind == Reversal && e.Reverses == id {
			return true
		}
	}
	return false
}

// ReversedBy names the correction that reversed an entry, for the statement.
func (l *Ledger) ReversedBy(id string) string {
	for _, e := range l.Entries {
		if e.Kind == Reversal && e.Reverses == id {
			return e.ID
		}
	}
	return ""
}

// NextID is the next entry id: e1, e2, e3. Ids are never reused, not even
// after a reversal, because a statement already handed to a buyer refers to
// them.
func (l *Ledger) NextID() string {
	highest := 0
	for _, e := range l.Entries {
		if n, err := strconv.Atoi(strings.TrimPrefix(e.ID, "e")); err == nil && n > highest {
			highest = n
		}
	}
	return "e" + strconv.Itoa(highest+1)
}

// OverdrawError says which balance an entry would have driven impossible and
// by how much. It is returned instead of a bare refusal because "that would
// take the deposit held to −₹500" tells the maker what to do and "invalid
// entry" does not.
type OverdrawError struct {
	Account   string
	Shortfall Money
	Currency  Currency
}

func (e *OverdrawError) Error() string {
	return fmt.Sprintf("that entry would take %s to %s, which cannot happen: it is %s more than there is",
		e.Account, (-e.Shortfall).Format(e.Currency), e.Shortfall.Format(e.Currency))
}

// Append validates a draft entry and adds it to the end of the ledger.
//
// Validation is done by replay: the candidate is appended to a copy, the copy
// is replayed, and the entry is accepted only if every balance came out
// possible. The arithmetic that says what an entry means is therefore the same
// arithmetic that says whether it is allowed, and the two cannot drift apart.
//
// A refused entry changes nothing: the ledger is not touched until the copy
// has passed.
func (l *Ledger) Append(draft Entry, currency Currency, today Date) (Entry, error) {
	entry, err := l.prepare(draft, today)
	if err != nil {
		return Entry{}, err
	}

	candidate := Ledger{Entries: make([]Entry, len(l.Entries), len(l.Entries)+1)}
	copy(candidate.Entries, l.Entries)
	candidate.Entries = append(candidate.Entries, entry)

	if err := checkBalances(candidate.Replay(), currency); err != nil {
		return Entry{}, err
	}

	l.Entries = append(l.Entries, entry)
	return entry, nil
}

// prepare fills in the fields the ledger owns and checks everything that can
// be checked without the balances.
func (l *Ledger) prepare(draft Entry, today Date) (Entry, error) {
	kind, err := ParseKind(string(draft.Kind))
	if err != nil {
		return Entry{}, err
	}
	method, err := ParseMethod(string(draft.Method))
	if err != nil {
		return Entry{}, err
	}

	entry := Entry{
		ID:         l.NextID(),
		Seq:        len(l.Entries) + 1,
		Kind:       kind,
		On:         draft.On,
		RecordedOn: today,
		Amount:     draft.Amount,
		Method:     method,
		Reference:  strings.TrimSpace(draft.Reference),
		Milestone:  strings.TrimSpace(draft.Milestone),
		Note:       strings.TrimSpace(draft.Note),
		Reverses:   strings.TrimSpace(draft.Reverses),
		By:         strings.TrimSpace(draft.By),
	}
	if entry.On.Zero() {
		entry.On = today
	}

	if kind == Reversal {
		if entry.Reverses == "" {
			return Entry{}, fmt.Errorf("a correction has to say which entry it reverses")
		}
		target, ok := l.Find(entry.Reverses)
		if !ok {
			return Entry{}, fmt.Errorf("there is no entry %s on this ledger to reverse", entry.Reverses)
		}
		if target.Kind == Reversal {
			return Entry{}, fmt.Errorf("%s is itself a correction; reverse the entry it corrected, or add a fresh entry", entry.Reverses)
		}
		if l.IsReversed(entry.Reverses) {
			return Entry{}, fmt.Errorf("%s has already been reversed by %s; it cannot be reversed twice", entry.Reverses, l.ReversedBy(entry.Reverses))
		}
		// A correction carries no amount, method or reference of its own: it
		// takes all of that from the entry it reverses, so the two cannot
		// disagree about what is being undone.
		entry.Amount = 0
		entry.Method = MethodNone
		entry.Reference = ""
		entry.Milestone = target.Milestone
		if entry.Note == "" {
			return Entry{}, fmt.Errorf("say why %s is being corrected: the note is what a buyer reads next to it", entry.Reverses)
		}
		return entry, nil
	}

	if entry.Reverses != "" {
		return Entry{}, fmt.Errorf("only a correction reverses an entry")
	}
	if err := CheckAmount(entry.Amount); err != nil {
		return Entry{}, err
	}
	if kind.Signed() {
		if entry.Amount == 0 {
			return Entry{}, fmt.Errorf("a change of scope that changes the price by nothing is not a change of scope")
		}
	} else if entry.Amount <= 0 {
		return Entry{}, fmt.Errorf("%s has to be a positive amount", kind.Label())
	}
	if !kind.MovesCash() && entry.Method != MethodNone {
		return Entry{}, fmt.Errorf("no money moves on a %q entry, so it carries no payment method", kind)
	}
	if !kind.MovesCash() && entry.Reference != "" {
		return Entry{}, fmt.Errorf("no money moves on a %q entry, so it carries no payment reference", kind)
	}
	return entry, nil
}

// checkBalances is the invariant every replayed ledger must satisfy. Each
// clause names the balance an entry would have driven impossible, so the
// refusal is readable.
func checkBalances(b Balances, currency Currency) error {
	switch {
	case b.DepositHeld < 0:
		return &OverdrawError{Account: "the deposit held on trust", Shortfall: -b.DepositHeld, Currency: currency}
	case b.PaymentsNet < 0:
		return &OverdrawError{Account: "the payments received", Shortfall: -b.PaymentsNet, Currency: currency}
	case b.Earned < 0:
		return &OverdrawError{Account: "the commission earned", Shortfall: -b.Earned, Currency: currency}
	case b.DepositReceived < 0:
		return &OverdrawError{Account: "the deposits received", Shortfall: -b.DepositReceived, Currency: currency}
	case b.DepositApplied < 0:
		return &OverdrawError{Account: "the deposit applied", Shortfall: -b.DepositApplied, Currency: currency}
	case b.DepositRefunded < 0:
		return &OverdrawError{Account: "the deposit refunded", Shortfall: -b.DepositRefunded, Currency: currency}
	case b.DepositForfeited < 0:
		return &OverdrawError{Account: "the deposit forfeited", Shortfall: -b.DepositForfeited, Currency: currency}
	case b.PaymentsReceived < 0:
		return &OverdrawError{Account: "the payments received", Shortfall: -b.PaymentsReceived, Currency: currency}
	case b.PaymentsRefunded < 0:
		return &OverdrawError{Account: "the refunds made", Shortfall: -b.PaymentsRefunded, Currency: currency}
	case b.WrittenOff < 0:
		return &OverdrawError{Account: "the amount written off", Shortfall: -b.WrittenOff, Currency: currency}
	case b.WorkApproved < 0:
		return &OverdrawError{Account: "the approved work", Shortfall: -b.WorkApproved, Currency: currency}

	// A deposit may only be set against work the buyer has actually approved.
	// Applying it earlier moves the buyer's money into the maker's pocket for
	// work nobody has signed off, and makes the sheet read as though the maker
	// owed a credit back. Record the approval first.
	case b.DepositApplied+b.DepositForfeited > b.Earned:
		return fmt.Errorf("that would set %s of the deposit against %s of approved work. A deposit can only be applied to work the buyer has approved — record the milestone approval, or the agreed cancellation compensation, first",
			(b.DepositApplied + b.DepositForfeited).Format(currency), b.Earned.Format(currency))

	// A write-off closes a balance that is genuinely owed. It can never create
	// one: writing off more than is outstanding after the cash is counted
	// would show the maker owing the buyer money they were never paid.
	case b.WrittenOff > AtLeastZero(b.Earned-b.DepositApplied-b.DepositForfeited-b.PaymentsNet):
		return fmt.Errorf("that would write off %s when only %s is still owed after the deposit and the payments are counted",
			b.WrittenOff.Format(currency),
			AtLeastZero(b.Earned-b.DepositApplied-b.DepositForfeited-b.PaymentsNet).Format(currency))
	}
	if b.CashNet-b.DepositHeld-b.MakersShare != 0 {
		return fmt.Errorf("the ledger would not reconcile: cash in hand is %s but the balances account for %s. This is a bug in the tool, not in your entry — please report it",
			b.CashNet.Format(currency), (b.DepositHeld + b.MakersShare).Format(currency))
	}
	return nil
}

// Validate checks a ledger loaded from disk for the damage a hand-edited file
// can carry: an orphan correction, a duplicate id, an entry out of order, a
// double reversal, a balance that cannot be. It returns a list of problems
// rather than one error, because a file with three faults should report three.
//
// It never repairs anything. Rewriting somebody's ledger to make it add up is
// precisely the thing an append-only record exists to prevent.
func (l *Ledger) Validate(currency Currency) []string {
	var problems []string
	seen := map[string]int{}
	reversedBy := map[string][]string{}

	for i, e := range l.Entries {
		if e.ID == "" {
			problems = append(problems, fmt.Sprintf("entry %d has no id", i+1))
			continue
		}
		if first, dup := seen[e.ID]; dup {
			problems = append(problems, fmt.Sprintf("entry %s appears twice, at positions %d and %d", e.ID, first+1, i+1))
		}
		seen[e.ID] = i

		if _, err := ParseKind(string(e.Kind)); err != nil {
			problems = append(problems, fmt.Sprintf("entry %s: %v", e.ID, err))
		}
		if err := CheckAmount(e.Amount); err != nil {
			problems = append(problems, fmt.Sprintf("entry %s: %v", e.ID, err))
		}
		if e.Kind == Reversal {
			if e.Reverses == "" {
				problems = append(problems, fmt.Sprintf("entry %s is a correction that names no entry", e.ID))
			} else if _, ok := l.Find(e.Reverses); !ok {
				problems = append(problems, fmt.Sprintf("entry %s corrects %s, which is not on this ledger", e.ID, e.Reverses))
			} else {
				reversedBy[e.Reverses] = append(reversedBy[e.Reverses], e.ID)
			}
		}
	}
	for id, by := range reversedBy {
		if len(by) > 1 {
			sort.Strings(by)
			problems = append(problems, fmt.Sprintf("entry %s has been reversed more than once, by %s", id, strings.Join(by, " and ")))
		}
	}
	if err := checkBalances(l.Replay(), currency); err != nil {
		problems = append(problems, err.Error())
	}
	return problems
}

// Renumber fixes the Seq field after a load, which is the only field the tool
// ever rewrites on a stored entry. It is a display position, not a fact about
// the money: the id and the order of the slice are what the record rests on.
func (l *Ledger) Renumber() {
	for i := range l.Entries {
		l.Entries[i].Seq = i + 1
	}
}

// StatementRow is one line of the statement a buyer is given: the entry, what
// it meant in words, and the three balances as they stood after it.
type StatementRow struct {
	Entry       Entry  `json:"entry"`
	What        string `json:"what"`
	Reversed    bool   `json:"reversed"`
	ReversedBy  string `json:"reversedBy"`
	DepositHeld Money  `json:"depositHeld"`
	Earned      Money  `json:"earned"`
	Payable     Money  `json:"payable"`
}

// Statement replays the ledger one entry at a time and records the balances
// after each, which is the only honest way to show a running total: it is
// recomputed, not accumulated, so a row in the middle of the sheet cannot be
// out of step with the one at the bottom.
func (l *Ledger) Statement() []StatementRow {
	rows := make([]StatementRow, 0, len(l.Entries))
	for i := range l.Entries {
		prefix := Ledger{Entries: l.Entries[:i+1]}
		b := prefix.Replay()
		entry := l.Entries[i]
		rows = append(rows, StatementRow{
			Entry:       entry,
			What:        describe(l, entry),
			Reversed:    l.IsReversed(entry.ID),
			ReversedBy:  l.ReversedBy(entry.ID),
			DepositHeld: b.DepositHeld,
			Earned:      b.Earned,
			Payable:     b.Earned - b.Settled,
		})
	}
	return rows
}

func describe(l *Ledger, e Entry) string {
	if e.Kind != Reversal {
		return e.Kind.Label()
	}
	if target, ok := l.Find(e.Reverses); ok {
		return fmt.Sprintf("Correction: reverses %s (%s)", e.Reverses, strings.ToLower(target.Kind.Label()))
	}
	return fmt.Sprintf("Correction: reverses %s, which is missing from this ledger", e.Reverses)
}
