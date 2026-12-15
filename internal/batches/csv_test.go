package batches

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
)

func readSheet(t *testing.T, raw string) [][]string {
	t.Helper()
	reader := csv.NewReader(strings.NewReader(raw))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatalf("the sheet this tool wrote does not parse as CSV: %v", err)
	}
	return rows
}

func TestEverySheetCarriesTheLayoutNotice(t *testing.T) {
	r := fixture(t, 2)
	fullTrainingEvidence(t, r)
	mustPayment(t, r, "training", 1080000)
	rec, err := r.Reconcile("b1", Date{})
	if err != nil {
		t.Fatal(err)
	}
	portfolio, err := r.Portfolio(Date{})
	if err != nil {
		t.Fatal(err)
	}

	sheets := map[string]func(*bytes.Buffer) error{
		"reconciliation": func(b *bytes.Buffer) error { return WriteReconciliationCSV(b, r, rec) },
		"evidence":       func(b *bytes.Buffer) error { return WriteEvidenceCSV(b, r, "b1") },
		"payments":       func(b *bytes.Buffer) error { return WritePaymentsCSV(b, r, "b1") },
		"portfolio":      func(b *bytes.Buffer) error { return WritePortfolioCSV(b, portfolio) },
	}
	for name, write := range sheets {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := write(&buf); err != nil {
				t.Fatal(err)
			}
			readSheet(t, buf.String())
			text := buf.String()
			for _, phrase := range []string{"not a prescribed form", "Not connected to SDMS", "system of record"} {
				if !strings.Contains(text, phrase) {
					t.Errorf("the %s sheet does not say %q", name, phrase)
				}
			}
		})
	}
}

func TestADraftSheetSaysSoAtTheTop(t *testing.T) {
	r := fixture(t, 2)
	profile := confirmedProfile()
	profile.Milestones[2].ShareConfirmed = false
	r.Profiles = []SchemeProfile{profile}
	fullTrainingEvidence(t, r)
	rec, err := r.Reconcile("b1", Date{})
	if err != nil {
		t.Fatal(err)
	}
	if !rec.Draft {
		t.Fatal("the fixture was supposed to be draft")
	}
	var buf bytes.Buffer
	if err := WriteReconciliationCSV(&buf, r, rec); err != nil {
		t.Fatal(err)
	}
	rows := readSheet(t, buf.String())
	found := false
	for i, row := range rows {
		if i > 8 {
			break
		}
		if strings.Contains(strings.Join(row, " "), "DRAFT") {
			found = true
		}
	}
	if !found {
		t.Fatalf("a draft sheet did not say DRAFT in its first lines:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "Placement") {
		t.Fatal("the draft reason does not name the unconfirmed tranche")
	}
}

func TestASheetWithNoProfileRefusesToLookEmpty(t *testing.T) {
	freezeClock(t)
	r := New()
	r.Profiles = []SchemeProfile{}
	if _, err := r.PutBatch(Batch{ID: "b1", Name: "Batch 1", SanctionedTrainees: 10}); err != nil {
		t.Fatal(err)
	}
	rec, err := r.Reconcile("b1", Date{})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteReconciliationCSV(&buf, r, rec); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	if !strings.Contains(text, "NO SCHEME PROFILE") {
		t.Fatalf("the sheet does not shout about the missing profile:\n%s", text)
	}
	if !strings.Contains(text, "does NOT say nothing is due") {
		t.Fatalf("the sheet does not guard against being read as nothing due:\n%s", text)
	}
}

func TestAnUncomputableTrancheIsNotWrittenAsNought(t *testing.T) {
	r := fixture(t, 2)
	profile := confirmedProfile()
	profile.Milestones[0].ShareBasisPoints = 0
	r.Profiles = []SchemeProfile{profile}
	fullTrainingEvidence(t, r)
	rec, err := r.Reconcile("b1", Date{})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteReconciliationCSV(&buf, r, rec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "NOT COMPUTABLE") {
		t.Fatalf("a tranche with no share was written as a figure:\n%s", buf.String())
	}
}

func TestRegisterSheetsKeepSupersededLinesVisible(t *testing.T) {
	r := fixture(t, 1)
	first := mustPayment(t, r, "training", 100000)
	if _, err := r.AppendPayment(PaymentEntry{
		BatchID: "b1", MilestoneID: "training", Amount: 120000,
		Supersedes: first.Seq, Reason: "mis-keyed",
	}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WritePaymentsCSV(&buf, r, "b1"); err != nil {
		t.Fatal(err)
	}
	rows := readSheet(t, buf.String())
	var standings []string
	for _, row := range rows {
		if len(row) > 11 && (row[0] == "1" || row[0] == "2") {
			standings = append(standings, row[0]+":"+row[11])
		}
	}
	if len(standings) != 2 {
		t.Fatalf("the sheet does not hold both lines: %v", standings)
	}
	text := buf.String()
	if !strings.Contains(text, "mis-keyed") {
		t.Fatal("the correction reason is not on the sheet")
	}
	if !strings.Contains(text, "derived by replaying") {
		t.Fatal("the sheet does not say balances are derived")
	}
}
