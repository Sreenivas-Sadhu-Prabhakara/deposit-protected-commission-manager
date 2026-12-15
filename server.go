package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/deposit-protected-commission-manager/internal/commission"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large: the biggest thing it posts is a quote with a few dozen lines.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
//
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved, no
// payment gateway, and no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading somebody's customer list.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/commission", s.handleCommission)
	s.mux.HandleFunc("GET /api/settle", s.handleSettlePreview)
	s.mux.HandleFunc("GET /api/split", s.handleSplit)
	s.mux.HandleFunc("GET /api/agreement.txt", s.handleAgreement)
	s.mux.HandleFunc("GET /api/ledger.csv", s.handleLedgerCSV)
	s.mux.HandleFunc("GET /api/book.csv", s.handleBookCSV)

	s.mux.HandleFunc("POST /api/commission", s.handleOpen)
	s.mux.HandleFunc("PUT /api/commission", s.handleUpdate)
	s.mux.HandleFunc("DELETE /api/commission", s.handleDelete)
	s.mux.HandleFunc("PUT /api/milestone", s.handlePutMilestone)
	s.mux.HandleFunc("DELETE /api/milestone", s.handleRemoveMilestone)
	s.mux.HandleFunc("POST /api/milestone/action", s.handleMilestoneAction)
	s.mux.HandleFunc("POST /api/entry", s.handleEntry)
	s.mux.HandleFunc("POST /api/settle", s.handleSettleApply)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
}

// ---------- reads ----------

type optionInfo struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

type stateResponse struct {
	Today      commission.Date       `json:"today"`
	DataFile   string                `json:"dataFile"`
	Maker      commission.Party      `json:"maker"`
	Currency   commission.Currency   `json:"currency"`
	MinorName  string                `json:"minorName"`
	Tax        commission.TaxTerms   `json:"tax"`
	Defaults   defaultsInfo          `json:"defaults"`
	Kinds      []kindInfo            `json:"kinds"`
	Methods    []optionInfo          `json:"methods"`
	Policies   []optionInfo          `json:"policies"`
	LineKinds  []optionInfo          `json:"lineKinds"`
	Rules      []commission.Rule     `json:"rules"`
	Problems   map[string][]string   `json:"problems"`
	Currencies []commission.Currency `json:"currencies"`
}

type kindInfo struct {
	Code      string `json:"code"`
	Label     string `json:"label"`
	MovesCash bool   `json:"movesCash"`
	Signed    bool   `json:"signed"`
}

type defaultsInfo struct {
	Deposit     commission.DepositTerms `json:"deposit"`
	Revisions   int                     `json:"revisions"`
	DeliveryMin int                     `json:"deliveryMin"`
	DeliveryMax int                     `json:"deliveryMax"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:    commission.Today(),
		DataFile: s.store.Path(),
		Rules:    commission.AllRules(),
		Problems: s.store.Problems(),
	}
	for _, k := range commission.AllKinds() {
		out.Kinds = append(out.Kinds, kindInfo{
			Code: string(k), Label: k.Label(), MovesCash: k.MovesCash(), Signed: k.Signed(),
		})
	}
	for _, m := range commission.AllMethods() {
		out.Methods = append(out.Methods, optionInfo{Code: string(m), Label: m.Label()})
	}
	for _, p := range commission.AllPolicies() {
		out.Policies = append(out.Policies, optionInfo{Code: string(p), Label: p.Label()})
	}
	for _, k := range commission.AllLineKinds() {
		out.LineKinds = append(out.LineKinds, optionInfo{Code: string(k), Label: k.Label()})
	}
	s.store.Read(func(register *commission.Register) {
		out.Maker = register.Maker
		out.Currency = register.Currency
		out.MinorName = register.Currency.MinorName()
		out.Tax = register.Tax
		out.Defaults = defaultsInfo{
			Deposit:     register.DefaultDeposit,
			Revisions:   register.DefaultRevisions,
			DeliveryMin: register.DefaultDeliveryMin,
			DeliveryMax: register.DefaultDeliveryMax,
		}
		out.Currencies = register.Currencies()
	})
	writeJSON(w, http.StatusOK, out)
}

type boardResponse struct {
	AsOf   commission.Date   `json:"asOf"`
	Rows   []commission.Row  `json:"rows"`
	Totals commission.Totals `json:"totals"`
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := boardResponse{AsOf: asOf, Rows: []commission.Row{}}
	s.store.Read(func(register *commission.Register) {
		out.Rows = append(out.Rows, register.Board(asOf)...)
		out.Totals = register.Sum(asOf)
	})
	writeJSON(w, http.StatusOK, out)
}

type commissionResponse struct {
	AsOf         commission.Date           `json:"asOf"`
	Commission   commission.Commission     `json:"commission"`
	Stage        commission.Stage          `json:"stage"`
	StageLabel   string                    `json:"stageLabel"`
	Totals       commission.QuoteTotals    `json:"quoteTotals"`
	Price        commission.Money          `json:"price"`
	QuotedTotal  commission.Money          `json:"quotedTotal"`
	DepositDue   commission.Money          `json:"depositDue"`
	DepositOut   commission.Money          `json:"depositOutstanding"`
	Fee          commission.Money          `json:"cancellationFee"`
	Allocated    commission.Money          `json:"allocated"`
	Unallocated  commission.Money          `json:"unallocated"`
	Balances     commission.Balances       `json:"balances"`
	Recon        commission.Reconciliation `json:"reconciliation"`
	Statement    []commission.StatementRow `json:"statement"`
	Warnings     []string                  `json:"warnings"`
	Problems     []string                  `json:"problems"`
	NextAction   string                    `json:"nextAction"`
	Urgency      string                    `json:"urgency"`
	DeliveryTo   commission.Date           `json:"deliveryTo"`
	DeliveryFrom commission.Date           `json:"deliveryFrom"`
	AdvanceNote  string                    `json:"advanceNote"`
}

func (s *Server) handleCommission(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	var out commissionResponse
	var found bool
	s.store.Read(func(register *commission.Register) {
		c, ok := register.Find(ref)
		if !ok {
			return
		}
		found = true
		out = describeCommission(c, asOf)
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("there is no commission %q in this book", ref))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func describeCommission(c *commission.Commission, asOf commission.Date) commissionResponse {
	out := commissionResponse{
		AsOf:        asOf,
		Commission:  *c,
		Stage:       c.Stage(),
		Totals:      c.Quote.Totals(),
		Price:       c.Total(),
		QuotedTotal: c.QuotedTotal(),
		DepositDue:  c.DepositDue(),
		DepositOut:  c.DepositOutstanding(),
		Fee:         c.CancellationFee(),
		Allocated:   c.Allocated(),
		Unallocated: c.Unallocated(),
		Balances:    c.Balances(),
		Recon:       c.Reconcile(),
		Statement:   c.Ledger.Statement(),
		Warnings:    c.Warnings(),
		Problems:    c.Validate(),
		AdvanceNote: commission.AdvanceNote(c.Quote.Tax.Registered, c.Supply, c.Quote.Tax.Label),
	}
	out.StageLabel = out.Stage.Label()
	out.NextAction, out.Urgency = c.NextAction(asOf)
	if from, to, ok := c.DeliveryWindow(); ok {
		out.DeliveryFrom, out.DeliveryTo = from, to
	}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	if out.Problems == nil {
		out.Problems = []string{}
	}
	if out.Statement == nil {
		out.Statement = []commission.StatementRow{}
	}
	return out
}

func (s *Server) handleSettlePreview(w http.ResponseWriter, r *http.Request) {
	settlement, err := s.settlement(r)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, settlement)
}

func (s *Server) settlement(r *http.Request) (commission.Settlement, error) {
	asOf, err := asOfParam(r)
	if err != nil {
		return commission.Settlement{}, err
	}
	mode, err := modeParam(r.URL.Query().Get("mode"))
	if err != nil {
		return commission.Settlement{}, err
	}
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))

	var out commission.Settlement
	notFound := fmt.Errorf("there is no commission %q in this book", ref)
	s.store.Read(func(register *commission.Register) {
		c, ok := register.Find(ref)
		if !ok {
			return
		}
		notFound = nil
		out = c.Settle(mode, asOf)
	})
	return out, notFound
}

type splitResponse struct {
	Shares []commission.Money `json:"shares"`
	Total  commission.Money   `json:"total"`
}

// handleSplit divides the agreed price into equal shares that add back up to
// it exactly. The interface asks the Go code rather than dividing in
// JavaScript, so there is only one implementation of the rounding and it is
// the one with tests against it.
func (s *Server) handleSplit(w http.ResponseWriter, r *http.Request) {
	parts, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("parts")))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a number of parts", r.URL.Query().Get("parts")))
		return
	}
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))

	var out splitResponse
	var failure error = fmt.Errorf("there is no commission %q in this book", ref)
	s.store.Read(func(register *commission.Register) {
		c, ok := register.Find(ref)
		if !ok {
			return
		}
		out.Total = c.Total()
		out.Shares, failure = commission.SplitEvenly(out.Total, parts)
	})
	if failure != nil {
		writeError(w, http.StatusBadRequest, failure)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAgreement(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	var maker commission.Party
	var target *commission.Commission
	s.store.Read(func(register *commission.Register) {
		maker = register.Maker
		if c, ok := register.Find(ref); ok {
			copied := *c
			target = &copied
		}
	})
	if target == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("there is no commission %q in this book", ref))
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "agreement-"+safeName(target.Ref)+".txt"))
	_ = commission.AgreementSheet(w, maker, target)
}

func (s *Server) handleLedgerCSV(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	var target *commission.Commission
	s.store.Read(func(register *commission.Register) {
		if c, ok := register.Find(ref); ok {
			copied := *c
			target = &copied
		}
	})
	if target == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("there is no commission %q in this book", ref))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "ledger-"+safeName(target.Ref)+".csv"))
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the maker simply downloads it again.
	_ = commission.WriteLedgerCSV(w, target)
}

func (s *Server) handleBookCSV(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="commissions.csv"`)
	s.store.Read(func(register *commission.Register) {
		_ = commission.WriteBookCSV(w, register, asOf)
	})
}

// ---------- writes ----------

type openRequest struct {
	Buyer commission.Party `json:"buyer"`
	Scope commission.Scope `json:"scope"`
}

func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	var in openRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var ref string
	if err := s.store.Write(func(register *commission.Register) error {
		c, err := register.Open(in.Buyer, in.Scope, commission.Today())
		if err != nil {
			return err
		}
		ref = c.Ref
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"ref": ref})
}

// updateRequest changes the parts of a commission that are a document rather
// than an event: who the buyer is, what is being made, what it costs, what the
// terms are, and the dates the maker records by hand. Nothing here touches the
// ledger, which only ever grows by an entry.
type updateRequest struct {
	Ref         string                   `json:"ref"`
	Buyer       *commission.Party        `json:"buyer"`
	Scope       *commission.Scope        `json:"scope"`
	Quote       *commission.Quote        `json:"quote"`
	Deposit     *commission.DepositTerms `json:"deposit"`
	Supply      *string                  `json:"supply"`
	Currency    *string                  `json:"currency"`
	AgreedOn    *commission.Date         `json:"agreedOn"`
	StartedOn   *commission.Date         `json:"startedOn"`
	DeliveredOn *commission.Date         `json:"deliveredOn"`
	ClosedOn    *commission.Date         `json:"closedOn"`
	Notes       *string                  `json:"notes"`
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var in updateRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	asOf := commission.Today()
	var out commissionResponse
	if err := s.store.Write(func(register *commission.Register) error {
		c, ok := register.Find(in.Ref)
		if !ok {
			return fmt.Errorf("there is no commission %q in this book", in.Ref)
		}
		if in.Buyer != nil {
			if strings.TrimSpace(in.Buyer.Name) == "" {
				return fmt.Errorf("a commission needs a buyer named on it")
			}
			c.Buyer = *in.Buyer
		}
		if in.Scope != nil {
			if err := in.Scope.Validate(); err != nil {
				return err
			}
			c.Scope = *in.Scope
		}
		if in.Quote != nil {
			if err := in.Quote.Validate(); err != nil {
				return err
			}
			c.Quote = *in.Quote
		}
		if in.Deposit != nil {
			if err := in.Deposit.Validate(); err != nil {
				return err
			}
			c.Deposit = *in.Deposit
		}
		if in.Supply != nil {
			switch commission.SupplyKind(strings.TrimSpace(*in.Supply)) {
			case commission.SupplyGoods, commission.SupplyServices, commission.SupplyUnsure:
				c.Supply = commission.SupplyKind(strings.TrimSpace(*in.Supply))
			default:
				return fmt.Errorf("%q is neither a supply of goods nor of services", *in.Supply)
			}
		}
		if in.Currency != nil {
			// Changing the currency of a book that already holds money would
			// silently restate every figure on it.
			if len(c.Ledger.Entries) > 0 {
				return fmt.Errorf("%s already has entries on its ledger, so its currency cannot be changed", c.Ref)
			}
			code, err := commission.NormaliseCurrency(*in.Currency)
			if err != nil {
				return err
			}
			c.Currency = code
		}
		for _, pair := range []struct {
			in  *commission.Date
			out *commission.Date
		}{
			{in.AgreedOn, &c.AgreedOn}, {in.StartedOn, &c.StartedOn},
			{in.DeliveredOn, &c.DeliveredOn}, {in.ClosedOn, &c.ClosedOn},
		} {
			if pair.in != nil {
				*pair.out = *pair.in
			}
		}
		if in.Notes != nil {
			c.Notes = strings.TrimSpace(*in.Notes)
		}
		c.Normalise()
		out = describeCommission(c, asOf)
		return nil
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	if err := s.store.Write(func(register *commission.Register) error {
		return register.Remove(ref)
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": ref})
}

type milestoneRequest struct {
	Ref       string               `json:"ref"`
	Milestone commission.Milestone `json:"milestone"`
}

func (s *Server) handlePutMilestone(w http.ResponseWriter, r *http.Request) {
	var in milestoneRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	asOf := commission.Today()
	var out commissionResponse
	if err := s.store.Write(func(register *commission.Register) error {
		c, ok := register.Find(in.Ref)
		if !ok {
			return fmt.Errorf("there is no commission %q in this book", in.Ref)
		}
		if _, err := c.PutMilestone(in.Milestone); err != nil {
			return err
		}
		out = describeCommission(c, asOf)
		return nil
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRemoveMilestone(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	ref, id := strings.TrimSpace(query.Get("ref")), strings.TrimSpace(query.Get("id"))
	asOf := commission.Today()
	var out commissionResponse
	if err := s.store.Write(func(register *commission.Register) error {
		c, ok := register.Find(ref)
		if !ok {
			return fmt.Errorf("there is no commission %q in this book", ref)
		}
		if err := c.RemoveMilestone(id); err != nil {
			return err
		}
		out = describeCommission(c, asOf)
		return nil
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type milestoneActionRequest struct {
	Ref      string          `json:"ref"`
	ID       string          `json:"id"`
	Action   string          `json:"action"`
	PhotoRef string          `json:"photoRef"`
	By       string          `json:"by"`
	Why      string          `json:"why"`
	On       commission.Date `json:"on"`
}

func (s *Server) handleMilestoneAction(w http.ResponseWriter, r *http.Request) {
	var in milestoneActionRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	today := commission.Today()
	var out commissionResponse
	if err := s.store.Write(func(register *commission.Register) error {
		c, ok := register.Find(in.Ref)
		if !ok {
			return fmt.Errorf("there is no commission %q in this book", in.Ref)
		}
		var err error
		switch strings.ToLower(strings.TrimSpace(in.Action)) {
		case "submit":
			err = c.SubmitMilestone(in.ID, in.PhotoRef, in.On, today)
		case "approve":
			_, err = c.ApproveMilestone(in.ID, in.By, in.On, today)
		case "reject":
			err = c.RejectMilestone(in.ID, in.Why, in.On, today)
		case "reopen":
			_, err = c.ReopenMilestone(in.ID, in.Why, today)
		default:
			err = fmt.Errorf("%q is not something you can do to a milestone: submit, approve, reject or reopen", in.Action)
		}
		if err != nil {
			return err
		}
		out = describeCommission(c, today)
		return nil
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type entryRequest struct {
	Ref   string           `json:"ref"`
	Entry commission.Entry `json:"entry"`
}

func (s *Server) handleEntry(w http.ResponseWriter, r *http.Request) {
	var in entryRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	today := commission.Today()
	var out commissionResponse
	if err := s.store.Write(func(register *commission.Register) error {
		c, ok := register.Find(in.Ref)
		if !ok {
			return fmt.Errorf("there is no commission %q in this book", in.Ref)
		}
		if _, err := c.Record(in.Entry, today); err != nil {
			return err
		}
		out = describeCommission(c, today)
		return nil
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type settleRequest struct {
	Ref  string          `json:"ref"`
	Mode string          `json:"mode"`
	AsOf commission.Date `json:"asOf"`
	By   string          `json:"by"`
	Why  string          `json:"why"`
}

type settleResponse struct {
	Settlement commission.Settlement `json:"settlement"`
	Applied    []commission.Entry    `json:"applied"`
	Commission commissionResponse    `json:"commission"`
}

func (s *Server) handleSettleApply(w http.ResponseWriter, r *http.Request) {
	var in settleRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	mode, err := modeParam(in.Mode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	today := commission.Today()
	asOf := in.AsOf
	if asOf.Zero() {
		asOf = today
	}

	var out settleResponse
	if writeErr := s.store.Write(func(register *commission.Register) error {
		c, ok := register.Find(in.Ref)
		if !ok {
			return fmt.Errorf("there is no commission %q in this book", in.Ref)
		}
		var settlement commission.Settlement
		var applied []commission.Entry
		var err error
		switch mode {
		case commission.Cancellation:
			settlement, applied, err = c.Cancel(in.By, in.Why, asOf, today)
		default:
			settlement, applied, err = c.Deliver(asOf, today)
		}
		if err != nil {
			return err
		}
		if applied == nil {
			applied = []commission.Entry{}
		}
		out = settleResponse{Settlement: settlement, Applied: applied, Commission: describeCommission(c, today)}
		return nil
	}); writeErr != nil {
		writeError(w, statusFor(writeErr), writeErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type settingsRequest struct {
	Maker       *commission.Party        `json:"maker"`
	Currency    *string                  `json:"currency"`
	Tax         *commission.TaxTerms     `json:"tax"`
	Deposit     *commission.DepositTerms `json:"deposit"`
	Revisions   *int                     `json:"revisions"`
	DeliveryMin *int                     `json:"deliveryMin"`
	DeliveryMax *int                     `json:"deliveryMax"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *commission.Register) error {
		if in.Maker != nil {
			register.Maker = *in.Maker
		}
		if in.Currency != nil {
			code, err := commission.NormaliseCurrency(*in.Currency)
			if err != nil {
				return err
			}
			register.Currency = code
		}
		if in.Tax != nil {
			if err := in.Tax.Validate(); err != nil {
				return err
			}
			register.Tax = *in.Tax
		}
		if in.Deposit != nil {
			if err := in.Deposit.Validate(); err != nil {
				return err
			}
			register.DefaultDeposit = *in.Deposit
		}
		if in.Revisions != nil {
			if *in.Revisions < 0 {
				return fmt.Errorf("a negative number of revisions is not a number of revisions")
			}
			register.DefaultRevisions = *in.Revisions
		}
		if in.DeliveryMin != nil {
			register.DefaultDeliveryMin = *in.DeliveryMin
		}
		if in.DeliveryMax != nil {
			register.DefaultDeliveryMax = *in.DeliveryMax
		}
		if register.DefaultDeliveryMin < 0 || register.DefaultDeliveryMax < 0 ||
			(register.DefaultDeliveryMax > 0 && register.DefaultDeliveryMin > register.DefaultDeliveryMax) {
			return fmt.Errorf("the delivery window runs from %d weeks to %d, which is backwards",
				register.DefaultDeliveryMin, register.DefaultDeliveryMax)
		}
		register.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

// asOfParam reads the day being asked about. The interface normally leaves it
// off and gets today, but it can be set to look ahead — "what would cancelling
// on the 25th cost?" — or back.
func asOfParam(r *http.Request) (commission.Date, error) {
	raw := r.URL.Query().Get("asOf")
	if strings.TrimSpace(raw) == "" {
		return commission.Today(), nil
	}
	parsed, err := commission.ParseDate(raw)
	if err != nil {
		return commission.Date{}, err
	}
	if parsed.Zero() {
		return commission.Today(), nil
	}
	return parsed, nil
}

func modeParam(raw string) (commission.SettlementMode, error) {
	switch commission.SettlementMode(strings.ToLower(strings.TrimSpace(raw))) {
	case commission.Cancellation:
		return commission.Cancellation, nil
	case commission.FinalRelease, "":
		return commission.FinalRelease, nil
	default:
		return "", fmt.Errorf("%q is not a way of settling up: cancellation or final-release", raw)
	}
}

// statusFor keeps "there is no such commission" a 404 and everything else a
// 400, without the handlers having to decide.
func statusFor(err error) int {
	if err != nil && strings.Contains(err.Error(), "there is no commission") {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

// safeName keeps a reference typed by the maker out of a Content-Disposition
// header unaltered. Only letters, digits, hyphens and underscores survive.
func safeName(ref string) string {
	var out strings.Builder
	for _, r := range ref {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			out.WriteRune(r)
		default:
			out.WriteByte('-')
		}
	}
	if out.Len() == 0 {
		return "commission"
	}
	return out.String()
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
