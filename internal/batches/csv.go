package batches

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// This is the ONE file that defines the layout of every sheet this tool
// writes. There is no other export format anywhere in the tool.
//
// ─────────────────────────────────────────────────────────────────────────────
// THESE LAYOUTS ARE THIS TOOL'S OWN. THEY ARE NOT A PRESCRIBED FORM.
// ─────────────────────────────────────────────────────────────────────────────
//
// No claim format, utilisation certificate layout or MIS upload template from
// PMKVY, the Skill India Digital Hub / SDMS or any state skill mission is
// reproduced here, and none is implied. These are working sheets for the
// provider's own review and for an internal file — a column order this tool
// invented because something had to come first. Check whatever your funder
// actually prescribes before you submit anything, and do not treat a sheet
// from here as a filing.
//
// Every sheet carries that statement in its own first lines, so a sheet that
// has been emailed on still says what it is.

// LayoutNotice is the banner every sheet opens with.
const LayoutNotice = "THIS TOOL'S OWN WORKING LAYOUT — not a prescribed form. " +
	"Not connected to SDMS, the Skill India Digital Hub or any state MIS. " +
	"The portal remains the system of record. Check the format your funder prescribes before submitting anything."

// DraftNotice is added when any figure the sheet rests on is unconfirmed.
const DraftNotice = "DRAFT — one or more figures on this sheet have not been confirmed against a scheme document. Do not submit."

// WriteReconciliationCSV writes one batch's reconciliation as a sheet.
func WriteReconciliationCSV(w io.Writer, r *Register, rec Reconciliation) error {
	out := csv.NewWriter(w)
	status := "FINAL on this tool's figures"
	if rec.Draft {
		status = "DRAFT"
	}

	rows := [][]string{
		{"Skilling-scheme batch milestone and payment reconciliation"},
		{LayoutNotice},
		{"Status", status},
	}
	if rec.Draft {
		rows = append(rows, []string{DraftNotice})
		for _, reason := range rec.DraftReason {
			rows = append(rows, []string{"Draft because", reason})
		}
	}
	rows = append(rows,
		[]string{"Provider", r.Provider.Name},
		[]string{"Centre", r.Provider.Centre},
		[]string{"Batch", rec.BatchID, rec.BatchName},
		[]string{"Scheme profile", rec.ProfileName, rec.ProfileVer},
		[]string{"Scheme source (as the operator recorded it)", rec.ProfileSrc},
		[]string{"As of", rec.AsOf.String()},
		[]string{"Amounts in", "rupees, two decimal places; held internally as whole paise"},
		[]string{},
		[]string{"Population", "sanctioned", "enrolled", "dropped out", "active", "certified", "placed"},
		[]string{"",
			strconv.Itoa(rec.Population.Sanctioned), strconv.Itoa(rec.Population.Enrolled),
			strconv.Itoa(rec.Population.DroppedOut), strconv.Itoa(rec.Population.Active),
			strconv.Itoa(rec.Population.Certified), strconv.Itoa(rec.Population.Placed)},
		[]string{},
	)

	if len(rec.Problems) > 0 {
		rows = append(rows, []string{"Problems found", "severity", "detail"})
		for _, p := range rec.Problems {
			rows = append(rows, []string{p.Code, p.Severity, p.Message})
		}
		rows = append(rows, []string{})
	} else {
		rows = append(rows, []string{"Problems found", "none by the checks this tool runs — which are only the checks this tool runs"}, []string{})
	}

	if !rec.HasProfile {
		rows = append(rows, []string{"NO SCHEME PROFILE", "This batch has no scheme profile, so no tranche can be computed. This sheet does NOT say nothing is due."})
		return flush(out, rows)
	}

	rows = append(rows, []string{
		"Tranche", "share", "share confirmed", "share source", "paid on", "count",
		"expected", "received", "outstanding", "status", "evidence held", "still missing", "diagnosis",
	})
	for _, l := range rec.Milestones {
		expected, outstanding := l.Expected.String(), l.Outstanding.String()
		if !l.ExpectedKnown {
			expected, outstanding = "NOT COMPUTABLE", "NOT COMPUTABLE"
		}
		rows = append(rows, []string{
			l.Name, l.SharePercent, yesNo(l.ShareConfirmed), l.ShareSource,
			l.BasisLabel, strconv.Itoa(l.BasisCount),
			expected, l.Received.String(), outstanding,
			l.Status.Label(), strings.Join(l.Held, "; "), describeMissing(l.Missing), l.Diagnosis,
		})
	}

	expectedTotal := rec.ExpectedTotal.String()
	outstandingTotal := rec.OutstandingTotal.String()
	if !rec.ExpectedComputable {
		expectedTotal = "PART ONLY (" + rec.ExpectedTotal.String() + ") — at least one tranche could not be computed"
		outstandingTotal = "NOT COMPUTABLE"
	}
	rows = append(rows,
		[]string{},
		[]string{"Expected total", expectedTotal},
		[]string{"Received total", rec.ReceivedTotal.String()},
		[]string{"Of which not attributed to a tranche", rec.Unattributed.String()},
		[]string{"Outstanding", outstandingTotal},
		[]string{"Headline", rec.StuckOn},
	)
	return flush(out, rows)
}

// WriteEvidenceCSV writes the whole evidence register for a batch, corrections
// and withdrawals included, so the chain is auditable outside the tool.
func WriteEvidenceCSV(w io.Writer, r *Register, batchID string) error {
	out := csv.NewWriter(w)
	rows := [][]string{
		{"Evidence register (append-only)"},
		{LayoutNotice},
		{"Batch", batchID},
		{},
		{"seq", "trainee", "document kind", "label", "date on the document", "recorded at (UTC)", "recorded by", "reference", "supersedes", "withdrawn", "reason", "standing", "note"},
	}
	standing := map[int]bool{}
	for _, e := range r.EffectiveEvidence(batchID) {
		standing[e.Seq] = true
	}
	for _, e := range r.BatchEvidenceHistory(batchID) {
		rows = append(rows, []string{
			strconv.Itoa(e.Seq), e.TraineeID, string(e.Kind), r.KindLabel(e.Kind),
			e.AssertedOn.String(), e.RecordedAt.Format("2006-01-02T15:04:05Z"), e.RecordedBy,
			e.Reference, supersedesCell(e.Supersedes), yesNo(e.Void), e.Reason,
			yesNo(standing[e.Seq]), e.Note,
		})
	}
	return flush(out, rows)
}

// WritePaymentsCSV writes the whole payment register for a batch.
func WritePaymentsCSV(w io.Writer, r *Register, batchID string) error {
	out := csv.NewWriter(w)
	rows := [][]string{
		{"Payment register (append-only; balances are derived by replaying these lines)"},
		{LayoutNotice},
		{"Batch", batchID},
		{"Amounts in", "rupees, two decimal places; held internally as whole paise; a negative amount is a recovery"},
		{},
		{"seq", "tranche", "amount", "value date on the advice", "recorded at (UTC)", "recorded by", "reference", "supersedes", "withdrawn", "reason", "standing", "note"},
	}
	standing := map[int]bool{}
	for _, p := range r.EffectivePayments(batchID) {
		standing[p.Seq] = true
	}
	for _, p := range r.BatchPaymentHistory(batchID) {
		tranche := p.MilestoneID
		if tranche == "" {
			tranche = "(not attributed)"
		}
		rows = append(rows, []string{
			strconv.Itoa(p.Seq), tranche, p.Amount.String(),
			p.AssertedOn.String(), p.RecordedAt.Format("2006-01-02T15:04:05Z"), p.RecordedBy,
			p.Reference, supersedesCell(p.Supersedes), yesNo(p.Void), p.Reason,
			yesNo(standing[p.Seq]), p.Note,
		})
	}
	return flush(out, rows)
}

// WritePortfolioCSV writes one line per batch: the stuck-tranche summary a
// head office reads.
func WritePortfolioCSV(w io.Writer, recs []Reconciliation) error {
	out := csv.NewWriter(w)
	rows := [][]string{
		{"Batch portfolio — what each batch is stuck on"},
		{LayoutNotice},
		{},
		{"batch", "name", "scheme profile", "draft", "problems", "expected", "expected computable", "received", "outstanding", "stuck on"},
	}
	for _, rec := range recs {
		anomalies, blockers := 0, 0
		for _, p := range rec.Problems {
			switch p.Severity {
			case "anomaly":
				anomalies++
			case "blocker":
				blockers++
			}
		}
		outstanding := rec.OutstandingTotal.String()
		if !rec.ExpectedComputable {
			outstanding = "NOT COMPUTABLE"
		}
		rows = append(rows, []string{
			rec.BatchID, rec.BatchName, rec.ProfileName, yesNo(rec.Draft),
			fmt.Sprintf("%d blocker(s), %d anomaly(ies), %d total", blockers, anomalies, len(rec.Problems)),
			rec.ExpectedTotal.String(), yesNo(rec.ExpectedComputable),
			rec.ReceivedTotal.String(), outstanding, rec.StuckOn,
		})
	}
	return flush(out, rows)
}

func flush(out *csv.Writer, rows [][]string) error {
	if err := out.WriteAll(rows); err != nil {
		return err
	}
	out.Flush()
	return out.Error()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func supersedesCell(seq int) string {
	if seq == 0 {
		return ""
	}
	return strconv.Itoa(seq)
}
