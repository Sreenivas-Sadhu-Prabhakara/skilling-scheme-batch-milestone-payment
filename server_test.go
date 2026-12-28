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

	"github.com/sreenivas-sadhu-prabhakara/skilling-scheme-batch-milestone-payment/internal/batches"
)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>x</title>")}}
	return NewServer(store, ui), store
}

func call(t *testing.T, s *Server, method, target string, body any) *httptest.ResponseRecorder {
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
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response was not JSON (%d): %s", rec.Code, rec.Body.String())
	}
	return out
}

// seedBatch puts a confirmed profile, a batch and two trainees in place
// through the API, the way the interface does.
func seedBatch(t *testing.T, s *Server) {
	t.Helper()
	profile := batches.SchemeProfile{
		ID: "p1", Name: "Operator's scheme", Version: "from the sanction order", Source: "sanction order 2026/14",
		Milestones: []batches.Milestone{
			{ID: "training", Name: "Training", Order: 1, ShareBasisPoints: 4000, ShareConfirmed: true,
				ShareSource: "sanction order 2026/14 clause 4", Basis: batches.BasisActive,
				Requires: []batches.Requirement{{Kind: "attendance", PerTrainee: true}}},
			{ID: "placement", Name: "Placement", Order: 2, ShareBasisPoints: 6000, ShareConfirmed: true,
				ShareSource: "sanction order 2026/14 clause 4", Basis: batches.BasisPlaced,
				Requires: []batches.Requirement{{Kind: "placement", PerTrainee: true}}},
		},
	}
	if rec := call(t, s, http.MethodPut, "/api/profile", profile); rec.Code != http.StatusOK {
		t.Fatalf("putting the profile gave %d: %s", rec.Code, rec.Body.String())
	}
	batch := batches.Batch{
		ID: "b1", Name: "Batch 1", ProfileID: "p1", JobRole: "Retail Sales Associate",
		SanctionedTrainees: 2, CostPerTrainee: 1000000, CostSource: "sanction order 2026/14", CostConfirmed: true,
	}
	if rec := call(t, s, http.MethodPut, "/api/batch", batch); rec.Code != http.StatusOK {
		t.Fatalf("putting the batch gave %d: %s", rec.Code, rec.Body.String())
	}
	for _, id := range []string{"t01", "t02"} {
		body := traineeRequest{BatchID: "b1", Trainee: batches.Trainee{ID: id}}
		if rec := call(t, s, http.MethodPut, "/api/trainee", body); rec.Code != http.StatusOK {
			t.Fatalf("putting trainee %s gave %d: %s", id, rec.Code, rec.Body.String())
		}
	}
}

func TestStateCarriesTheNotConnectedNotice(t *testing.T) {
	s, _ := newTestServer(t)
	rec := call(t, s, http.MethodGet, "/api/state", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("state gave %d", rec.Code)
	}
	out := decode[stateResponse](t, rec)
	for _, phrase := range []string{"not connected to SDMS", "system of record"} {
		if !strings.Contains(out.Notice, phrase) {
			t.Errorf("the state notice does not say %q: %s", phrase, out.Notice)
		}
	}
	if len(out.Profiles) == 0 || len(out.Catalogue) == 0 {
		t.Fatal("a fresh register came back with no starting profiles or catalogue")
	}
	for _, p := range out.Profiles {
		if len(p.UnconfirmedShares()) != len(p.Milestones) {
			t.Errorf("a shipped profile reached the interface with a pre-confirmed share: %s", p.ID)
		}
	}
	if len(out.ProfileNotices) != 0 {
		t.Errorf("a fresh register reports out-of-date profiles: %+v", out.ProfileNotices)
	}
	if out.DataFile == "" {
		t.Error("the interface was not told which file it is editing")
	}
}

func TestAnEmptyPortfolioSaysItIsEmpty(t *testing.T) {
	s, _ := newTestServer(t)
	out := decode[portfolioResponse](t, call(t, s, http.MethodGet, "/api/portfolio", nil))
	if len(out.Batches) != 0 {
		t.Fatal("batches appeared from nowhere")
	}
	if len(out.Counts.Notes) == 0 || !strings.Contains(strings.Join(out.Counts.Notes, " "), "not a clean bill of health") {
		t.Fatalf("an empty portfolio read as all clear: %+v", out.Counts)
	}
}

func TestTheWholeFlowThroughTheAPI(t *testing.T) {
	s, _ := newTestServer(t)
	seedBatch(t, s)

	// Nothing recorded: tranche 1 is stuck on attendance for both trainees.
	view := decode[batchViewResponse](t, call(t, s, http.MethodGet, "/api/batch?id=b1", nil))
	if view.Reconciliation.Milestones[0].Status != batches.StatusBlocked {
		t.Fatalf("tranche 1 was %q", view.Reconciliation.Milestones[0].Status)
	}
	if !strings.Contains(view.Reconciliation.StuckOn, "Attendance record") {
		t.Fatalf("the headline does not name the document: %q", view.Reconciliation.StuckOn)
	}

	// Record the attendance.
	for _, id := range []string{"t01", "t02"} {
		body := batches.EvidenceEntry{BatchID: "b1", TraineeID: id, Kind: "attendance",
			Reference: "office file 3", AssertedOn: batches.MustParseDate("2026-06-30")}
		if rec := call(t, s, http.MethodPost, "/api/evidence", body); rec.Code != http.StatusCreated {
			t.Fatalf("appending evidence gave %d: %s", rec.Code, rec.Body.String())
		}
	}
	view = decode[batchViewResponse](t, call(t, s, http.MethodGet, "/api/batch?id=b1", nil))
	line := view.Reconciliation.Milestones[0]
	if line.Status != batches.StatusDue || line.Expected != 800000 {
		t.Fatalf("tranche 1 was %q expecting %s, wanted due on ₹8,000", line.Status, line.Expected)
	}

	// A part payment.
	payment := batches.PaymentEntry{BatchID: "b1", MilestoneID: "training", Amount: 300000,
		Reference: "UTR1234", AssertedOn: batches.MustParseDate("2026-07-15")}
	if rec := call(t, s, http.MethodPost, "/api/payment", payment); rec.Code != http.StatusCreated {
		t.Fatalf("appending a payment gave %d: %s", rec.Code, rec.Body.String())
	}
	view = decode[batchViewResponse](t, call(t, s, http.MethodGet, "/api/batch?id=b1", nil))
	line = view.Reconciliation.Milestones[0]
	if line.Status != batches.StatusPartReceived || line.Outstanding != 500000 {
		t.Fatalf("tranche 1 was %q with %s outstanding", line.Status, line.Outstanding)
	}

	// The register is append-only: there is no PUT and no DELETE for it.
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		rec := call(t, s, method, "/api/payment", payment)
		if rec.Code != http.StatusMethodNotAllowed && rec.Code != http.StatusNotFound {
			t.Fatalf("%s /api/payment gave %d; the payment register must have no edit or delete path", method, rec.Code)
		}
	}
}

func TestABatchWithNoProfileComesBackAsABlocker(t *testing.T) {
	s, _ := newTestServer(t)
	if rec := call(t, s, http.MethodPut, "/api/batch",
		batches.Batch{ID: "b9", Name: "Unassigned batch", SanctionedTrainees: 30}); rec.Code != http.StatusOK {
		t.Fatalf("putting the batch gave %d: %s", rec.Code, rec.Body.String())
	}
	view := decode[batchViewResponse](t, call(t, s, http.MethodGet, "/api/batch?id=b9", nil))
	if view.Reconciliation.HasProfile {
		t.Fatal("a batch with no profile said it had one")
	}
	found := false
	for _, p := range view.Reconciliation.Problems {
		if p.Code == "no-scheme-profile" && p.Severity == "blocker" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no blocker for the missing profile: %+v", view.Reconciliation.Problems)
	}
}

func TestMissingAndBadRequests(t *testing.T) {
	s, _ := newTestServer(t)
	seedBatch(t, s)
	cases := []struct {
		name   string
		method string
		target string
		body   any
		status int
	}{
		{"a batch nobody has", http.MethodGet, "/api/batch?id=nope", nil, http.StatusNotFound},
		{"no batch id at all", http.MethodGet, "/api/batch", nil, http.StatusBadRequest},
		{"an as-of date that is not a date", http.MethodGet, "/api/portfolio?asOf=yesterday", nil, http.StatusBadRequest},
		{"evidence of an invented kind", http.MethodPost, "/api/evidence",
			batches.EvidenceEntry{BatchID: "b1", Kind: "invented"}, http.StatusBadRequest},
		{"a payment against a tranche that does not exist", http.MethodPost, "/api/payment",
			batches.PaymentEntry{BatchID: "b1", MilestoneID: "nope", Amount: 100}, http.StatusBadRequest},
		{"a profile with no milestones", http.MethodPut, "/api/profile",
			batches.SchemeProfile{ID: "p2", Name: "x"}, http.StatusBadRequest},
		{"deleting a profile a batch sits on", http.MethodDelete, "/api/profile?id=p1", nil, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := call(t, s, c.method, c.target, c.body)
			if rec.Code != c.status {
				t.Fatalf("got %d, wanted %d: %s", rec.Code, c.status, rec.Body.String())
			}
			if rec.Code >= 400 {
				out := decode[map[string]string](t, rec)
				if out["error"] == "" {
					t.Fatal("a failure came back with no message")
				}
			}
		})
	}
}

func TestUnknownFieldsAreRefused(t *testing.T) {
	s, _ := newTestServer(t)
	seedBatch(t, s)
	// A caller trying to set the recording stamp, or anything else the tool
	// owns, is refused rather than quietly ignored.
	req := httptest.NewRequest(http.MethodPost, "/api/evidence",
		strings.NewReader(`{"batchId":"b1","kind":"attendance","seq":99,"nonsense":true}`))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("an unknown field was accepted: %d %s", rec.Code, rec.Body.String())
	}
}

func TestExportsAreCSVWithASafeFilename(t *testing.T) {
	s, _ := newTestServer(t)
	seedBatch(t, s)
	for _, target := range []string{
		"/api/reconciliation.csv?id=b1", "/api/evidence.csv?id=b1",
		"/api/payments.csv?id=b1", "/api/portfolio.csv",
	} {
		rec := call(t, s, http.MethodGet, target, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s gave %d", target, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
			t.Errorf("%s came back as %s", target, ct)
		}
		if !strings.Contains(rec.Body.String(), "not a prescribed form") {
			t.Errorf("%s does not carry the layout notice", target)
		}
	}
	// A hostile id cannot reach the Content-Disposition header.
	rec := call(t, s, http.MethodGet, `/api/evidence.csv?id=..%2F..%2Fetc%2Fpasswd`, nil)
	if got := rec.Header().Get("Content-Disposition"); strings.Contains(got, "/") || strings.Contains(got, "..") {
		t.Fatalf("a path reached the download filename: %s", got)
	}
}

func TestSecurityHeadersAndStaticUI(t *testing.T) {
	s, _ := newTestServer(t)
	rec := call(t, s, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("the interface gave %d", rec.Code)
	}
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s was %q, wanted %q", header, got, want)
		}
	}
}

func TestEverythingSurvivesAReopen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("x")}}
	s := NewServer(store, ui)
	seedBatch(t, s)
	if rec := call(t, s, http.MethodPost, "/api/payment",
		batches.PaymentEntry{BatchID: "b1", MilestoneID: "training", Amount: 300000, Reference: "UTR1"}); rec.Code != http.StatusCreated {
		t.Fatalf("appending gave %d", rec.Code)
	}

	// The file is owner-only and holds integer paise.
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the data file is mode %o", info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"amount": 300000`) {
		t.Errorf("the amount was not stored as integer paise:\n%s", raw)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s2 := NewServer(reopened, ui)
	view := decode[batchViewResponse](t, call(t, s2, http.MethodGet, "/api/batch?id=b1", nil))
	if view.Reconciliation.ReceivedTotal != 300000 {
		t.Fatalf("after a reopen the received total was %s", view.Reconciliation.ReceivedTotal)
	}
}

// A file saved before the PMKVY 4.0 correction opens, is told which saved
// profile is out of date, and takes the corrected profile in one action that
// changes nothing else.
func TestAnOldFileIsToldAndCanTakeThePMKVY4ProfileInOneAction(t *testing.T) {
	reg := batches.New()
	var kept []batches.SchemeProfile
	for _, p := range reg.Profiles {
		if p.ID == batches.PMKVY4ProfileID {
			continue
		}
		if p.ID == "pmkvy-stt-template" {
			p.Name = "PMKVY Short Term Training — tranche template"
		}
		kept = append(kept, p)
	}
	reg.Profiles = kept
	raw, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "old.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(store, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>x</title>")}})

	st := decode[stateResponse](t, call(t, s, http.MethodGet, "/api/state", nil))
	if len(st.ProfileNotices) != 1 || st.ProfileNotices[0].CanAdopt != batches.PMKVY4ProfileID {
		t.Fatalf("the old file was not told about its out-of-date profile: %+v", st.ProfileNotices)
	}
	if rec := call(t, s, http.MethodPost, "/api/profile/default?id="+batches.PMKVY4ProfileID, nil); rec.Code != http.StatusOK {
		t.Fatalf("adopting gave %d: %s", rec.Code, rec.Body.String())
	}
	if rec := call(t, s, http.MethodPost, "/api/profile/default?id="+batches.PMKVY4ProfileID, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("adopting twice must be refused, gave %d", rec.Code)
	}
	st = decode[stateResponse](t, call(t, s, http.MethodGet, "/api/state", nil))
	if len(st.ProfileNotices) != 1 || st.ProfileNotices[0].CanAdopt != "" {
		t.Errorf("after adopting, the button should go: %+v", st.ProfileNotices)
	}
	saved, _ := os.ReadFile(path)
	if !strings.Contains(string(saved), `"pmkvy4-stt"`) || !strings.Contains(string(saved), "PMKVY Short Term Training — tranche template") {
		t.Error("the file should hold the new profile and still hold the old one unchanged")
	}
}
