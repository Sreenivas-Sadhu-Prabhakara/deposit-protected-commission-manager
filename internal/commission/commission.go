package commission

import (
	"fmt"
	"strconv"
	"strings"
)

// A commission: one bespoke piece, one buyer, one agreement, one ledger.

// Party is a name and a way of reaching somebody. The tool holds the least it
// can: a commission book is a list of somebody's customers, and the smaller
// that list is the less there is to lose.
type Party struct {
	Name    string `json:"name"`
	Contact string `json:"contact"`
	Place   string `json:"place"`
	Note    string `json:"note"`
}

// MilestoneState is where a milestone has got to.
type MilestoneState string

const (
	Planned   MilestoneState = "planned"
	Submitted MilestoneState = "submitted"
	Rejected  MilestoneState = "rejected"
	Approved  MilestoneState = "approved"
)

// Label is the state in words.
func (s MilestoneState) Label() string {
	switch s {
	case Planned:
		return "Not yet submitted"
	case Submitted:
		return "Submitted, waiting for the buyer"
	case Rejected:
		return "Changes asked for"
	case Approved:
		return "Approved by the buyer"
	default:
		return string(s)
	}
}

// Milestone is one stage of the work the buyer signs off before the next one
// starts, and the share of the price that signing it off earns.
//
// The photograph is the point of a milestone and the tool never holds one.
// PhotoRef is a reference — a file path on the maker's own machine, a folder
// name, a sentence — and nothing else. No image is uploaded, copied, resized
// or sent anywhere, because a tool that holds the only copy of the photographs
// a commission rests on is a tool that can lose them.
type Milestone struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	What  string `json:"what"`
	Share Money  `json:"share"`
	DueOn Date   `json:"dueOn"`

	PhotoRef    string `json:"photoRef"`
	SubmittedOn Date   `json:"submittedOn"`

	ApprovedOn Date   `json:"approvedOn"`
	ApprovedBy string `json:"approvedBy"`
	// EntryID is the work-earned entry the approval raised on the ledger. It
	// is how an approval and the money it earned stay tied together, and how a
	// reopening knows what to reverse.
	EntryID string `json:"entryId"`

	RejectedOn    Date   `json:"rejectedOn"`
	RejectionNote string `json:"rejectionNote"`

	Note string `json:"note"`
}

// State is where the milestone has got to, derived from its dates rather than
// stored, so the two cannot disagree.
func (m Milestone) State() MilestoneState {
	switch {
	case !m.ApprovedOn.Zero():
		return Approved
	case !m.RejectedOn.Zero():
		return Rejected
	case !m.SubmittedOn.Zero():
		return Submitted
	default:
		return Planned
	}
}

// Validate checks one milestone.
func (m Milestone) Validate() error {
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("a milestone needs a name the buyer will recognise")
	}
	if m.Share < 0 {
		return fmt.Errorf("%q has a negative share of the price", m.Name)
	}
	if err := CheckAmount(m.Share); err != nil {
		return fmt.Errorf("%q: %w", m.Name, err)
	}
	return nil
}

// Commission is the whole record for one piece: who, what, for how much, on
// what terms, how far along, and every movement of money.
type Commission struct {
	Ref      string   `json:"ref"`
	Buyer    Party    `json:"buyer"`
	Currency Currency `json:"currency"`
	// Supply is whether the piece is a supply of goods or of services. It is
	// the one question that changes how a deposit is treated for Indian GST,
	// and the tool asks it rather than guessing from the title.
	Supply SupplyKind `json:"supply"`

	OpenedOn  Date `json:"openedOn"`
	AgreedOn  Date `json:"agreedOn"`
	StartedOn Date `json:"startedOn"`

	Scope   Scope        `json:"scope"`
	Quote   Quote        `json:"quote"`
	Deposit DepositTerms `json:"deposit"`

	Milestones []Milestone `json:"milestones"`
	Ledger     Ledger      `json:"ledger"`

	DeliveredOn  Date   `json:"deliveredOn"`
	CancelledOn  Date   `json:"cancelledOn"`
	CancelledBy  string `json:"cancelledBy"`
	CancelReason string `json:"cancelReason"`
	ClosedOn     Date   `json:"closedOn"`

	Notes string `json:"notes"`
}

// Stage is the one-word answer to "where is this?", derived from the dates and
// the ledger. It is never stored, so it cannot be stale.
type Stage string

const (
	StageDraft     Stage = "draft"
	StageAgreed    Stage = "agreed"
	StageAwaiting  Stage = "awaiting-deposit"
	StageInHand    Stage = "in-progress"
	StageDelivered Stage = "delivered"
	StageSettled   Stage = "settled"
	StageCancelled Stage = "cancelled"
)

// Label is the stage in words.
func (s Stage) Label() string {
	switch s {
	case StageDraft:
		return "Draft — not yet agreed"
	case StageAgreed:
		return "Agreed"
	case StageAwaiting:
		return "Agreed, waiting for the deposit"
	case StageInHand:
		return "In progress"
	case StageDelivered:
		return "Delivered"
	case StageSettled:
		return "Settled and closed"
	case StageCancelled:
		return "Cancelled"
	default:
		return string(s)
	}
}

// Stage works out where the commission has got to.
func (c *Commission) Stage() Stage {
	b := c.Ledger.Replay()
	switch {
	case !c.CancelledOn.Zero():
		return StageCancelled
	case !c.ClosedOn.Zero():
		return StageSettled
	case !c.DeliveredOn.Zero():
		return StageDelivered
	case c.AgreedOn.Zero():
		return StageDraft
	case c.DepositDue() > 0 && b.DepositReceived == 0:
		return StageAwaiting
	case b.CashReceived > 0 || c.ApprovedCount() > 0:
		return StageInHand
	default:
		return StageAgreed
	}
}

// Balances replays the ledger.
func (c *Commission) Balances() Balances { return c.Ledger.Replay() }

// Reconcile sets the three balances out component by component.
func (c *Commission) Reconcile() Reconciliation { return c.Ledger.Reconcile() }

// Total is the agreed price as it stands: the quote, including whatever tax
// the maker charges, plus every agreed change of scope recorded on the ledger.
//
// The two halves are kept in the two places they belong. The quote is the
// document the buyer agreed to and is edited as a document; a change of scope
// made after that is an event, and an event belongs on the append-only ledger
// where it carries a date, a reason and a correction if it was wrong. Adding
// them here means there is still only one answer to "what does it cost now?".
func (c *Commission) Total() Money {
	return c.Quote.Total() + c.Balances().ScopeAdjusted
}

// QuotedTotal is the price before any change of scope, for the agreement sheet.
func (c *Commission) QuotedTotal() Money { return c.Quote.Total() }

// DepositDue is the deposit the terms ask for on the current price.
func (c *Commission) DepositDue() Money { return c.Deposit.Due(c.Total()) }

// DepositOutstanding is how much of the asked-for deposit has not arrived. It
// is measured against the deposits RECEIVED, not against the deposit still
// held: applying a deposit to approved work does not make it owed again.
func (c *Commission) DepositOutstanding() Money {
	return AtLeastZero(c.DepositDue() - c.Balances().DepositReceived)
}

// CancellationFee is the agreed compensation under the terms as they stand.
func (c *Commission) CancellationFee() Money { return c.Deposit.CancellationFee(c.Total()) }

// Allocated is the share of the price the milestones between them account for.
func (c *Commission) Allocated() Money {
	var total Money
	for _, m := range c.Milestones {
		total += m.Share
	}
	return total
}

// Unallocated is the part of the price no milestone covers. It is shown rather
// than hidden: a commission whose milestones add up to less than its price has
// an unapprovable remainder, and the maker should know before the buyer finds
// out at delivery.
func (c *Commission) Unallocated() Money { return c.Total() - c.Allocated() }

// ApprovedCount and ApprovedValue say how much of the work the buyer has
// signed off.
func (c *Commission) ApprovedCount() int {
	n := 0
	for _, m := range c.Milestones {
		if m.State() == Approved {
			n++
		}
	}
	return n
}

// ApprovedValue is the share of the price the approved milestones carry.
func (c *Commission) ApprovedValue() Money {
	var total Money
	for _, m := range c.Milestones {
		if m.State() == Approved {
			total += m.Share
		}
	}
	return total
}

// FindMilestone returns a milestone by id.
func (c *Commission) FindMilestone(id string) (int, bool) {
	for i := range c.Milestones {
		if c.Milestones[i].ID == id {
			return i, true
		}
	}
	return 0, false
}

func (c *Commission) nextMilestoneID() string {
	highest := 0
	for _, m := range c.Milestones {
		if n, err := strconv.Atoi(strings.TrimPrefix(m.ID, "m")); err == nil && n > highest {
			highest = n
		}
	}
	return "m" + strconv.Itoa(highest+1)
}

// PutMilestone adds a milestone or edits one that is not yet approved.
//
// An approved milestone cannot be edited, because its share is already earned
// on the ledger and changing it would make the sheet add up to something the
// entries do not support. Reopen it first: that puts a correction on the
// ledger, which is the record both sides are entitled to see.
func (c *Commission) PutMilestone(in Milestone) (Milestone, error) {
	if err := in.Validate(); err != nil {
		return Milestone{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.What = strings.TrimSpace(in.What)
	in.PhotoRef = strings.TrimSpace(in.PhotoRef)
	in.Note = strings.TrimSpace(in.Note)

	if in.ID == "" {
		in.ID = c.nextMilestoneID()
		c.Milestones = append(c.Milestones, in)
		return in, nil
	}
	index, ok := c.FindMilestone(in.ID)
	if !ok {
		return Milestone{}, fmt.Errorf("there is no milestone %s on this commission", in.ID)
	}
	existing := c.Milestones[index]
	if existing.State() == Approved {
		return Milestone{}, fmt.Errorf("%s has already been approved and its share is on the ledger; reopen it before changing it", existing.Name)
	}
	// The approval fields belong to the approval flow, never to an edit.
	in.ApprovedOn, in.ApprovedBy, in.EntryID = existing.ApprovedOn, existing.ApprovedBy, existing.EntryID
	in.SubmittedOn = existing.SubmittedOn
	in.RejectedOn, in.RejectionNote = existing.RejectedOn, existing.RejectionNote
	c.Milestones[index] = in
	return in, nil
}

// RemoveMilestone drops a milestone that has not been approved.
func (c *Commission) RemoveMilestone(id string) error {
	index, ok := c.FindMilestone(id)
	if !ok {
		return fmt.Errorf("there is no milestone %s on this commission", id)
	}
	if c.Milestones[index].State() == Approved {
		return fmt.Errorf("%s has been approved and its share is on the ledger; reopen it before removing it", c.Milestones[index].Name)
	}
	c.Milestones = append(c.Milestones[:index], c.Milestones[index+1:]...)
	return nil
}

// SubmitMilestone records that the maker has sent the buyer a photograph of
// this stage and is waiting on them. The reference is to a file on the maker's
// machine; nothing is uploaded.
func (c *Commission) SubmitMilestone(id, photoRef string, on, today Date) error {
	index, ok := c.FindMilestone(id)
	if !ok {
		return fmt.Errorf("there is no milestone %s on this commission", id)
	}
	m := &c.Milestones[index]
	if m.State() == Approved {
		return fmt.Errorf("%s is already approved", m.Name)
	}
	if strings.TrimSpace(photoRef) == "" {
		return fmt.Errorf("say where the photograph is kept: a milestone the buyer cannot see is not a milestone they can approve")
	}
	if on.Zero() {
		on = today
	}
	m.PhotoRef = strings.TrimSpace(photoRef)
	m.SubmittedOn = on
	m.RejectedOn, m.RejectionNote = Date{}, ""
	return nil
}

// RejectMilestone records that the buyer asked for changes. No money moves and
// nothing touches the ledger: an unapproved milestone has earned nothing.
func (c *Commission) RejectMilestone(id, why string, on, today Date) error {
	index, ok := c.FindMilestone(id)
	if !ok {
		return fmt.Errorf("there is no milestone %s on this commission", id)
	}
	m := &c.Milestones[index]
	if m.State() == Approved {
		return fmt.Errorf("%s is already approved; reopen it instead, which puts a correction on the ledger", m.Name)
	}
	if strings.TrimSpace(why) == "" {
		return fmt.Errorf("record what the buyer asked to be changed: that sentence is the whole value of the rejection")
	}
	if on.Zero() {
		on = today
	}
	m.RejectedOn = on
	m.RejectionNote = strings.TrimSpace(why)
	return nil
}

// ApproveMilestone records the buyer's approval and, in the same operation,
// raises the work-earned entry on the ledger for the milestone's share.
//
// The two are one operation on purpose. An approval that does not earn its
// share leaves the sheet understating what the buyer owes, and a share earned
// without an approval is the maker helping themselves. Either on its own is a
// bug; together they are the thing the buyer agreed to.
func (c *Commission) ApproveMilestone(id, by string, on, today Date) (Entry, error) {
	index, ok := c.FindMilestone(id)
	if !ok {
		return Entry{}, fmt.Errorf("there is no milestone %s on this commission", id)
	}
	m := &c.Milestones[index]
	if m.State() == Approved {
		return Entry{}, fmt.Errorf("%s was already approved on %s", m.Name, m.ApprovedOn)
	}
	if strings.TrimSpace(by) == "" {
		return Entry{}, fmt.Errorf("record who approved it: an approval with no name on it settles no argument")
	}
	if m.SubmittedOn.Zero() {
		return Entry{}, fmt.Errorf("%s has not been submitted to the buyer yet, so there is nothing for them to have approved", m.Name)
	}
	if on.Zero() {
		on = today
	}

	entry := Entry{Kind: WorkEarned, On: on, Amount: m.Share, Milestone: m.ID, By: strings.TrimSpace(by)}
	entry.Note = fmt.Sprintf("Milestone %s approved: %s", m.ID, m.Name)
	if m.Share == 0 {
		// A milestone worth nothing is a legitimate checkpoint — "buyer saw
		// the fabric" — and the ledger refuses an entry of nought, rightly. So
		// the approval is recorded and no entry is raised.
		m.ApprovedOn, m.ApprovedBy, m.EntryID = on, strings.TrimSpace(by), ""
		m.RejectedOn, m.RejectionNote = Date{}, ""
		return Entry{}, nil
	}

	saved, err := c.Ledger.Append(entry, c.Currency, today)
	if err != nil {
		return Entry{}, err
	}
	m.ApprovedOn, m.ApprovedBy, m.EntryID = on, strings.TrimSpace(by), saved.ID
	m.RejectedOn, m.RejectionNote = Date{}, ""
	return saved, nil
}

// ReopenMilestone undoes an approval. It does not delete anything: it appends
// a correction reversing the work-earned entry, so the ledger shows the
// approval, the reversal and the reason, which is what a buyer is owed when a
// maker changes their mind about something that was already signed off.
func (c *Commission) ReopenMilestone(id, why string, today Date) (Entry, error) {
	index, ok := c.FindMilestone(id)
	if !ok {
		return Entry{}, fmt.Errorf("there is no milestone %s on this commission", id)
	}
	m := &c.Milestones[index]
	if m.State() != Approved {
		return Entry{}, fmt.Errorf("%s is not approved, so there is nothing to reopen", m.Name)
	}
	if strings.TrimSpace(why) == "" {
		return Entry{}, fmt.Errorf("say why the approval is being undone: it goes on the ledger next to the correction")
	}

	var saved Entry
	if m.EntryID != "" {
		var err error
		saved, err = c.Ledger.Append(Entry{
			Kind:     Reversal,
			Reverses: m.EntryID,
			On:       today,
			Note:     fmt.Sprintf("Approval of milestone %s (%s) undone: %s", m.ID, m.Name, strings.TrimSpace(why)),
		}, c.Currency, today)
		if err != nil {
			return Entry{}, err
		}
	}
	m.ApprovedOn, m.ApprovedBy, m.EntryID = Date{}, "", ""
	m.Note = strings.TrimSpace(m.Note)
	m.RejectedOn, m.RejectionNote = today, strings.TrimSpace(why)
	return saved, nil
}

// Record appends an entry to the ledger. It is the only way money gets onto a
// commission other than through a milestone approval or the cancellation and
// delivery helpers, and all of those come through here in the end.
func (c *Commission) Record(draft Entry, today Date) (Entry, error) {
	return c.Ledger.Append(draft, c.Currency, today)
}

// DeliveryWindow is the range of dates the delivery is quoted for, counted
// from the day the deposit arrived — which is the day the work can actually
// start, and the day a maker should be quoting from.
func (c *Commission) DeliveryWindow() (from, to Date, ok bool) {
	start := c.StartedOn
	if start.Zero() {
		start = c.firstDepositDate()
	}
	if start.Zero() || c.Scope.DeliveryWeeksMax == 0 {
		return Date{}, Date{}, false
	}
	return AddWeeks(start, c.Scope.DeliveryWeeksMin), AddWeeks(start, c.Scope.DeliveryWeeksMax), true
}

func (c *Commission) firstDepositDate() Date {
	for _, e := range c.Ledger.Entries {
		if e.Kind == DepositReceived && !c.Ledger.IsReversed(e.ID) {
			return e.On
		}
	}
	return Date{}
}

// Normalise fills in the defaults a loaded or hand-edited record may be
// missing, and renumbers the ledger's display positions. It never changes an
// amount, a date or a kind: a file that says something wrong keeps saying it,
// and Validate reports it.
func (c *Commission) Normalise() {
	c.Ref = strings.TrimSpace(c.Ref)
	if c.Currency == "" {
		c.Currency = INR
	}
	if c.Deposit.Mode == "" {
		c.Deposit.Mode = DepositPercent
	}
	if c.Deposit.Policy == "" {
		c.Deposit.Policy = CappedFee
	}
	for i := range c.Quote.Lines {
		if c.Quote.Lines[i].Kind == "" {
			c.Quote.Lines[i].Kind = LineWork
		}
	}
	for i := range c.Milestones {
		if c.Milestones[i].ID == "" {
			c.Milestones[i].ID = "m" + strconv.Itoa(i+1)
		}
	}
	if c.Ledger.Entries == nil {
		c.Ledger.Entries = []Entry{}
	}
	if c.Milestones == nil {
		c.Milestones = []Milestone{}
	}
	if c.Quote.Lines == nil {
		c.Quote.Lines = []QuoteLine{}
	}
	c.Ledger.Renumber()
}

// Validate checks the whole record, including the ledger, and returns every
// problem it found rather than only the first.
func (c *Commission) Validate() []string {
	var problems []string
	if strings.TrimSpace(c.Ref) == "" {
		problems = append(problems, "the commission has no reference")
	}
	if strings.TrimSpace(c.Buyer.Name) == "" {
		problems = append(problems, "the commission has no buyer named on it")
	}
	if err := c.Scope.Validate(); err != nil {
		problems = append(problems, err.Error())
	}
	if err := c.Quote.Validate(); err != nil {
		problems = append(problems, err.Error())
	}
	if err := c.Deposit.Validate(); err != nil {
		problems = append(problems, err.Error())
	}
	seen := map[string]bool{}
	for _, m := range c.Milestones {
		if err := m.Validate(); err != nil {
			problems = append(problems, err.Error())
		}
		if seen[m.ID] {
			problems = append(problems, fmt.Sprintf("milestone %s appears twice", m.ID))
		}
		seen[m.ID] = true
		if m.State() == Approved && m.EntryID != "" {
			if _, ok := c.Ledger.Find(m.EntryID); !ok {
				problems = append(problems, fmt.Sprintf("milestone %s says it was earned by entry %s, which is not on the ledger", m.ID, m.EntryID))
			} else if c.Ledger.IsReversed(m.EntryID) {
				problems = append(problems, fmt.Sprintf("milestone %s is marked approved but the entry that earned it, %s, has been reversed", m.ID, m.EntryID))
			}
		}
	}
	problems = append(problems, c.Ledger.Validate(c.Currency)...)
	return problems
}

// Warnings are the things that are not wrong but that a maker would want
// pointing out: a deposit asked for and never taken, milestones that do not
// add up to the price, a payment with no reference against it, terms that a
// court might not enforce.
//
// They are warnings, not errors. The tool does not refuse to record a
// commission because its terms are unwise — it records what happened and says
// what it thinks.
func (c *Commission) Warnings() []string {
	var out []string
	b := c.Balances()
	total := c.Total()

	if total == 0 {
		out = append(out, "The quote comes to nothing. Add the priced lines before taking a deposit against it.")
	}
	if due := c.DepositOutstanding(); due > 0 && !c.AgreedOn.Zero() {
		out = append(out, fmt.Sprintf("The terms ask for a deposit of %s and %s has arrived. %s is still outstanding.",
			c.DepositDue().Format(c.Currency), b.DepositReceived.Format(c.Currency), due.Format(c.Currency)))
	}
	if un := c.Unallocated(); un > 0 && len(c.Milestones) > 0 {
		out = append(out, fmt.Sprintf("The milestones account for %s of the %s price. %s is not covered by any milestone, so approving every one of them would still leave it unearned.",
			c.Allocated().Format(c.Currency), total.Format(c.Currency), un.Format(c.Currency)))
	} else if un := c.Unallocated(); un < 0 {
		out = append(out, fmt.Sprintf("The milestones add up to %s, which is %s MORE than the %s price. Approving them all would earn more than the commission is worth.",
			c.Allocated().Format(c.Currency), (-un).Format(c.Currency), total.Format(c.Currency)))
	}
	if b.Untraceable > 0 {
		out = append(out, fmt.Sprintf("%d payment %s no reference against %s. A UPI or GCash transfer always has one, and without it the entry cannot be matched to a statement later.",
			b.Untraceable, plural(b.Untraceable, "entry has", "entries have"), plural(b.Untraceable, "it", "them")))
	}
	if c.Deposit.Policy == NonRefundable && c.DepositDue() > 0 {
		out = append(out, "The deposit is marked non-refundable in full. A forfeited advance is enforceable only so far as it is reasonable compensation for the loss actually suffered — see the agreement sheet. Consider a capped cancellation fee instead.")
	}
	if c.Scope.RevisionsIncluded == 0 && c.Scope.ExtraRevisionFee == 0 && !c.AgreedOn.Zero() {
		out = append(out, "The scope says nothing about how many changes the price covers. That is the commonest way a bespoke commission runs over.")
	}
	if b.DepositHeld > 0 && !c.DeliveredOn.Zero() && c.ClosedOn.Zero() {
		out = append(out, fmt.Sprintf("The piece has been delivered and %s of deposit is still held on trust. Apply it to the approved work or refund it, then close the commission.",
			b.DepositHeld.Format(c.Currency)))
	}
	if r := c.Reconcile(); !r.Balanced {
		out = append(out, fmt.Sprintf("The ledger does not reconcile: it is out by %s. This is a fault in the tool or in a hand-edited data file, not in your arithmetic.", r.Difference.Format(c.Currency)))
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
