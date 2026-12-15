package batches

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRegisterHasNoEditOrDeletePathForEntries(t *testing.T) {
	r := fixture(t, 1)
	e := mustEvidence(t, r, "batch-commencement", "")
	p := mustPayment(t, r, "training", 100000)

	// A correction must name the line and say why.
	if _, err := r.AppendEvidence(EvidenceEntry{BatchID: "b1", Kind: "batch-commencement", Supersedes: e.Seq}); err == nil {
		t.Fatal("a correction with no reason was accepted")
	}
	if _, err := r.AppendEvidence(EvidenceEntry{BatchID: "b1", Kind: "batch-commencement", Supersedes: 9999, Reason: "x"}); err == nil {
		t.Fatal("a correction naming a line that does not exist was accepted")
	}
	if _, err := r.AppendEvidence(EvidenceEntry{BatchID: "b1", Kind: "batch-commencement", Void: true}); err == nil {
		t.Fatal("a withdrawal naming nothing was accepted")
	}
	// Supersede once, and only once.
	if _, err := r.AppendEvidence(EvidenceEntry{BatchID: "b1", Kind: "batch-commencement", Supersedes: e.Seq, Reason: "re-dated"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AppendEvidence(EvidenceEntry{BatchID: "b1", Kind: "batch-commencement", Supersedes: e.Seq, Reason: "again"}); err == nil {
		t.Fatal("the same line was superseded twice")
	}
	// A payment correction cannot point at an evidence line, or another batch.
	if _, err := r.AppendPayment(PaymentEntry{BatchID: "b1", MilestoneID: "training", Amount: 1, Supersedes: e.Seq, Reason: "x"}); err == nil {
		t.Fatal("a payment correction pointed at an evidence line")
	}
	if _, err := r.AppendPayment(PaymentEntry{BatchID: "b1", MilestoneID: "training", Amount: 1, Supersedes: p.Seq, Reason: "re-keyed"}); err != nil {
		t.Fatal(err)
	}
}

func TestAppendRejectsWhatItCannotPlace(t *testing.T) {
	r := fixture(t, 1)
	cases := []struct {
		name string
		run  func() error
	}{
		{"evidence against a batch that does not exist", func() error {
			_, err := r.AppendEvidence(EvidenceEntry{BatchID: "nope", Kind: "attendance"})
			return err
		}},
		{"evidence with no kind", func() error {
			_, err := r.AppendEvidence(EvidenceEntry{BatchID: "b1"})
			return err
		}},
		{"evidence of a kind not in the catalogue", func() error {
			_, err := r.AppendEvidence(EvidenceEntry{BatchID: "b1", Kind: "made-up-document"})
			return err
		}},
		{"evidence against a trainee not on the roster", func() error {
			_, err := r.AppendEvidence(EvidenceEntry{BatchID: "b1", TraineeID: "t99", Kind: "attendance"})
			return err
		}},
		{"a payment of nought", func() error {
			_, err := r.AppendPayment(PaymentEntry{BatchID: "b1", MilestoneID: "training"})
			return err
		}},
		{"a payment against a milestone the profile does not have", func() error {
			_, err := r.AppendPayment(PaymentEntry{BatchID: "b1", MilestoneID: "no-such-tranche", Amount: 100})
			return err
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.run(); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestPaymentAgainstABatchWithNoProfileMustBeUnattributed(t *testing.T) {
	freezeClock(t)
	r := New()
	r.Profiles = []SchemeProfile{}
	if _, err := r.PutBatch(Batch{ID: "b1", Name: "Batch 1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AppendPayment(PaymentEntry{BatchID: "b1", MilestoneID: "training", Amount: 100}); err == nil {
		t.Fatal("a receipt was attributed to a tranche on a batch with no scheme profile")
	}
	if _, err := r.AppendPayment(PaymentEntry{BatchID: "b1", Amount: 100, Reference: "UTR"}); err != nil {
		t.Fatalf("an unattributed receipt was refused: %v", err)
	}
}

func TestBatchAndTraineeValidation(t *testing.T) {
	r := fixture(t, 1)
	cases := []struct {
		name string
		run  func() error
	}{
		{"a batch with no id", func() error { _, err := r.PutBatch(Batch{Name: "x"}); return err }},
		{"a batch with no name", func() error { _, err := r.PutBatch(Batch{ID: "b9"}); return err }},
		{"a batch on a profile that does not exist", func() error {
			_, err := r.PutBatch(Batch{ID: "b9", Name: "x", ProfileID: "nope"})
			return err
		}},
		{"a batch with a negative cost", func() error {
			_, err := r.PutBatch(Batch{ID: "b9", Name: "x", CostPerTrainee: -1})
			return err
		}},
		{"a batch ending before it starts", func() error {
			_, err := r.PutBatch(Batch{ID: "b9", Name: "x",
				StartedOn: MustParseDate("2026-05-01"), EndedOn: MustParseDate("2026-04-01")})
			return err
		}},
		{"a trainee with no id", func() error { _, err := r.PutTrainee("b1", Trainee{}); return err }},
		{"a dropped-out trainee with no date", func() error {
			_, err := r.PutTrainee("b1", Trainee{ID: "t44", DroppedOut: true})
			return err
		}},
		{"a trainee on a batch that does not exist", func() error {
			_, err := r.PutTrainee("nope", Trainee{ID: "t01"})
			return err
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.run(); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestRemovingThingsTheRegisterDependsOn(t *testing.T) {
	r := fixture(t, 1)
	if err := r.RemoveProfile("test-scheme"); err == nil {
		t.Fatal("a profile a batch sits on was removed")
	}
	mustEvidence(t, r, "attendance", "t01")
	if err := r.RemoveTrainee("b1", "t01"); err == nil {
		t.Fatal("a trainee with evidence against them was removed")
	}
	if err := r.RemoveBatch("b1"); err == nil {
		t.Fatal("a batch with evidence against it was removed")
	}
	// A batch with nothing against it can go.
	if _, err := r.PutBatch(Batch{ID: "b9", Name: "Empty batch"}); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveBatch("b9"); err != nil {
		t.Fatal(err)
	}
}

func TestNormaliseRepairsAHandEditedFile(t *testing.T) {
	r := fixture(t, 1)
	mustEvidence(t, r, "attendance", "t01")
	// Somebody edits the file and leaves the counter behind.
	r.NextSeq = 1
	r.Normalise()
	next, err := r.AppendEvidence(EvidenceEntry{BatchID: "b1", Kind: "trainer-record"})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range r.Evidence {
		if e.Seq == next.Seq && e.Kind != "trainer-record" {
			t.Fatalf("the repaired counter reused sequence %d", next.Seq)
		}
	}
}

func TestSlugifyKeepsIdentifiersSafe(t *testing.T) {
	cases := map[string]string{
		"B1":               "b1",
		" Batch 1 ":        "batch-1",
		"../../etc/passwd": "etc-passwd",
		"a,b;c":            "abc",
		"जॉब":              "",
		"--x--":            "x",
	}
	for in, want := range cases {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, wanted %q", in, got, want)
		}
	}
}

func TestRegisterRoundTripsThroughJSON(t *testing.T) {
	r := fixture(t, 2)
	fullTrainingEvidence(t, r)
	mustPayment(t, r, "training", 1080000)

	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	// Amounts go out as integer paise, never as a decimal a float could eat.
	if !strings.Contains(string(raw), `"amount": 1080000`) {
		t.Fatalf("an amount was not written as integer paise:\n%s", raw)
	}
	loaded := New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		t.Fatal(err)
	}
	loaded.Normalise()
	before, err := r.Reconcile("b1", Date{})
	if err != nil {
		t.Fatal(err)
	}
	after, err := loaded.Reconcile("b1", Date{})
	if err != nil {
		t.Fatal(err)
	}
	if before.ReceivedTotal != after.ReceivedTotal || before.ExpectedTotal != after.ExpectedTotal {
		t.Fatalf("the reconciliation changed across a save: %+v vs %+v", before, after)
	}
}
