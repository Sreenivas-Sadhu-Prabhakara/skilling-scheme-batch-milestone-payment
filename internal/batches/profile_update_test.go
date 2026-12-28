package batches

import (
	"encoding/json"
	"strings"
	"testing"
)

// legacyFile is a data file saved before the PMKVY 4.0 correction: the old
// template's id and name, its training / certification / placement milestones
// with shares the operator typed in, the old evidence catalogue, and a receipt
// already attributed to the "training" tranche.
func legacyFile(t *testing.T) *Register {
	t.Helper()
	r := fixture(t, 3)
	r.Profiles[0].ID, r.Profiles[0].Name = legacyPMKVYTemplateID, legacyPMKVYTemplateName
	r.Batches[0].ProfileID = legacyPMKVYTemplateID
	var old []EvidenceKindDef
	for _, k := range r.Catalogue {
		if k.Kind != "attendance-first-20-days" && k.Kind != "attendance-mid-course" {
			old = append(old, k)
		}
	}
	r.Catalogue = old
	if _, err := r.AppendPayment(PaymentEntry{BatchID: "b1", MilestoneID: "training", Amount: 1620000, Reference: "UTR1", AssertedOn: MustParseDate("2026-05-01")}); err != nil {
		t.Fatal(err)
	}
	return r
}

func recJSON(t *testing.T, r *Register) string {
	t.Helper()
	rec, err := r.Reconcile("b1", MustParseDate("2026-12-31"))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(rec)
	return string(raw)
}

func TestASavedOldTemplateIsNamedNotChanged(t *testing.T) {
	r := legacyFile(t)
	before, _ := json.Marshal(r.Profiles)
	notices := r.ProfileNotices()
	if len(notices) != 1 {
		t.Fatalf("want one notice for the saved old template, got %d", len(notices))
	}
	n := notices[0]
	if strings.Contains(n.Message, "Since the") || !strings.Contains(n.Message, "FY 2022-26") || n.CanAdopt != PMKVY4ProfileID || len(n.Batches) != 1 || n.Batches[0] != "Batch 1" {
		t.Errorf("notice does not name the date, the action and the batch: %+v", n)
	}
	for _, phrase := range []string{"30% on commencement", "no placement tranche", "Nothing in your file has been changed"} {
		if !strings.Contains(n.Message, phrase) {
			t.Errorf("notice lacks %q", phrase)
		}
	}
	after, _ := json.Marshal(r.Profiles)
	if string(before) != string(after) {
		t.Error("reading the notices changed a saved profile")
	}
}

func TestAddingThePMKVY4ProfileLeavesSavedRecordsAtTheirValue(t *testing.T) {
	r := legacyFile(t)
	oldProfile, _ := json.Marshal(r.Profiles[0])
	before := recJSON(t, r)

	p, err := r.AddDefaultProfile(PMKVY4ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.UnconfirmedShares()) != 3 {
		t.Error("an added default must arrive unconfirmed")
	}
	if !r.KnownKind("attendance-first-20-days") || !r.KnownKind("attendance-mid-course") {
		t.Error("the evidence kinds the profile needs were not added to the file's catalogue")
	}
	if got := recJSON(t, r); got != before {
		t.Errorf("a batch on the old profile changed value when the new profile was added\nbefore %s\nafter  %s", before, got)
	}
	nowProfile, _ := json.Marshal(r.Profiles[0])
	if string(oldProfile) != string(nowProfile) {
		t.Error("the saved old profile was altered")
	}
	if _, err := r.AddDefaultProfile(PMKVY4ProfileID); err == nil {
		t.Error("adding the same default twice must refuse rather than overwrite")
	}
	if _, err := r.AddDefaultProfile("no-such"); err == nil {
		t.Error("an unknown default id must be refused")
	}
	if n := r.ProfileNotices(); len(n) != 1 || n[0].CanAdopt != "" {
		t.Errorf("after adopting, the notice should stay (batch still on the old profile) without the button: %+v", n)
	}
	// An operator who keeps the old profile for an earlier edition renames it, and the notice goes.
	r.Profiles[0].Name = "PMKVY 3.0 STT (sanction order 2021)"
	if n := r.ProfileNotices(); len(n) != 0 {
		t.Errorf("a renamed profile is the operator's own and should not be flagged: %+v", n)
	}
}

func TestAReceiptLeftOnATrancheTheNewProfileLacksIsNamed(t *testing.T) {
	r := legacyFile(t)
	if _, err := r.AddDefaultProfile(PMKVY4ProfileID); err != nil {
		t.Fatal(err)
	}
	r.Batches[0].ProfileID = PMKVY4ProfileID
	rec, err := r.Reconcile("b1", MustParseDate("2026-12-31"))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range rec.Problems {
		if p.Code == "receipt-for-unknown-tranche" && strings.Contains(p.Message, `"training"`) {
			found = true
		}
	}
	if !found {
		t.Errorf("the receipt attributed to the old tranche vanished silently: %+v", rec.Problems)
	}
	if rec.ReceivedTotal != 1620000 {
		t.Errorf("the batch total must still count it: %d", rec.ReceivedTotal)
	}
}

// PMKVY 4.0 tranche 3 is paid on passed candidates only. A batch where three
// of thirty failed, paid exactly 27 x 40% of the cost, is settled, not an
// anomaly: a failed trainee never gets a certificate.
func TestPMKVY4Tranche3WithFailedTraineesIsSettled(t *testing.T) {
	r := fixture(t, 30)
	r.Profiles = DefaultProfiles()
	r.Batches[0].ProfileID = PMKVY4ProfileID
	for i := range r.Profiles[0].Milestones {
		r.Profiles[0].Milestones[i].ShareConfirmed = true
	}
	mustEvidence(t, r, "batch-commencement", "")
	mustEvidence(t, r, "attendance-first-20-days", "")
	mustEvidence(t, r, "attendance-mid-course", "")
	for i := 1; i <= 30; i++ {
		mustEvidence(t, r, "trainee-enrolment", traineeID(i))
		mustEvidence(t, r, "assessment", traineeID(i))
		if i <= 27 {
			mustEvidence(t, r, "certification", traineeID(i))
		}
	}
	mustPayment(t, r, "t1-commencement", 30*540000)
	mustPayment(t, r, "t2-mid-course", 30*540000)
	mustPayment(t, r, "t3-certification", 27*720000)
	rec, err := r.Reconcile("b1", MustParseDate("2026-12-31"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range rec.Milestones {
		if l.Status != StatusSettled {
			t.Errorf("tranche %s: status %s, want settled: %s", l.ID, l.Status, l.Diagnosis)
		}
	}
	if got := rec.Milestones[2].Expected; got != 27*720000 {
		t.Errorf("tranche 3 expected %d, want %d (27 certified x Rs 7,200)", got, 27*720000)
	}
	for _, p := range rec.Problems {
		if p.Code == "paid-without-evidence" {
			t.Errorf("correct tranche 3 payment flagged: %s", p.Message)
		}
	}
}
