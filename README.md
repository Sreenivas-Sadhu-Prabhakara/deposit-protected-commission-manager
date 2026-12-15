# Deposit-Protected Commission Manager

A free, single-binary tool for artisans who take **bespoke commissions** — a woven saree, a carved door, a commissioned portrait. It holds the scope both sides agreed, the price it was agreed at, the deposit taken to protect it, the stages the buyer signs off against a photograph, and an **append-only ledger** in which every balance is derived by replaying the entries.

**It records and computes. It moves no money.** There is no payment gateway, no UPI integration, no GCash integration and no bank connection. The tool records *how* a payment was made and the reference it carried so a human can match it against a statement; it cannot confirm that a deposit arrived and it never claims to. A deposit is on the ledger because somebody typed it in.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. No photograph is ever uploaded.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) · **[Read the explainer](https://sreenivas-sadhu-prabhakara.github.io/deposit-protected-commission-manager/)**

## What it does

Bespoke commissions do not fall apart over money. They fall apart because the two sides were picturing different objects, and the money is where the difference shows. The buyer wanted a wider border. The maker assumed the buyer was supplying the silk. Nobody said how many changes the price covered. And then somebody asks for the deposit back — and by then the maker is holding money they cannot fully account for.

- **A structured scope, not a paragraph.** Dimensions, material, colour, finish, who supplies the material, who carries the risk in transit, what the price includes, what it explicitly does *not* include, how many changes are covered and what a further one costs. It prints as a plain-text agreement sheet you can paste into a message or put on one page.
- **A deposit held on trust.** On this tool's books the deposit stays the buyer's until approved work earns it, and the headline figure on the front page is *how much of the money in your account is not yours yet*.
- **Milestone photo approvals.** A milestone is a stage the buyer signs off against a photograph. Approving one earns its share of the price on the ledger **in the same operation** — an approval that earns nothing understates what the buyer owes, and a share earned without an approval is the maker helping themselves. Undoing an approval appends a correction with the reason on it; it deletes nothing.
- **A settlement that shows its working.** Delivered or called off, the tool sets out what each side gets step by step, with the exact entries it would add. Nothing is written until you apply it.
- **Three balances, each reconcilable on its own**, plus a fourth block that ties them to the cash and proves them.

### The ledger is append-only, and every balance is replayed

Nothing in the ledger is ever edited and nothing is ever deleted. A mistake is corrected the way a bookkeeper corrects one — by adding an entry that reverses the wrong one and leaving both on the record, with the reason between them. The wrong entry stays visible, marked as reversed, pointing at the entry that reversed it. An entry can be reversed once and never twice, and an id is never reused, because a statement already handed to a buyer refers to them.

**Not one running total is stored anywhere.** Every figure the tool shows is recomputed from the entries, every time it is asked for. A stored total is a second source of truth, and the day it disagrees with the entries there is no way to tell which one is lying.

The same replay is how an entry is *validated*: a candidate is appended to a copy, the copy is replayed, and the entry is refused if any balance came out impossible. The arithmetic that decides what an entry means and the arithmetic that decides whether it is allowed are therefore the same arithmetic, and cannot drift apart. Refusals name the balance and the shortfall:

```
deposit refunded ₹30,000.00 →
  that entry would take the deposit held on trust to -₹9,635.25,
  which cannot happen: it is ₹9,635.25 more than there is

deposit applied ₹1,000.00 (nothing approved yet) →
  that would set ₹1,000.00 of the deposit against ₹0.00 of approved work.
  A deposit can only be applied to work the buyer has approved — record the
  milestone approval, or the agreed cancellation compensation, first
```

### Three balances, kept apart

They answer three different questions, and a tool that merges them cannot be checked:

| Balance | The question it answers | How it is made |
| --- | --- | --- |
| **Deposit held on trust** | How much of the buyer's money is still being held, and not yet earned? | deposits received − applied − refunded − forfeited |
| **Commission earned** | How much of the work has been approved and is therefore earned? | approved milestones + agreed scope changes + agreed fees + forfeited deposit kept |
| **Still payable** | After the deposit and the payments, what is owed and by whom? | earned − settled; a negative figure is reported as a credit to the buyer, not as a minus sign |

And the identity that proves them, asserted on every entry:

```
cash received − cash refunded − deposit still held on trust − the maker's own share = 0
```

It holds by construction, which is exactly why it is worth asserting: it is a cheap, total check that the tool's arithmetic still agrees with itself. If it ever does not, the tool says so rather than showing you a tidy figure.

### Money in integers, never in floats

Every amount is an integer number of **paise or centavos**. There is not a floating-point number anywhere in this tool's arithmetic. A binary float cannot hold ₹1,250.10 exactly, so a tool that adds a few and subtracts a few others ends up a paisa out — and a paisa out on a deposit statement is the end of the conversation.

Percentages are held in hundredths of a per cent, so a thirty per cent deposit is the integer `3000` and not the float `0.3`, which is not 0.3. Rounding happens **once**, half away from zero, at the last step. Splitting a price across milestones adds back up exactly: ₹10,000 in three is not ₹3,333.33 three times, which is ₹9,999.99.

### A worked example

A Kanchipuram weaver quotes ₹48,000 for forty days of weaving plus nine metres of mulberry silk at ₹1,850 — ₹64,650 — and is registered for GST at five per cent, so the agreed price is **₹67,882.50**. Terms: a thirty per cent deposit, cancellation fee capped at a tenth.

```
Deposit asked for      30% of ₹67,882.50  = ₹20,364.75
Cancellation fee       10% of ₹67,882.50  = ₹6,788.25
Three milestones, split evenly            = ₹22,627.50 each

  e1  Deposit received        ₹20,364.75   upi 412233445566
  e2  Milestone m1 approved   ₹22,627.50   "Design approved"
  e3  Deposit applied         ₹20,364.75

      deposit held on trust   ₹0.00
      earned to date          ₹22,627.50
      payable by the buyer    ₹2,262.75
```

The buyer now calls it off. A tool that simply "kept the ten per cent fee" would hand the weaver ₹22,627.50 of approved work **and** ₹6,788.25 of fee. This one does not:

```
Compensation the terms entitle the maker to, IN TOTAL
  the greater of ₹22,627.50 of approved work and the ₹6,788.25 fee
                                                = ₹22,627.50
  Already settled                                 ₹20,364.75
  The buyer still pays                            ₹2,262.75
  The buyer gets back                             ₹0.00
```

Called off on day one instead, before any milestone was approved, it goes the other way: ₹6,788.25 is forfeited from the deposit and **₹13,576.50 goes straight back**.

**The agreed cancellation fee is a floor on the maker's total compensation, never an addition to the approved work.** That is not politeness — see the rules below.

## Who it's for

Artisans who take made-to-order and bespoke commissions in **India** and the **Philippines**: handloom weavers, wood and stone carvers, painters and portraitists, jewellers, bespoke tailors, potters, leather workers, furniture makers, sign painters, embroiderers. The makers whose "contract" is currently a WhatsApp thread and whose deposit is currently a number somebody half remembers.

It suits one maker with a handful of live commissions. The book totals the deposit held across all of them, and never adds a peso deposit to a rupee one.

## The named rules it implements

| Rule | Instrument |
| --- | --- |
| A registered person who receives an advance towards a supply must issue a **receipt voucher**; a **refund voucher** is issued where the advance is returned and no supply followed | Central Goods and Services Tax Act, 2017, s. 31(3)(d) and (e) |
| Whether tax falls due on an advance turns on goods versus services; for a supply of goods by a registered person other than a composition taxpayer, tax on an advance moved to the time the invoice is issued | CGST Act, 2017, ss. 12–13; Notification No. 66/2017 – Central Tax, 15 November 2017 |
| Where a contract names a sum payable on breach, the injured party is entitled to **reasonable compensation not exceeding that sum**, whether or not actual loss is proved | Indian Contract Act, 1872, s. 74 |
| Contract terms that put a consumer at a significant disadvantage, including a disproportionate penalty, may be an unfair contract | Consumer Protection Act, 2019 |
| **Earnest money** given in a contract of sale is part of the price and proof that the contract is perfected | Civil Code of the Philippines (Republic Act No. 386), art. 1482 |
| A **penalty is equitably reduced** where the obligation has been partly or irregularly complied with, and may be reduced where it is iniquitous or unconscionable | Civil Code of the Philippines (Republic Act No. 386), art. 1229 |
| A **contract for a piece of work**, and whether the contractor employs only their labour or also furnishes the material | Civil Code of the Philippines (Republic Act No. 386), art. 1713 |
| The **invoice** is the primary document for a sale, of goods and of services alike | Ease of Paying Taxes Act (Republic Act No. 11976) |
| Deceptive, unfair and unconscionable sales acts and practices are prohibited | Consumer Act of the Philippines (Republic Act No. 7394) |

**Section 74 and article 1229 do real work in the arithmetic**, not in a footnote. Compensation for a cancelled commission is recoverable only so far as it is reasonable, and charging the full value of the approved work *and* a flat fee on top is the arrangement most likely to be cut down. So the tool does not produce it. A deposit marked non-refundable in full is still recorded if that is what you agreed — the tool records what happened — but it says, every time it appears, that this is the term most often challenged.

The two consumer statutes are named **without section numbers on purpose**: the concepts are certainly in them, and this tool will not quote a number it has not verified. The particulars a receipt voucher and a refund voucher must carry are prescribed by rule; the tool points at that without numbering the rule. **Check current rules.**

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o deposit-protected-commission-manager .
./deposit-protected-commission-manager

# or run it straight from the source directory
go run .

# choose a different port or data file
./deposit-protected-commission-manager -addr 127.0.0.1:8137 -data ~/commissions.json
```

Then open <http://127.0.0.1:8080/>.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only, so the tool is not reachable from your network. |
| `-data` | `./deposit-protected-commission-manager-data.json` | Path to the local data file. |

Run the tests with `go test ./...`.

Start under **You &amp; your data**: your name, your currency, whether you are registered for a tax and at what rate, and what a new commission should default to. Then open one from **The book**.

## Where your data is stored

In the single JSON file named by `-data`, holding your commissions, your buyers, your milestones and every ledger entry. The path is printed when the tool starts and shown in the interface. Back it up by copying that one file.

It is written with owner-only permissions and written **atomically** — to a temporary file in the same directory, then renamed into place — so an interrupted write cannot corrupt what you already had. A save that fails rolls memory back to match the file, so the book and the file can never silently disagree.

**No photograph is ever uploaded or stored.** Each milestone holds a *reference* to where the photograph is kept: a path or a sentence in your own words. The tool never reads it, copies it or sends it anywhere.

**No money moves and nothing leaves your machine.** The interface is embedded in the binary, the tool binds to loopback, and it makes **no outbound network call of any kind** — no account, no telemetry, no analytics, no update check, no third-party script or font, no payment gateway.

There is **no import**. The whole book and any single statement export as CSV, but nothing comes back in: a ledger that could be replaced from a spreadsheet would not be append-only.

## Scope and accuracy

**This tool ships no tax rate, no registration threshold and no fee of any kind.** Whether an Indian maker is registered for GST at all depends on their turnover; the rate on a handicraft, a textile or a work of art depends on what the thing is and on a schedule that changes. A Philippine maker may be VAT-registered, liable to percentage tax instead, or neither. The label, the number and the rate are fields you fill in from what your own accountant or revenue office told you.

The figures the tool *does* ship are its own suggestions and are labelled as such:

| Figure | Value | Basis |
| --- | --- | --- |
| Deposit on a new commission | 33.33% of the price | This tool's own suggestion |
| Cancellation fee on a new commission | 10% of the price | This tool's own suggestion |
| Changes included | 2 | A default so a new form is not blank |
| Delivery window | 6–10 weeks from the deposit | A default |
| Rounding | half away from zero, once, at the last step | The rule a person checking on paper applies |
| Residue of a percentage split | lands on the last share | Settled at delivery, the least contentious place for a paisa |
| Tax rate, threshold, exemption | **none shipped, anywhere** | Depends on you; check current rules |
| Any permit, licence or government fee | **none shipped** | Not this tool's business |

What it does **not** do:

- **It does not move, hold, take or verify money.** No payment gateway and no integration with UPI, GCash, a bank or anyone else — now or later. It records a method and a reference string, typed in by a person.
- **It does not store photographs**, only a reference to where you keep them.
- **It does not import.** Export only, in both directions of use: for your accountant, and for the buyer.
- **It does not delete a ledger entry, ever,** and it will not let you delete a commission that has entries on it. Close it instead: the record of somebody's money is not the person holding it who gets to erase it.
- **It does not repair a damaged data file.** A hand-edited file that no longer adds up is loaded, left exactly as it is, and reported line by line. Rewriting somebody's ledger to make it balance is what an append-only record exists to prevent.
- **It is not legal advice and it is not a contract** drafted by anybody qualified to draft one. The agreement sheet is a record of what you agreed, in a form both sides can read. Have your terms checked before you rely on them for anything large.

It knows only what you typed in. A deposit you did not record cannot appear, and a figure typed wrongly stays wrong until a correction is added.

MIT licensed.
