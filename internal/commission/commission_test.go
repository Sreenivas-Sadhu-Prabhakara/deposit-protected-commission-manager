package commission

import (
	"strings"
	"testing"
)

func milestoneCommission(t *testing.T) *Commission {
	t.Helper()
	c := testCommission(t, "12000", CappedFee, "10")
	for _, m := range []Milestone{
		{Name: "Design approved", What: "Pencil drawing and the colour card", Share: MustParseMoney("2400")},
		{Name: "Loom warped", What: "Photograph of the warp on the loom", Share: MustParseMoney("4800")},
		{Name: "Body woven", What: "Photograph of the woven body", Share: MustParseMoney("4800")},
	} {
		if _, err := c.PutMilestone(m); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func TestMilestoneApprovalEarnsItsShare(t *testing.T) {
	c := milestoneCommission(t)
	if c.Unallocated() != 0 {
		t.Fatalf("the milestones should cover the price exactly, %s is uncovered", c.Unallocated())
	}

	// An unsubmitted milestone cannot be approved: there is no photograph for
	// the buyer to have looked at.
	if _, err := c.ApproveMilestone("m1", "Lakshmi Iyer", today, today); err == nil ||
		!strings.Contains(err.Error(), "not been submitted") {
		t.Fatalf("approving an unsubmitted milestone should be refused, got %v", err)
	}

	if err := c.SubmitMilestone("m1", "", today, today); err == nil {
		t.Error("submitting with no photograph reference should be refused")
	}
	if err := c.SubmitMilestone("m1", "commissions/C-001/design.jpg", today, today); err != nil {
		t.Fatal(err)
	}
	if got := c.Milestones[0].State(); got != Submitted {
		t.Errorf("state = %s, want submitted", got)
	}

	// An approval with nobody's name on it settles no argument.
	if _, err := c.ApproveMilestone("m1", "  ", today, today); err == nil {
		t.Error("an anonymous approval should be refused")
	}

	entry, err := c.ApproveMilestone("m1", "Lakshmi Iyer", today, today)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Kind != WorkEarned || entry.Amount != MustParseMoney("2400") {
		t.Errorf("approval raised %s of %s, want work-earned of 2400", entry.Kind, entry.Amount)
	}
	if entry.Milestone != "m1" {
		t.Errorf("the entry should carry the milestone id, got %q", entry.Milestone)
	}
	if c.Milestones[0].EntryID != entry.ID {
		t.Errorf("the milestone should point at the entry that earned it")
	}
	if got := c.Balances().Earned; got != MustParseMoney("2400") {
		t.Errorf("earned = %s, want 2400", got)
	}
	if got := c.Balances().PayableByBuyer; got != MustParseMoney("2400") {
		t.Errorf("payable = %s, want 2400", got)
	}

	// Approving twice is refused rather than earning twice.
	if _, err := c.ApproveMilestone("m1", "Lakshmi Iyer", today, today); err == nil {
		t.Error("approving an approved milestone should be refused")
	}
	if got := c.Balances().Earned; got != MustParseMoney("2400") {
		t.Errorf("earned after a second approval attempt = %s, want 2400", got)
	}
}

func TestApprovedMilestonesCannotBeQuietlyChanged(t *testing.T) {
	c := milestoneCommission(t)
	if err := c.SubmitMilestone("m1", "design.jpg", today, today); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ApproveMilestone("m1", "Lakshmi Iyer", today, today); err != nil {
		t.Fatal(err)
	}

	// Neither the share nor the milestone itself can be edited away.
	_, err := c.PutMilestone(Milestone{ID: "m1", Name: "Design approved", Share: MustParseMoney("9000")})
	if err == nil || !strings.Contains(err.Error(), "reopen it") {
		t.Fatalf("editing an approved milestone should be refused, got %v", err)
	}
	if err := c.RemoveMilestone("m1"); err == nil || !strings.Contains(err.Error(), "reopen it") {
		t.Fatalf("removing an approved milestone should be refused, got %v", err)
	}
	if got := c.Milestones[0].Share; got != MustParseMoney("2400") {
		t.Errorf("the share was changed anyway: %s", got)
	}

	// Reopening it puts a correction on the ledger and leaves both entries.
	if _, err := c.ReopenMilestone("m1", "", today); err == nil {
		t.Error("reopening with no reason should be refused")
	}
	correction, err := c.ReopenMilestone("m1", "buyer changed the border colour", today)
	if err != nil {
		t.Fatal(err)
	}
	if correction.Kind != Reversal || correction.Reverses != "e1" {
		t.Errorf("reopening should reverse e1, got %s of %s", correction.Kind, correction.Reverses)
	}
	if got := c.Balances().Earned; got != 0 {
		t.Errorf("earned after reopening = %s, want 0", got)
	}
	if n := len(c.Ledger.Entries); n != 2 {
		t.Errorf("the ledger has %d entries; both the approval and its correction must stay", n)
	}
	if c.Milestones[0].State() != Rejected || c.Milestones[0].RejectionNote == "" {
		t.Error("a reopened milestone should show as having changes asked for, with the reason")
	}
	// Now it can be edited.
	if _, err := c.PutMilestone(Milestone{ID: "m1", Name: "Design approved", Share: MustParseMoney("3000")}); err != nil {
		t.Errorf("a reopened milestone should be editable: %v", err)
	}
}

func TestRejectionTouchesNoMoney(t *testing.T) {
	c := milestoneCommission(t)
	if err := c.SubmitMilestone("m2", "warp.jpg", today, today); err != nil {
		t.Fatal(err)
	}
	if err := c.RejectMilestone("m2", "", today, today); err == nil {
		t.Error("a rejection with no reason should be refused")
	}
	if err := c.RejectMilestone("m2", "the warp is two inches narrow", today, today); err != nil {
		t.Fatal(err)
	}
	if len(c.Ledger.Entries) != 0 {
		t.Error("a rejection must not touch the ledger: an unapproved milestone has earned nothing")
	}
	if c.Milestones[1].State() != Rejected {
		t.Errorf("state = %s, want rejected", c.Milestones[1].State())
	}
	// Resubmitting clears the rejection.
	if err := c.SubmitMilestone("m2", "warp-v2.jpg", today, today); err != nil {
		t.Fatal(err)
	}
	if c.Milestones[1].State() != Submitted {
		t.Errorf("state after resubmitting = %s, want submitted", c.Milestones[1].State())
	}
}

func TestAZeroShareMilestoneIsACheckpointNotAnEntry(t *testing.T) {
	c := testCommission(t, "5000", CappedFee, "10")
	if _, err := c.PutMilestone(Milestone{Name: "Buyer saw the fabric", Share: 0}); err != nil {
		t.Fatal(err)
	}
	if err := c.SubmitMilestone("m1", "fabric.jpg", today, today); err != nil {
		t.Fatal(err)
	}
	entry, err := c.ApproveMilestone("m1", "Lakshmi Iyer", today, today)
	if err != nil {
		t.Fatal(err)
	}
	if entry.ID != "" {
		t.Errorf("a milestone worth nothing should raise no entry, got %+v", entry)
	}
	if len(c.Ledger.Entries) != 0 {
		t.Error("the ledger should still be empty")
	}
	if c.Milestones[0].State() != Approved {
		t.Error("the checkpoint should still be recorded as approved")
	}
}

func TestStageIsDerivedNotStored(t *testing.T) {
	c := testCommission(t, "10000", CappedFee, "10")
	c.AgreedOn = Date{}
	if got := c.Stage(); got != StageDraft {
		t.Errorf("a commission nobody has agreed is %s, want draft", got)
	}
	c.AgreedOn = today
	if got := c.Stage(); got != StageAwaiting {
		t.Errorf("an agreed commission with a deposit outstanding is %s, want awaiting-deposit", got)
	}
	record(t, c, DepositReceived, "3000", MethodUPI, "1")
	if got := c.Stage(); got != StageInHand {
		t.Errorf("after the deposit the stage is %s, want in-progress", got)
	}
	c.DeliveredOn = today
	if got := c.Stage(); got != StageDelivered {
		t.Errorf("stage = %s, want delivered", got)
	}
	c.ClosedOn = today
	if got := c.Stage(); got != StageSettled {
		t.Errorf("stage = %s, want settled", got)
	}
	c.CancelledOn = today
	if got := c.Stage(); got != StageCancelled {
		t.Errorf("a cancellation outranks everything: stage = %s", got)
	}
}

func TestAgreedPriceFollowsScopeChangesOnTheLedger(t *testing.T) {
	c := testCommission(t, "10000", CappedFee, "10")
	if got := c.Total(); got != MustParseMoney("10000") {
		t.Fatalf("price = %s, want 10000", got)
	}
	record(t, c, WorkEarned, "10000", MethodNone, "")
	record(t, c, PriceAdjusted, "2500", MethodNone, "")
	if got := c.Total(); got != MustParseMoney("12500") {
		t.Errorf("after an agreed increase the price is %s, want 12500", got)
	}
	if got := c.QuotedTotal(); got != MustParseMoney("10000") {
		t.Errorf("the quoted total should stay as quoted, got %s", got)
	}
	// The deposit asked for follows the new price.
	if got := c.DepositDue(); got != MustParseMoney("3750") {
		t.Errorf("deposit due on the new price = %s, want 3750", got)
	}
	// A cancellation fee charged on the ledger is NOT a price rise.
	record(t, c, FeeCharged, "500", MethodNone, "")
	if got := c.Total(); got != MustParseMoney("12500") {
		t.Errorf("a fee changed the agreed price to %s; it should still be 12500", got)
	}
	if got := c.Balances().Earned; got != MustParseMoney("13000") {
		t.Errorf("earned = %s, want 13000 (the work, the increase and the fee)", got)
	}
}

func TestDeliveryWindowRunsFromTheDeposit(t *testing.T) {
	c := testCommission(t, "10000", CappedFee, "10")
	if _, _, ok := c.DeliveryWindow(); ok {
		t.Error("there is no window before the deposit arrives")
	}
	if _, err := c.Record(Entry{
		Kind: DepositReceived, Amount: MustParseMoney("3000"), Method: MethodUPI,
		Reference: "1", On: MustParseDate("2027-03-10"),
	}, today); err != nil {
		t.Fatal(err)
	}
	from, to, ok := c.DeliveryWindow()
	if !ok {
		t.Fatal("expected a window once the deposit is in")
	}
	if from.String() != "2027-05-05" || to.String() != "2027-06-02" {
		t.Errorf("window = %s to %s, want 2027-05-05 to 2027-06-02 (8 and 12 weeks on)", from, to)
	}
}

func TestWarningsNameWhatIsWrongWithoutRefusingIt(t *testing.T) {
	c := testCommission(t, "10000", CappedFee, "10")
	// Milestones that do not add up to the price.
	if _, err := c.PutMilestone(Milestone{Name: "Half of it", Share: MustParseMoney("4000")}); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(c.Warnings(), " | ")
	if !strings.Contains(joined, "not covered by any milestone") {
		t.Errorf("warnings do not mention the uncovered price: %s", joined)
	}
	if !strings.Contains(joined, "still outstanding") {
		t.Errorf("warnings do not mention the deposit still to come: %s", joined)
	}
	// Milestones worth more than the whole commission.
	if _, err := c.PutMilestone(Milestone{Name: "More than all of it", Share: MustParseMoney("9000")}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(c.Warnings(), " | "), "MORE than") {
		t.Errorf("warnings do not mention milestones worth more than the price: %v", c.Warnings())
	}
	// A payment with no reference against it.
	record(t, c, DepositReceived, "3000", MethodGCash, "")
	if !strings.Contains(strings.Join(c.Warnings(), " | "), "no reference") {
		t.Errorf("warnings do not mention the untraceable payment: %v", c.Warnings())
	}
	// None of that stopped anything being recorded.
	if got := c.Balances().DepositReceived; got != MustParseMoney("3000") {
		t.Errorf("the deposit was not recorded: %s", got)
	}
}

func TestValidateCatchesAnApprovalWhoseEntryWentMissing(t *testing.T) {
	c := milestoneCommission(t)
	c.Milestones[0].ApprovedOn = today
	c.Milestones[0].ApprovedBy = "Lakshmi Iyer"
	c.Milestones[0].EntryID = "e9"
	problems := strings.Join(c.Validate(), " | ")
	if !strings.Contains(problems, "not on the ledger") {
		t.Errorf("problems do not mention the missing entry: %s", problems)
	}
}
