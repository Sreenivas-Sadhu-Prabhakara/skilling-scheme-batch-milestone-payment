package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/skilling-scheme-batch-milestone-payment/internal/batches"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large.
const maxBodyBytes = 4 << 20 // 4 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind — in particular, none to SDMS, the Skill
// India Digital Hub or any state MIS.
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
	// tab from reading somebody's batch register.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/portfolio", s.handlePortfolio)
	s.mux.HandleFunc("GET /api/batch", s.handleBatchView)
	s.mux.HandleFunc("GET /api/reconciliation.csv", s.handleReconciliationCSV)
	s.mux.HandleFunc("GET /api/evidence.csv", s.handleEvidenceCSV)
	s.mux.HandleFunc("GET /api/payments.csv", s.handlePaymentsCSV)
	s.mux.HandleFunc("GET /api/portfolio.csv", s.handlePortfolioCSV)

	s.mux.HandleFunc("PUT /api/provider", s.handlePutProvider)
	s.mux.HandleFunc("PUT /api/profile", s.handlePutProfile)
	s.mux.HandleFunc("DELETE /api/profile", s.handleDeleteProfile)
	s.mux.HandleFunc("POST /api/profile/default", s.handleAddDefaultProfile)
	s.mux.HandleFunc("PUT /api/evidence-kind", s.handlePutEvidenceKind)
	s.mux.HandleFunc("PUT /api/batch", s.handlePutBatch)
	s.mux.HandleFunc("DELETE /api/batch", s.handleDeleteBatch)
	s.mux.HandleFunc("PUT /api/trainee", s.handlePutTrainee)
	s.mux.HandleFunc("DELETE /api/trainee", s.handleDeleteTrainee)

	// The two append-only registers. POST only: there is deliberately no PUT
	// and no DELETE here, and a correction is another POST naming the line it
	// supersedes.
	s.mux.HandleFunc("POST /api/evidence", s.handleAppendEvidence)
	s.mux.HandleFunc("POST /api/payment", s.handleAppendPayment)
}

// ---------- reads ----------

type stateResponse struct {
	Today     batches.Date              `json:"today"`
	DataFile  string                    `json:"dataFile"`
	Provider  batches.Provider          `json:"provider"`
	Profiles  []batches.SchemeProfile   `json:"profiles"`
	Catalogue []batches.EvidenceKindDef `json:"evidenceCatalogue"`
	Batches   []batches.Batch           `json:"batches"`
	Bases     []basisInfo               `json:"bases"`
	Notice    string                    `json:"notice"`
	// ProfileNotices names saved profiles that came from a since-corrected default.
	ProfileNotices []batches.ProfileNotice `json:"profileNotices"`
}

type basisInfo struct {
	Code  batches.Basis `json:"code"`
	Label string        `json:"label"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:    batches.Today(),
		DataFile: s.store.Path(),
		Notice: "This tool is not connected to SDMS, the Skill India Digital Hub or any state skill-mission MIS. " +
			"It holds the provider's own parallel record. The portal remains the system of record.",
	}
	for _, b := range batches.AllBases() {
		out.Bases = append(out.Bases, basisInfo{Code: b, Label: b.Label()})
	}
	s.store.Read(func(reg *batches.Register) {
		out.Provider = reg.Provider
		out.Profiles = append([]batches.SchemeProfile{}, reg.Profiles...)
		out.Catalogue = append([]batches.EvidenceKindDef{}, reg.Catalogue...)
		out.Batches = append([]batches.Batch{}, reg.Batches...)
		out.ProfileNotices = reg.ProfileNotices()
	})
	writeJSON(w, http.StatusOK, out)
}

type portfolioResponse struct {
	AsOf    batches.Date             `json:"asOf"`
	Batches []batches.Reconciliation `json:"batches"`
	Counts  portfolioCounts          `json:"counts"`
}

type portfolioCounts struct {
	Batches     int           `json:"batches"`
	Blockers    int           `json:"blockers"`
	Anomalies   int           `json:"anomalies"`
	Stuck       int           `json:"stuck"`
	Draft       int           `json:"draft"`
	Received    batches.Money `json:"received"`
	Expected    batches.Money `json:"expected"`
	Outstanding batches.Money `json:"outstanding"`
	Computable  bool          `json:"expectedComputable"`
	Notes       []string      `json:"notes"`
}

func (s *Server) handlePortfolio(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := portfolioResponse{AsOf: asOf, Batches: []batches.Reconciliation{}}
	var readErr error
	s.store.Read(func(reg *batches.Register) {
		recs, err := reg.Portfolio(asOf)
		if err != nil {
			readErr = err
			return
		}
		out.Batches = recs
	})
	if readErr != nil {
		writeError(w, http.StatusInternalServerError, readErr)
		return
	}

	out.Counts.Computable = true
	out.Counts.Notes = []string{}
	for _, rec := range out.Batches {
		out.Counts.Batches++
		if rec.Draft {
			out.Counts.Draft++
		}
		for _, p := range rec.Problems {
			switch p.Severity {
			case "blocker":
				out.Counts.Blockers++
			case "anomaly":
				out.Counts.Anomalies++
			}
		}
		for _, l := range rec.Milestones {
			if l.Status == batches.StatusBlocked {
				out.Counts.Stuck++
				break
			}
		}
		if !rec.ExpectedComputable {
			out.Counts.Computable = false
		}
		expected, err := batches.AddMoney(out.Counts.Expected, rec.ExpectedTotal)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		received, err := batches.AddMoney(out.Counts.Received, rec.ReceivedTotal)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		out.Counts.Expected, out.Counts.Received = expected, received
	}
	outstanding, err := batches.AddMoney(out.Counts.Expected, -out.Counts.Received)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out.Counts.Outstanding = outstanding
	if !out.Counts.Computable {
		out.Counts.Notes = append(out.Counts.Notes,
			"At least one tranche could not be computed — a share or a sanctioned cost has not been entered. "+
				"The expected and outstanding totals below are PART figures, not the whole position.")
	}
	if out.Counts.Batches == 0 {
		out.Counts.Notes = append(out.Counts.Notes,
			"There are no batches in this file yet. An empty portfolio is an empty file, not a clean bill of health.")
	}
	writeJSON(w, http.StatusOK, out)
}

type batchViewResponse struct {
	Reconciliation batches.Reconciliation  `json:"reconciliation"`
	Batch          batches.Batch           `json:"batch"`
	Evidence       []batches.EvidenceEntry `json:"evidence"`
	Payments       []batches.PaymentEntry  `json:"payments"`
	Standing       map[int]bool            `json:"standing"`
	Labels         map[string]string       `json:"kindLabels"`
}

func (s *Server) handleBatchView(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("which batch? pass ?id="))
		return
	}
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := batchViewResponse{
		Evidence: []batches.EvidenceEntry{}, Payments: []batches.PaymentEntry{},
		Standing: map[int]bool{}, Labels: map[string]string{},
	}
	var viewErr error
	s.store.Read(func(reg *batches.Register) {
		batch, ok := reg.Batch(id)
		if !ok {
			viewErr = fmt.Errorf("no batch %q in this file", id)
			return
		}
		out.Batch = batch
		rec, err := reg.Reconcile(id, asOf)
		if err != nil {
			viewErr = err
			return
		}
		out.Reconciliation = rec
		out.Evidence = reg.BatchEvidenceHistory(batch.ID)
		out.Payments = reg.BatchPaymentHistory(batch.ID)
		for _, e := range reg.EffectiveEvidence(batch.ID) {
			out.Standing[e.Seq] = true
		}
		for _, p := range reg.EffectivePayments(batch.ID) {
			out.Standing[p.Seq] = true
		}
		for _, def := range reg.Catalogue {
			out.Labels[string(def.Kind)] = def.Label
		}
	})
	if viewErr != nil {
		writeError(w, http.StatusNotFound, viewErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- exports ----------

func (s *Server) handleReconciliationCSV(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var rec batches.Reconciliation
	var recErr error
	s.store.Read(func(reg *batches.Register) { rec, recErr = reg.Reconcile(id, asOf) })
	if recErr != nil {
		writeError(w, http.StatusNotFound, recErr)
		return
	}
	// The filename carries the batch id the operator chose and nothing else:
	// no trainee identifier ever reaches a filename.
	s.sendCSV(w, "batch-reconciliation-"+safeName(id)+".csv", func(reg *batches.Register) error {
		return batches.WriteReconciliationCSV(w, reg, rec)
	})
}

func (s *Server) handleEvidenceCSV(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	s.sendCSV(w, "evidence-register-"+safeName(id)+".csv", func(reg *batches.Register) error {
		return batches.WriteEvidenceCSV(w, reg, id)
	})
}

func (s *Server) handlePaymentsCSV(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	s.sendCSV(w, "payment-register-"+safeName(id)+".csv", func(reg *batches.Register) error {
		return batches.WritePaymentsCSV(w, reg, id)
	})
}

func (s *Server) handlePortfolioCSV(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.sendCSV(w, "batch-portfolio.csv", func(reg *batches.Register) error {
		recs, err := reg.Portfolio(asOf)
		if err != nil {
			return err
		}
		return batches.WritePortfolioCSV(w, recs)
	})
}

// sendCSV writes the headers and then streams the sheet. The status line goes
// out with the first byte, so a write that fails part-way can only stop;
// nothing is lost, because an export does not touch the data file.
func (s *Server) sendCSV(w http.ResponseWriter, filename string, write func(*batches.Register) error) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	s.store.Read(func(reg *batches.Register) { _ = write(reg) })
}

// ---------- settings and the mutable parts ----------

func (s *Server) handlePutProvider(w http.ResponseWriter, r *http.Request) {
	var in batches.Provider
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *batches.Register) error {
		reg.Provider = in
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

func (s *Server) handlePutProfile(w http.ResponseWriter, r *http.Request) {
	var in batches.SchemeProfile
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved batches.SchemeProfile
	if err := s.store.Write(func(reg *batches.Register) error {
		var err error
		saved, err = reg.PutProfile(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleAddDefaultProfile copies one shipped default profile into the file.
// It never overwrites a profile the operator already has.
func (s *Server) handleAddDefaultProfile(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var saved batches.SchemeProfile
	if err := s.store.Write(func(reg *batches.Register) error {
		var err error
		saved, err = reg.AddDefaultProfile(id)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(reg *batches.Register) error { return reg.RemoveProfile(id) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handlePutEvidenceKind(w http.ResponseWriter, r *http.Request) {
	var in batches.EvidenceKindDef
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved batches.EvidenceKindDef
	if err := s.store.Write(func(reg *batches.Register) error {
		var err error
		saved, err = reg.PutEvidenceKind(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handlePutBatch(w http.ResponseWriter, r *http.Request) {
	var in batches.Batch
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved batches.Batch
	if err := s.store.Write(func(reg *batches.Register) error {
		var err error
		saved, err = reg.PutBatch(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteBatch(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(reg *batches.Register) error { return reg.RemoveBatch(id) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

type traineeRequest struct {
	BatchID string          `json:"batchId"`
	Trainee batches.Trainee `json:"trainee"`
}

func (s *Server) handlePutTrainee(w http.ResponseWriter, r *http.Request) {
	var in traineeRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved batches.Trainee
	if err := s.store.Write(func(reg *batches.Register) error {
		var err error
		saved, err = reg.PutTrainee(in.BatchID, in.Trainee)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteTrainee(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	batchID := strings.TrimSpace(query.Get("batchId"))
	traineeID := strings.TrimSpace(query.Get("traineeId"))
	if err := s.store.Write(func(reg *batches.Register) error {
		return reg.RemoveTrainee(batchID, traineeID)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": traineeID})
}

// ---------- the append-only registers ----------

func (s *Server) handleAppendEvidence(w http.ResponseWriter, r *http.Request) {
	var in batches.EvidenceEntry
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved batches.EvidenceEntry
	if err := s.store.Write(func(reg *batches.Register) error {
		var err error
		saved, err = reg.AppendEvidence(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleAppendPayment(w http.ResponseWriter, r *http.Request) {
	var in batches.PaymentEntry
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved batches.PaymentEntry
	if err := s.store.Write(func(reg *batches.Register) error {
		var err error
		saved, err = reg.AppendPayment(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

// ---------- plumbing ----------

// asOfParam reads the day being asked about. The interface normally leaves it
// off and gets today, but it can be set to a month end to reconcile as at that
// date.
func asOfParam(r *http.Request) (batches.Date, error) {
	raw := r.URL.Query().Get("asOf")
	if strings.TrimSpace(raw) == "" {
		return batches.Today(), nil
	}
	parsed, err := batches.ParseDate(raw)
	if err != nil {
		return batches.Date{}, err
	}
	if parsed.Zero() {
		return batches.Today(), nil
	}
	return parsed, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

// safeName keeps an operator-chosen id out of trouble in a Content-Disposition
// header. Batch ids are already slugs by the time they are stored, but an
// export can be asked for with any string at all.
func safeName(raw string) string {
	var out []rune
	for _, r := range strings.ToLower(raw) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return "batch"
	}
	return string(out)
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
