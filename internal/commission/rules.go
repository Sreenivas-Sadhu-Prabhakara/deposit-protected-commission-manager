package commission

// The named rules this tool implements, and the much longer list it refuses to
// guess at.
//
// Every instrument below is named in full with its real number, because a
// citation a buyer cannot look up is worse than no citation. Where a rate, a
// threshold or a form number could not be stated with confidence, it is not
// here: it is a field the maker fills in, labelled "check current rules". The
// tool ships no tax rate, no registration threshold and no fee of any kind.
//
// Two of these do real work in the arithmetic rather than sitting in a
// footnote. Section 74 of the Indian Contract Act and article 1229 of the
// Philippine Civil Code are why the cancellation fee in this tool is a floor
// on the maker's compensation and never an addition to the value of the work
// already approved: compensation for a cancelled commission is recoverable so
// far as it is reasonable, and the arrangement that charges for the work and
// the fee is the one most likely to be cut down.

// Basis says how firmly a rule is grounded.
type Basis string

const (
	// Statute — a named instrument says this.
	Statute Basis = "statute"
	// Practice — the tool's own convention, or a widespread one, which the
	// maker should check against their own position.
	Practice Basis = "practice"
	// Parameter — the tool deliberately ships no figure and asks for yours.
	Parameter Basis = "parameter"
)

// Label is the basis in words, for the chip beside a rule.
func (b Basis) Label() string {
	switch b {
	case Statute:
		return "named in law"
	case Practice:
		return "convention — check locally"
	case Parameter:
		return "you supply the figure"
	default:
		return string(b)
	}
}

// Rule is one thing the tool knows, with where it comes from.
type Rule struct {
	ID         string `json:"id"`
	Market     string `json:"market"`
	Topic      string `json:"topic"`
	What       string `json:"what"`
	Instrument string `json:"instrument"`
	Basis      Basis  `json:"basis"`
	Note       string `json:"note"`
}

// AllRules is everything the tool rests on, in the order the explainer sets it
// out.
func AllRules() []Rule {
	return []Rule{
		{
			ID: "in-receipt-voucher", Market: "India", Topic: "Taking a deposit",
			What:       "A registered person who receives an advance payment towards a supply must issue a receipt voucher evidencing that receipt. Where no supply follows and no tax invoice has been issued, a refund voucher is issued when the advance is returned.",
			Instrument: "Central Goods and Services Tax Act, 2017, section 31(3)(d) and (e)",
			Basis:      Statute,
			Note:       "The tool records the deposit and the refund and prints what each voucher has to account for. It does not issue the voucher, and the particulars a voucher must carry are prescribed by rule — check the current rules before you design yours.",
		},
		{
			ID: "in-advance-time-of-supply", Market: "India", Topic: "Tax on a deposit",
			What:       "Whether tax falls due when an advance is received depends on whether the commission is a supply of goods or of services. The time of supply provisions sit in sections 12 and 13 of the Act; for a supply of goods by a registered person other than a composition taxpayer, Notification No. 66/2017 – Central Tax of 15 November 2017 moved the tax on an advance to the time the invoice is issued.",
			Instrument: "CGST Act, 2017, ss. 12–13; Notification No. 66/2017 – Central Tax",
			Basis:      Statute,
			Note:       "A commissioned saree or a carved door is usually a supply of goods; a design or a restoration may be a supply of services, and the two are treated differently. The tool asks which it is and prints the consequence — it does not compute the tax. Check current rules.",
		},
		{
			ID: "in-forfeit-reasonable", Market: "India", Topic: "Forfeiting a deposit",
			What:       "Where a contract names a sum to be paid on breach, the injured party is entitled to reasonable compensation not exceeding that sum, whether or not actual damage or loss is proved to have been caused.",
			Instrument: "Indian Contract Act, 1872, section 74",
			Basis:      Statute,
			Note:       "This is why the tool treats an agreed cancellation fee as the MOST the maker keeps, and sets it against the work already approved rather than adding it on top. A deposit described as non-refundable whatever happens is the term most likely to be cut down.",
		},
		{
			ID: "in-consumer", Market: "India", Topic: "Fair terms",
			What:       "A contract term that causes a significant change in the rights of a consumer to their disadvantage — including one imposing a disproportionate penalty for a breach — may be held to be an unfair contract.",
			Instrument: "Consumer Protection Act, 2019",
			Basis:      Statute,
			Note:       "The Act is named without a section number on purpose: the tool is confident the concept is in it and will not quote a number it has not checked. Read the Act, or ask somebody who has.",
		},
		{
			ID: "ph-earnest-money", Market: "Philippines", Topic: "Taking a deposit",
			What:       "Whenever earnest money is given in a contract of sale, it is considered part of the price and proof of the perfection of the contract.",
			Instrument: "Civil Code of the Philippines (Republic Act No. 386), article 1482",
			Basis:      Statute,
			Note:       "A deposit taken on a commission is money against the price, not a separate charge, which is exactly how this tool treats it: the deposit balance is applied to the approved work, never kept alongside it.",
		},
		{
			ID: "ph-penalty-reduced", Market: "Philippines", Topic: "Forfeiting a deposit",
			What:       "A penalty shall be equitably reduced where the principal obligation has been partly or irregularly complied with, and may be reduced by the courts even where there has been no performance if it is iniquitous or unconscionable.",
			Instrument: "Civil Code of the Philippines (Republic Act No. 386), article 1229",
			Basis:      Statute,
			Note:       "The Philippine half of the reason the cancellation fee in this tool is a floor and not an addition.",
		},
		{
			ID: "ph-piece-of-work", Market: "Philippines", Topic: "The agreement",
			What:       "By a contract for a piece of work the contractor binds themselves to execute a piece of work for the employer in consideration of a certain price or compensation, and may either employ only their labour or also furnish the material.",
			Instrument: "Civil Code of the Philippines (Republic Act No. 386), article 1713",
			Basis:      Statute,
			Note:       "Who furnishes the material is a term of the contract, not a detail — which is why the scope sheet asks for it in its own field.",
		},
		{
			ID: "ph-invoice", Market: "Philippines", Topic: "Invoicing on completion",
			What:       "The invoice is the primary document for a sale, of goods and of services alike; the official receipt is no longer the principal evidence of a sale of services.",
			Instrument: "Ease of Paying Taxes Act (Republic Act No. 11976)",
			Basis:      Statute,
			Note:       "Check current rules: the implementing regulations set the transition and what registered receipts may still be used for. The tool prints what a sale needs to account for; it issues nothing.",
		},
		{
			ID: "ph-consumer", Market: "Philippines", Topic: "Fair terms",
			What:       "Deceptive, unfair and unconscionable sales acts or practices are prohibited, and the state protects the interests of consumers in the terms they are offered.",
			Instrument: "Consumer Act of the Philippines (Republic Act No. 7394)",
			Basis:      Statute,
			Note:       "Named without a section number for the same reason as its Indian counterpart.",
		},
		{
			ID: "tax-rate", Market: "India + Philippines", Topic: "Tax rate and threshold",
			What:       "No tax rate, registration threshold or exemption is shipped anywhere in this tool.",
			Instrument: "none — you supply the figures",
			Basis:      Parameter,
			Note:       "Whether an Indian maker is registered for GST at all, and at what rate a handicraft, a textile or a work of art is taxed, depends on the maker's turnover and on a schedule that changes. A Philippine maker may be VAT-registered, liable to percentage tax instead, or neither. The tool holds the label, the number and the rate you give it and prints them on the agreement sheet.",
		},
		{
			ID: "payment-reference", Market: "India + Philippines", Topic: "Payment capture",
			What:       "The tool records how a payment was made and the reference it carried — a UPI transaction reference, a GCash reference number, a bank reference — and nothing else.",
			Instrument: "none — a record, not an integration",
			Basis:      Practice,
			Note:       "It makes no outbound network call of any kind. It cannot confirm that a payment arrived, and it never claims to: a deposit is on this ledger because somebody typed it in, and the reference is there so a human can match it against a statement.",
		},
		{
			ID: "deposit-third", Market: "India + Philippines", Topic: "How much deposit",
			What:       "A new commission starts at a third of the price up front and a cancellation fee capped at a tenth.",
			Instrument: "this tool's own suggestion",
			Basis:      Practice,
			Note:       "Not a rule of anybody's and not a recommendation for your work. It is a starting figure so an empty form is not useless, and both numbers are yours to change.",
		},
	}
}

// RuleByID finds a rule.
func RuleByID(id string) (Rule, bool) {
	for _, r := range AllRules() {
		if r.ID == id {
			return r, true
		}
	}
	return Rule{}, false
}

// SupplyKind is whether the commission is a supply of goods or of services,
// which is the one question that changes how a deposit is treated for Indian
// GST. The tool asks it and prints the consequence; it computes no tax.
type SupplyKind string

const (
	SupplyGoods    SupplyKind = "goods"
	SupplyServices SupplyKind = "services"
	SupplyUnsure   SupplyKind = ""
)

// AdvanceNote is what the maker should do about tax when a deposit comes in,
// in a sentence, given what they have told the tool about themselves.
func AdvanceNote(registered bool, supply SupplyKind, label string) string {
	if !registered {
		return "You have told this tool you are not registered for an indirect tax, so it says nothing about tax on this deposit. If your turnover has grown, check whether you have crossed a registration threshold — this tool ships none."
	}
	if label == "" {
		label = "the tax you are registered for"
	}
	switch supply {
	case SupplyGoods:
		return "Recorded as a supply of goods. For Indian GST, Notification No. 66/2017 – Central Tax moved the tax on an advance for goods to the time the invoice is issued, so the deposit itself is generally not the taxing point — but a receipt voucher is still required under section 31(3)(d) of the CGST Act. Check current rules and issue the voucher."
	case SupplyServices:
		return "Recorded as a supply of services. For Indian GST the time of supply of services is the earlier of the invoice and the receipt of payment, so a deposit can itself be a taxing point for " + label + ". Issue a receipt voucher under section 31(3)(d) of the CGST Act and check current rules."
	default:
		return "This commission does not say whether it is a supply of goods or of services, and the two are treated differently when a deposit is received. Set it on the agreement sheet."
	}
}
