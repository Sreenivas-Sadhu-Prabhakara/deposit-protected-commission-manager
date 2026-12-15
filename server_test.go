package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/deposit-protected-commission-manager/internal/commission"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "book.json"))
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(store, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>")}})
}

// call makes a request and returns the status and the decoded body. Every API
// response is JSON, so a test that gets HTML back has found a routing bug.
func call(t *testing.T, s *Server, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	request := httptest.NewRequest(method, path, reader)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	s.ServeHTTP(recorder, request)

	var decoded map[string]any
	if ct := recorder.Header().Get("Content-Type"); strings.Contains(ct, "application/json") {
		if err := json.Unmarshal(recorder.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("%s %s returned unreadable JSON: %v\n%s", method, path, err, recorder.Body.String())
		}
	}
	return recorder.Code, decoded
}

func mustCall(t *testing.T, s *Server, method, path string, body any) map[string]any {
	t.Helper()
	status, decoded := call(t, s, method, path, body)
	if status != http.StatusOK {
		t.Fatalf("%s %s = %d: %v", method, path, status, decoded["error"])
	}
	return decoded
}

func money(t *testing.T, payload map[string]any, path ...string) commission.Money {
	t.Helper()
	var current any = payload
	for _, key := range path {
		asMap, ok := current.(map[string]any)
		if !ok {
			t.Fatalf("%v is not an object at %q", path, key)
		}
		current = asMap[key]
	}
	text, ok := current.(string)
	if !ok {
		t.Fatalf("%v is %T, not an amount string", path, current)
	}
	return commission.MustParseMoney(text)
}

// openOne walks the whole happy path through the API and returns the server
// with one commission on it, mid-flight.
func openOne(t *testing.T, s *Server) string {
	t.Helper()
	opened := mustCall(t, s, "POST", "/api/commission", map[string]any{
		"buyer": map[string]any{"name": "Lakshmi Iyer", "contact": "+91 98xxxxxx12"},
		"scope": map[string]any{"title": "Hand-woven Kanjivaram, nine yards"},
	})
	ref, _ := opened["ref"].(string)
	if ref == "" {
		t.Fatalf("opening a commission returned no reference: %v", opened)
	}
	mustCall(t, s, "PUT", "/api/commission", map[string]any{
		"ref":      ref,
		"agreedOn": "2027-03-01",
		"supply":   "goods",
		"quote": map[string]any{
			"lines": []map[string]any{
				{"kind": "work", "what": "Weaving, 40 days", "quantity": 1, "unitPrice": "48000"},
				{"kind": "material", "what": "Mulberry silk", "quantity": 9, "unitPrice": "1850"},
			},
		},
		"deposit": map[string]any{
			"mode": "percent", "rateBps": 3000, "policy": "capped-fee", "feeBps": 1000,
			"dueBefore": "before any silk is cut",
		},
	})
	return ref
}

func TestAPIHappyPath(t *testing.T) {
	s := newTestServer(t)
	ref := openOne(t, s)

	// The price is the quote: 48000 + 9 x 1850 = 64650, no tax.
	got := mustCall(t, s, "GET", "/api/commission?ref="+ref, nil)
	if price := money(t, got, "price"); price != commission.MustParseMoney("64650") {
		t.Fatalf("price = %s, want 64650", price)
	}
	if due := money(t, got, "depositDue"); due != commission.MustParseMoney("19395") {
		t.Errorf("deposit due = %s, want 19395 (30%% of 64650)", due)
	}

	// The deposit arrives.
	got = mustCall(t, s, "POST", "/api/entry", map[string]any{
		"ref": ref,
		"entry": map[string]any{
			"kind": "deposit-received", "amount": "19395", "method": "upi",
			"reference": "412233445566", "on": "2027-03-02",
		},
	})
	if held := money(t, got, "balances", "depositHeld"); held != commission.MustParseMoney("19395") {
		t.Errorf("deposit held = %s, want 19395", held)
	}
	if money(t, got, "balances", "earned") != 0 {
		t.Error("a deposit must not be earned the moment it arrives")
	}

	// Three milestones split evenly, from the Go splitter.
	split := mustCall(t, s, "GET", "/api/split?ref="+ref+"&parts=3", nil)
	shares, ok := split["shares"].([]any)
	if !ok || len(shares) != 3 {
		t.Fatalf("split returned %v", split)
	}
	var sum commission.Money
	for i, share := range shares {
		amount := commission.MustParseMoney(share.(string))
		sum += amount
		mustCall(t, s, "PUT", "/api/milestone", map[string]any{
			"ref": ref,
			"milestone": map[string]any{
				"name": []string{"Design approved", "Loom warped", "Body woven"}[i],
				"what": "Photograph of this stage", "share": share.(string),
			},
		})
	}
	if sum != commission.MustParseMoney("64650") {
		t.Errorf("the three shares add to %s, not the price", sum)
	}

	// Approving before submitting is refused.
	status, errBody := call(t, s, "POST", "/api/milestone/action", map[string]any{
		"ref": ref, "id": "m1", "action": "approve", "by": "Lakshmi Iyer",
	})
	if status != http.StatusBadRequest || !strings.Contains(errBody["error"].(string), "not been submitted") {
		t.Fatalf("approving an unsubmitted milestone returned %d: %v", status, errBody)
	}

	mustCall(t, s, "POST", "/api/milestone/action", map[string]any{
		"ref": ref, "id": "m1", "action": "submit", "photoRef": "commissions/C-001/design.jpg",
	})
	got = mustCall(t, s, "POST", "/api/milestone/action", map[string]any{
		"ref": ref, "id": "m1", "action": "approve", "by": "Lakshmi Iyer", "on": "2027-03-09",
	})
	if earned := money(t, got, "balances", "earned"); earned != commission.MustParseMoney("21550") {
		t.Errorf("earned after one approval = %s, want 21550", earned)
	}
	if payable := money(t, got, "balances", "payableByBuyer"); payable != commission.MustParseMoney("21550") {
		t.Errorf("payable = %s, want 21550 until the deposit is applied", payable)
	}

	// Applying the deposit to the approved work closes most of it.
	got = mustCall(t, s, "POST", "/api/entry", map[string]any{
		"ref":   ref,
		"entry": map[string]any{"kind": "deposit-applied", "amount": "19395", "on": "2027-03-09"},
	})
	if held := money(t, got, "balances", "depositHeld"); held != 0 {
		t.Errorf("deposit held = %s, want 0", held)
	}
	if payable := money(t, got, "balances", "payableByBuyer"); payable != commission.MustParseMoney("2155") {
		t.Errorf("payable = %s, want 2155", payable)
	}

	// The reconciliation must balance at every point.
	recon, _ := got["reconciliation"].(map[string]any)
	if balanced, _ := recon["balanced"].(bool); !balanced {
		t.Errorf("the ledger does not reconcile: %v", recon["difference"])
	}
	if problems, _ := got["problems"].([]any); len(problems) > 0 {
		t.Errorf("the commission reports problems: %v", problems)
	}
}

func TestAPIRefusesOverdrawsWithAReadableMessage(t *testing.T) {
	s := newTestServer(t)
	ref := openOne(t, s)
	mustCall(t, s, "POST", "/api/entry", map[string]any{
		"ref":   ref,
		"entry": map[string]any{"kind": "deposit-received", "amount": "5000", "method": "cash"},
	})
	status, body := call(t, s, "POST", "/api/entry", map[string]any{
		"ref":   ref,
		"entry": map[string]any{"kind": "deposit-refunded", "amount": "6000", "method": "cash"},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", status)
	}
	message, _ := body["error"].(string)
	if !strings.Contains(message, "deposit held on trust") || !strings.Contains(message, "₹1,000.00") {
		t.Errorf("the refusal should name the balance and the shortfall, got %q", message)
	}
	// Nothing was recorded.
	got := mustCall(t, s, "GET", "/api/commission?ref="+ref, nil)
	if held := money(t, got, "balances", "depositHeld"); held != commission.MustParseMoney("5000") {
		t.Errorf("the refused refund changed the ledger: deposit held = %s", held)
	}
}

func TestAPICancellationPreviewThenApply(t *testing.T) {
	s := newTestServer(t)
	ref := openOne(t, s)
	mustCall(t, s, "POST", "/api/entry", map[string]any{
		"ref":   ref,
		"entry": map[string]any{"kind": "deposit-received", "amount": "19395", "method": "upi", "reference": "1"},
	})

	preview := mustCall(t, s, "GET", "/api/settle?ref="+ref+"&mode=cancellation", nil)
	// 10% of 64650 is 6465, forfeited; the rest of the deposit comes back.
	if got := money(t, preview, "depositForfeited"); got != commission.MustParseMoney("6465") {
		t.Errorf("forfeited = %s, want 6465", got)
	}
	if got := money(t, preview, "depositRefunded"); got != commission.MustParseMoney("12930") {
		t.Errorf("refunded = %s, want 12930", got)
	}
	// Previewing changed nothing.
	after := mustCall(t, s, "GET", "/api/commission?ref="+ref, nil)
	if held := money(t, after, "balances", "depositHeld"); held != commission.MustParseMoney("19395") {
		t.Errorf("previewing a cancellation moved money: deposit held = %s", held)
	}

	// Cancelling without a reason is refused.
	if status, _ := call(t, s, "POST", "/api/settle", map[string]any{
		"ref": ref, "mode": "cancellation",
	}); status != http.StatusBadRequest {
		t.Errorf("cancelling with no reason returned %d, want 400", status)
	}

	applied := mustCall(t, s, "POST", "/api/settle", map[string]any{
		"ref": ref, "mode": "cancellation", "by": "Lakshmi Iyer", "why": "moving abroad",
	})
	entries, _ := applied["applied"].([]any)
	if len(entries) != 2 {
		t.Errorf("applying the cancellation added %d entries, want 2", len(entries))
	}
	final, _ := applied["commission"].(map[string]any)
	if stage, _ := final["stage"].(string); stage != "cancelled" {
		t.Errorf("stage = %q, want cancelled", stage)
	}
	if held := money(t, final, "balances", "depositHeld"); held != 0 {
		t.Errorf("deposit held after cancelling = %s, want 0", held)
	}
	if earned := money(t, final, "balances", "earned"); earned != commission.MustParseMoney("6465") {
		t.Errorf("earned after cancelling = %s, want the 6465 fee", earned)
	}
}

func TestAPIRejectsNonsense(t *testing.T) {
	s := newTestServer(t)
	ref := openOne(t, s)
	cases := []struct {
		name   string
		method string
		path   string
		body   any
		status int
	}{
		{"a commission that is not there", "GET", "/api/commission?ref=C-999", nil, http.StatusNotFound},
		{"a settlement for a commission that is not there", "GET", "/api/settle?ref=C-999", nil, http.StatusNotFound},
		{"an unknown way of settling", "GET", "/api/settle?ref=" + ref + "&mode=forget-about-it", nil, http.StatusBadRequest},
		{"a date that is not a date", "GET", "/api/board?asOf=2027-02-30", nil, http.StatusBadRequest},
		{"a commission with no buyer", "POST", "/api/commission",
			map[string]any{"buyer": map[string]any{}, "scope": map[string]any{"title": "A thing"}}, http.StatusBadRequest},
		{"a commission with no title", "POST", "/api/commission",
			map[string]any{"buyer": map[string]any{"name": "Someone"}, "scope": map[string]any{}}, http.StatusBadRequest},
		{"a field the API does not know", "PUT", "/api/commission",
			map[string]any{"ref": ref, "discount": "lots"}, http.StatusBadRequest},
		{"an unknown milestone action", "POST", "/api/milestone/action",
			map[string]any{"ref": ref, "id": "m1", "action": "bless"}, http.StatusBadRequest},
		{"a negative quantity on a quote line", "PUT", "/api/commission",
			map[string]any{"ref": ref, "quote": map[string]any{"lines": []map[string]any{
				{"what": "Silk", "quantity": -2, "unitPrice": "100"}}}}, http.StatusBadRequest},
		{"a tax rate over a hundred per cent", "PUT", "/api/settings",
			map[string]any{"tax": map[string]any{"registered": true, "label": "GST", "rateBps": 12000}}, http.StatusBadRequest},
		{"an amount with three decimal places", "POST", "/api/entry",
			map[string]any{"ref": ref, "entry": map[string]any{"kind": "deposit-received", "amount": "100.005", "method": "cash"}},
			http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body := call(t, s, tc.method, tc.path, tc.body)
			if status != tc.status {
				t.Fatalf("status = %d, want %d (%v)", status, tc.status, body)
			}
			if message, _ := body["error"].(string); message == "" {
				t.Error("a refusal with no message in it")
			}
		})
	}
}

func TestCurrencyCannotChangeOnceMoneyIsOnTheLedger(t *testing.T) {
	s := newTestServer(t)
	ref := openOne(t, s)
	mustCall(t, s, "PUT", "/api/commission", map[string]any{"ref": ref, "currency": "PHP"})
	mustCall(t, s, "POST", "/api/entry", map[string]any{
		"ref":   ref,
		"entry": map[string]any{"kind": "deposit-received", "amount": "1000", "method": "gcash", "reference": "GC-1"},
	})
	status, body := call(t, s, "PUT", "/api/commission", map[string]any{"ref": ref, "currency": "INR"})
	if status != http.StatusBadRequest || !strings.Contains(body["error"].(string), "cannot be changed") {
		t.Fatalf("changing the currency of a book with entries returned %d: %v", status, body)
	}
}

func TestExportsAndTheBoard(t *testing.T) {
	s := newTestServer(t)
	ref := openOne(t, s)
	mustCall(t, s, "POST", "/api/entry", map[string]any{
		"ref":   ref,
		"entry": map[string]any{"kind": "deposit-received", "amount": "19395", "method": "upi", "reference": "412233445566"},
	})

	board := mustCall(t, s, "GET", "/api/board", nil)
	rows, _ := board["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("board has %d rows, want 1", len(rows))
	}
	if held := money(t, board, "totals", "depositHeld"); held != commission.MustParseMoney("19395") {
		t.Errorf("total deposit held = %s, want 19395", held)
	}

	for _, path := range []string{"/api/ledger.csv?ref=" + ref, "/api/book.csv", "/api/agreement.txt?ref=" + ref} {
		recorder := httptest.NewRecorder()
		s.ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		if recorder.Code != http.StatusOK {
			t.Errorf("GET %s = %d", path, recorder.Code)
			continue
		}
		if recorder.Body.Len() == 0 {
			t.Errorf("GET %s returned nothing", path)
		}
		if disposition := recorder.Header().Get("Content-Disposition"); !strings.Contains(disposition, "attachment") {
			t.Errorf("GET %s should be a download, got %q", path, disposition)
		}
	}

	sheet := httptest.NewRecorder()
	s.ServeHTTP(sheet, httptest.NewRequest("GET", "/api/agreement.txt?ref="+ref, nil))
	if !strings.Contains(sheet.Body.String(), "MOVES NO MONEY") {
		t.Error("the agreement sheet should say the tool moves no money")
	}
}

func TestStateCarriesTheRulesAndTheOptions(t *testing.T) {
	s := newTestServer(t)
	state := mustCall(t, s, "GET", "/api/state", nil)
	rules, _ := state["rules"].([]any)
	if len(rules) < 8 {
		t.Errorf("state carries %d rules, want the full list", len(rules))
	}
	instruments := ""
	for _, raw := range rules {
		rule, _ := raw.(map[string]any)
		instruments += rule["instrument"].(string) + " | "
	}
	for _, want := range []string{"section 31(3)(d)", "section 74", "article 1229", "Republic Act No. 11976"} {
		if !strings.Contains(instruments, want) {
			t.Errorf("the rules do not cite %q", want)
		}
	}
	for _, key := range []string{"kinds", "methods", "policies", "lineKinds"} {
		if list, _ := state[key].([]any); len(list) == 0 {
			t.Errorf("state carries no %s", key)
		}
	}
}

func TestStoreSurvivesARestartExactly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.json")

	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(store, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("x")}})
	ref := openOne(t, s)
	mustCall(t, s, "POST", "/api/entry", map[string]any{
		"ref":   ref,
		"entry": map[string]any{"kind": "deposit-received", "amount": "19395.07", "method": "upi", "reference": "1"},
	})
	before := mustCall(t, s, "GET", "/api/commission?ref="+ref, nil)

	// The file is only written when something is saved.
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the data file was not written: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the data file is mode %04o, want 0600: it holds somebody's customer list", mode)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s2 := NewServer(reopened, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("x")}})
	after := mustCall(t, s2, "GET", "/api/commission?ref="+ref, nil)

	if money(t, before, "balances", "depositHeld") != money(t, after, "balances", "depositHeld") {
		t.Error("the deposit held changed across a restart")
	}
	if money(t, before, "price") != money(t, after, "price") {
		t.Error("the price changed across a restart")
	}
	if len(reopened.Problems()) != 0 {
		t.Errorf("a file this tool wrote itself reports problems: %v", reopened.Problems())
	}
}

func TestStoreReportsADamagedFileWithoutRepairingIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	// A ledger refunding more than was ever deposited: a file no version of
	// this tool could have written.
	damaged := `{
      "currency": "INR",
      "commissions": [{
        "ref": "C-001",
        "buyer": {"name": "Lakshmi Iyer"},
        "currency": "INR",
        "scope": {"title": "Kanjivaram"},
        "quote": {"lines": [{"kind":"work","what":"Weaving","quantity":1,"unitPrice":"10000"}]},
        "ledger": {"entries": [
          {"id":"e1","kind":"deposit-received","amount":"1000","on":"2027-03-01"},
          {"id":"e2","kind":"deposit-refunded","amount":"5000","on":"2027-03-02"}
        ]}
      }]
    }`
	if err := os.WriteFile(path, []byte(damaged), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("a damaged file should load and be reported, not refuse to open: %v", err)
	}
	problems := store.Problems()
	if len(problems["C-001"]) == 0 {
		t.Fatalf("the damaged ledger was not reported: %v", problems)
	}
	// The entries are untouched: the tool never rewrites somebody's ledger to
	// make it add up.
	store.Read(func(r *commission.Register) {
		c, ok := r.Find("C-001")
		if !ok {
			t.Fatal("the commission was dropped")
		}
		if len(c.Ledger.Entries) != 2 {
			t.Errorf("the ledger has %d entries; nothing should have been removed", len(c.Ledger.Entries))
		}
		if c.Ledger.Entries[1].Amount != commission.MustParseMoney("5000") {
			t.Error("an entry's amount was altered")
		}
	})
}

func TestBadJSONIsRefusedRatherThanLosingTheBook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a file that is not JSON should stop the tool rather than be silently replaced")
	}
}

func TestSecurityHeadersAreSet(t *testing.T) {
	s := newTestServer(t)
	recorder := httptest.NewRecorder()
	s.ServeHTTP(recorder, httptest.NewRequest("GET", "/api/state", nil))
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := recorder.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}
