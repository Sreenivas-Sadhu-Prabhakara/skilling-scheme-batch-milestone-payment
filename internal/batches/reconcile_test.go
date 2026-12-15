package batches

import (
	"strings"
	"testing"
	"time"
)

// freezeClock pins the recording stamp so a test can assert on it. The
// interface can never do this: RecordedAt is the tool's, not a caller's.
func freezeClock(t *testing.T) {
	t.Helper()
	original := now
	fixed := time.Date(2026, time.August, 14, 9, 30, 0, 0, time.UTC)
	now = func() time.Time { return fixed }
	t.Cleanup(func() { now = original })
}

// confirmedProfile is a three-tranche profile with shares the operator has
// typed in from their own document and confirmed — 30/50/20 of the per-trainee
// cost. The split is a TEST FIXTURE standing in for an operator's sanction
// order; the tool ships no percentages of its own.
func confirmedProfile() SchemeProfile {
	p := SchemeProfile{
		ID: "test-scheme", Name: "Test scheme", Version: "fixture",
		Source: "a test fixture, not a scheme document",
		Milestones: []Milestone{
			{
				ID: "training", Name: "Training delivered", Order: 1,
				ShareBasisPoints: 3000, ShareConfirmed: true, ShareSource: "fixture",
				Basis: BasisActive,
				Requires: []Requirement{
					{Kind: "batch-commencement"},
					{Kind: "attendance", PerTrainee: true},
				},
			},
			{
				ID: "assessment", Name: "Assessment and certification", Order: 2,
				ShareBasisPoints: 5000, ShareConfirmed: true, ShareSource: "fixture",
				Basis: BasisCertified,
				Requires: []Requirement{
					{Kind: "assessment", PerTrainee: true},
					{Kind: "certification", PerTrainee: true},
				},
			},
			{
				ID: "placement", Name: "Placement", Order: 3,
				ShareBasisPoints: 2000, ShareConfirmed: true, ShareSource: "fixture",
				Basis:    BasisPlaced,
				Requires: []Requirement{{Kind: "placement", PerTrainee: true}},
			},
		},
	}
	p.Normalise()
	return p
}

// fixture builds a register with one batch of n trainees on the confirmed
// profile, at ₹18,000 a trainee.
func fixture(t *testing.T, trainees int) *Register {
	t.Helper()
	freezeClock(t)
	r := New()
	r.Profiles = []SchemeProfile{confirmedProfile()}
	if _, err := r.PutBatch(Batch{
		ID: "b1", Name: "Batch 1", ProfileID: "test-scheme", JobRole: "Sewing Machine Operator",
		SanctionedTrainees: trainees, CostPerTrainee: 1800000,
		CostSource: "fixture sanction order", CostConfirmed: true,
		StartedOn: MustParseDate("2026-04-01"),
	}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= trainees; i++ {
		if _, err := r.PutTrainee("b1", Trainee{
			ID: traineeID(i), EnrolledOn: MustParseDate("2026-04-01"),
		}); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func traineeID(i int) string {
	return "t" + string(rune('0'+i/10)) + string(rune('0'+i%10))
}

// mustEvidence appends evidence, failing the test if the register refuses.
func mustEvidence(t *testing.T, r *Register, kind EvidenceKind, traineeID string) EvidenceEntry {
	t.Helper()
	e, err := r.AppendEvidence(EvidenceEntry{
		BatchID: "b1", TraineeID: traineeID, Kind: kind,
		Reference: "office file 7", AssertedOn: MustParseDate("2026-06-01"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func mustPayment(t *testing.T, r *Register, milestone string, amount Money) PaymentEntry {
	t.Helper()
	p, err := r.AppendPayment(PaymentEntry{
		BatchID: "b1", MilestoneID: milestone, Amount: amount,
		Reference: "UTR-TEST", AssertedOn: MustParseDate("2026-07-01"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// fullTrainingEvidence gives every active trainee their attendance and records
// the batch commencement, so tranche 1 is complete.
func fullTrainingEvidence(t *testing.T, r *Register) {
	t.Helper()
	mustEvidence(t, r, "batch-commencement", "")
	batch, _ := r.Batch("b1")
	for _, tr := range batch.ActiveTrainees() {
		mustEvidence(t, r, "attendance", tr.ID)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// The table the brief asks for, one case per row.
// ─────────────────────────────────────────────────────────────────────────────

func TestReconcileCases(t *testing.T) {
	cases := []struct {
		name  string
		build func(t *testing.T) *Register
		check func(t *testing.T, rec Reconciliation)
	}{
		{
			name: "a tranche blocked by one missing document",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				// Everything for tranche 1 except attendance for one trainee.
				mustEvidence(t, r, "batch-commencement", "")
				for i := 1; i <= 4; i++ {
					mustEvidence(t, r, "attendance", traineeID(i))
				}
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				line := milestone(t, rec, "training")
				if line.Status != StatusBlocked {
					t.Fatalf("status was %q, wanted blocked", line.Status)
				}
				if len(line.Missing) != 1 {
					t.Fatalf("wanted exactly one missing document, got %d: %v", len(line.Missing), line.Missing)
				}
				miss := line.Missing[0]
				if miss.Kind != "attendance" || miss.Of != 5 || len(miss.MissingFor) != 1 || miss.MissingFor[0] != "t05" {
					t.Fatalf("the missing document was not named precisely: %+v", miss)
				}
				// The diagnosis has to name the document and the trainee, not
				// say "incomplete".
				if !strings.Contains(line.Diagnosis, "Attendance record") || !strings.Contains(line.Diagnosis, "t05") {
					t.Fatalf("diagnosis does not name the missing document and trainee: %q", line.Diagnosis)
				}
				if !strings.Contains(rec.StuckOn, "Training delivered") {
					t.Fatalf("the headline does not name the stuck tranche: %q", rec.StuckOn)
				}
				// Tranche 1 is 30% of ₹18,000 across 5 active trainees.
				if !line.ExpectedKnown || line.Expected != 2700000 {
					t.Fatalf("expected amount was %s (known=%v), wanted ₹27,000", line.Expected, line.ExpectedKnown)
				}
			},
		},
		{
			name: "a partial payment",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				fullTrainingEvidence(t, r)
				mustPayment(t, r, "training", 1000000) // ₹10,000 of ₹27,000
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				line := milestone(t, rec, "training")
				if line.Status != StatusPartReceived {
					t.Fatalf("status was %q, wanted part-received", line.Status)
				}
				if line.Received != 1000000 || line.Expected != 2700000 || line.Outstanding != 1700000 {
					t.Fatalf("received %s of %s leaving %s", line.Received, line.Expected, line.Outstanding)
				}
				if rec.ReceivedTotal != 1000000 {
					t.Fatalf("batch received total was %s", rec.ReceivedTotal)
				}
			},
		},
		{
			name: "a payment received for a milestone whose evidence is still missing",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				mustEvidence(t, r, "batch-commencement", "")
				for i := 1; i <= 3; i++ {
					mustEvidence(t, r, "attendance", traineeID(i))
				}
				mustPayment(t, r, "training", 2700000) // paid in full anyway
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				line := milestone(t, rec, "training")
				if line.Status != StatusPaidWithoutEvidence {
					t.Fatalf("status was %q, wanted paid-without-evidence; a full receipt must NOT reconcile away missing evidence", line.Status)
				}
				if !hasProblem(rec, "paid-without-evidence", "anomaly") {
					t.Fatalf("the anomaly was not surfaced as a problem: %+v", rec.Problems)
				}
				if !strings.Contains(line.Diagnosis, "Do not treat this tranche as closed") {
					t.Fatalf("diagnosis reads as settled: %q", line.Diagnosis)
				}
				// The headline must lead with the anomaly, not with a later block.
				if !strings.Contains(rec.StuckOn, "ANOMALY") {
					t.Fatalf("the anomaly is not the headline: %q", rec.StuckOn)
				}
			},
		},
		{
			name: "placement evidence for a trainee who dropped out",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				// t05 leaves, then a placement proof turns up against them.
				if _, err := r.PutTrainee("b1", Trainee{
					ID: "t05", DroppedOut: true, DroppedOutOn: MustParseDate("2026-05-10"),
				}); err != nil {
					t.Fatal(err)
				}
				mustEvidence(t, r, "placement", "t05")
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				if !hasProblem(rec, "evidence-for-dropped-out-trainee", "anomaly") {
					t.Fatalf("placement evidence for a dropped-out trainee was absorbed silently: %+v", rec.Problems)
				}
				// It must not inflate the paying population either.
				if rec.Population.Placed != 0 {
					t.Fatalf("a dropped-out trainee was counted as placed: %+v", rec.Population)
				}
				if rec.Population.Active != 4 || rec.Population.DroppedOut != 1 {
					t.Fatalf("population wrong: %+v", rec.Population)
				}
				// And the placement tranche is still blocked, on the four who stayed.
				line := milestone(t, rec, "placement")
				if line.Status != StatusBlocked || len(line.Missing) != 1 || line.Missing[0].Of != 4 {
					t.Fatalf("placement tranche: %q, missing %+v", line.Status, line.Missing)
				}
			},
		},
		{
			name: "a batch with no scheme profile loaded",
			build: func(t *testing.T) *Register {
				freezeClock(t)
				r := New()
				r.Profiles = []SchemeProfile{}
				if _, err := r.PutBatch(Batch{
					ID: "b1", Name: "Batch 1", SanctionedTrainees: 5, CostPerTrainee: 1800000,
				}); err != nil {
					t.Fatal(err)
				}
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				if rec.HasProfile {
					t.Fatal("a batch with no profile reported as having one")
				}
				if !hasProblem(rec, "no-scheme-profile", "blocker") {
					t.Fatalf("no scheme profile was not reported as a blocker: %+v", rec.Problems)
				}
				if !rec.Draft {
					t.Fatal("a batch with no profile was not stamped draft")
				}
				if !strings.Contains(rec.StuckOn, "No scheme profile") {
					t.Fatalf("the headline does not say the profile is missing: %q", rec.StuckOn)
				}
				// The dangerous reading: nought expected, nought outstanding,
				// no milestones — which would look like "nothing due".
				if len(rec.Milestones) != 0 {
					t.Fatalf("milestones were invented without a profile: %+v", rec.Milestones)
				}
				if rec.ExpectedComputable {
					t.Fatal("expected total reported as computable with no profile")
				}
			},
		},
		{
			name: "a batch pointing at a profile that is not in the file",
			build: func(t *testing.T) *Register {
				freezeClock(t)
				r := New()
				r.Profiles = []SchemeProfile{confirmedProfile()}
				if _, err := r.PutBatch(Batch{ID: "b1", Name: "Batch 1", ProfileID: "test-scheme", SanctionedTrainees: 5}); err != nil {
					t.Fatal(err)
				}
				// Simulating a hand-edited file: the profile is gone, the
				// pointer stays. RemoveProfile refuses this, so it is forced.
				r.Profiles = []SchemeProfile{}
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				if !hasProblem(rec, "no-scheme-profile", "blocker") {
					t.Fatalf("a dangling profile pointer was not a blocker: %+v", rec.Problems)
				}
				if !strings.Contains(problemMessage(rec, "no-scheme-profile"), "test-scheme") {
					t.Fatalf("the blocker does not name the missing profile: %q", problemMessage(rec, "no-scheme-profile"))
				}
			},
		},
		{
			name: "a tranche whose share the operator has not entered",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				profile := confirmedProfile()
				profile.Milestones[0].ShareBasisPoints = 0
				profile.Milestones[0].ShareConfirmed = false
				r.Profiles = []SchemeProfile{profile}
				fullTrainingEvidence(t, r)
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				line := milestone(t, rec, "training")
				if line.Status != StatusShareNotSet {
					t.Fatalf("status was %q, wanted share-not-set", line.Status)
				}
				if line.ExpectedKnown {
					t.Fatal("an amount was computed from a share that was never entered")
				}
				if !strings.Contains(line.Diagnosis, "not nought due") {
					t.Fatalf("an unset share read as nothing due: %q", line.Diagnosis)
				}
				if !rec.Draft {
					t.Fatal("an unconfirmed share did not stamp the sheet draft")
				}
				if rec.ExpectedComputable {
					t.Fatal("the batch total was reported as computable with a tranche missing")
				}
				if !hasProblem(rec, "shares-do-not-sum", "warning") {
					t.Fatalf("shares summing to 70%% was not reported: %+v", rec.Problems)
				}
			},
		},
		{
			name: "an unconfirmed share still computes, but the sheet is draft",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				profile := confirmedProfile()
				profile.Milestones[0].ShareConfirmed = false
				r.Profiles = []SchemeProfile{profile}
				fullTrainingEvidence(t, r)
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				line := milestone(t, rec, "training")
				if line.Status != StatusDue || line.Expected != 2700000 {
					t.Fatalf("status %q expected %s", line.Status, line.Expected)
				}
				if !rec.Draft || len(rec.DraftReason) == 0 {
					t.Fatal("an unconfirmed share did not stamp the sheet draft")
				}
				if !strings.Contains(strings.Join(rec.DraftReason, " "), "Training delivered") {
					t.Fatalf("the draft reason does not name the unconfirmed tranche: %v", rec.DraftReason)
				}
			},
		},
		{
			name: "an unconfirmed sanctioned cost also stamps the sheet draft",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				batch, _ := r.Batch("b1")
				batch.CostConfirmed = false
				if _, err := r.PutBatch(batch); err != nil {
					t.Fatal(err)
				}
				fullTrainingEvidence(t, r)
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				if !rec.Draft {
					t.Fatal("an unconfirmed cost did not stamp the sheet draft")
				}
				if !strings.Contains(strings.Join(rec.DraftReason, " "), "sanctioned cost") {
					t.Fatalf("the draft reason does not mention the cost: %v", rec.DraftReason)
				}
			},
		},
		{
			name: "a tranche settled exactly",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				fullTrainingEvidence(t, r)
				mustPayment(t, r, "training", 2700000)
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				line := milestone(t, rec, "training")
				if line.Status != StatusSettled || line.Outstanding != 0 {
					t.Fatalf("status %q outstanding %s", line.Status, line.Outstanding)
				}
				// Settled on this tool's figures only — never "approved".
				if strings.Contains(strings.ToLower(line.Diagnosis), "approved") || strings.Contains(strings.ToLower(line.Diagnosis), "uploaded") {
					t.Fatalf("the diagnosis implies a portal status: %q", line.Diagnosis)
				}
			},
		},
		{
			name: "more received than this tool computes as due",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				fullTrainingEvidence(t, r)
				mustPayment(t, r, "training", 3000000)
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				line := milestone(t, rec, "training")
				if line.Status != StatusOverReceived {
					t.Fatalf("status was %q, wanted over-received", line.Status)
				}
				if !hasProblem(rec, "over-received", "anomaly") {
					t.Fatalf("over-receipt was not surfaced: %+v", rec.Problems)
				}
			},
		},
		{
			name: "a recovery taking a tranche below nought",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				fullTrainingEvidence(t, r)
				mustPayment(t, r, "training", 1000000)
				mustPayment(t, r, "training", -1500000)
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				line := milestone(t, rec, "training")
				if line.Status != StatusNetRecovered || line.Received != -500000 {
					t.Fatalf("status %q received %s", line.Status, line.Received)
				}
				if !hasProblem(rec, "net-recovered", "anomaly") {
					t.Fatalf("a net recovery was not surfaced: %+v", rec.Problems)
				}
			},
		},
		{
			name: "a receipt nobody attributed to a tranche",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				fullTrainingEvidence(t, r)
				mustPayment(t, r, "", 500000)
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				if rec.Unattributed != 500000 || rec.ReceivedTotal != 500000 {
					t.Fatalf("unattributed %s of total %s", rec.Unattributed, rec.ReceivedTotal)
				}
				if milestone(t, rec, "training").Received != 0 {
					t.Fatal("an unattributed receipt was spread into a tranche")
				}
				if !hasProblem(rec, "unattributed-receipt", "warning") {
					t.Fatalf("an unattributed receipt was not reported: %+v", rec.Problems)
				}
			},
		},
		{
			name: "the certification tranche computes on the certified, not the enrolled",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				// Everybody sat the assessment; only three were certified.
				for i := 1; i <= 5; i++ {
					mustEvidence(t, r, "assessment", traineeID(i))
				}
				for i := 1; i <= 3; i++ {
					mustEvidence(t, r, "certification", traineeID(i))
				}
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				line := milestone(t, rec, "assessment")
				// Blocked on the two certificates, and the expected figure is
				// over the three certified — ₹9,000 each — not over all five.
				if line.Status != StatusBlocked {
					t.Fatalf("status %q", line.Status)
				}
				if line.BasisCount != 3 || line.Expected != 2700000 {
					t.Fatalf("assessment tranche basis %d expected %s, wanted 3 and ₹27,000", line.BasisCount, line.Expected)
				}
				if len(line.Missing) != 1 || len(line.Missing[0].MissingFor) != 2 {
					t.Fatalf("missing is not the two certificates: %+v", line.Missing)
				}
			},
		},
		{
			name: "evidence complete but the paying population is still empty",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				// A state-mission shape: the completion tranche is evidenced by
				// attendance and assessment, but paid on the certified.
				profile := SchemeProfile{
					ID: "test-scheme", Name: "Test scheme", Version: "fixture", Source: "fixture",
					Milestones: []Milestone{{
						ID: "completion", Name: "Training completion", Order: 1,
						ShareBasisPoints: 10000, ShareConfirmed: true, ShareSource: "fixture",
						Basis: BasisCertified,
						Requires: []Requirement{
							{Kind: "attendance", PerTrainee: true},
							{Kind: "assessment", PerTrainee: true},
						},
					}},
				}
				profile.Normalise()
				r.Profiles = []SchemeProfile{profile}
				for i := 1; i <= 5; i++ {
					mustEvidence(t, r, "attendance", traineeID(i))
					mustEvidence(t, r, "assessment", traineeID(i))
				}
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				line := milestone(t, rec, "completion")
				if !line.EvidenceComplete {
					t.Fatalf("evidence should be complete: %+v", line.Missing)
				}
				if line.Status != StatusNotDueYet {
					t.Fatalf("status was %q, wanted not-due-yet", line.Status)
				}
				// A nought expected total here is a floor, not the batch's worth.
				if !hasProblem(rec, "expected-is-a-floor", "warning") {
					t.Fatalf("an understated expected total was not flagged: %+v", rec.Problems)
				}
				// The dangerous reading: ₹0 expected looking like "nothing due".
				if !strings.Contains(line.Diagnosis, "paying population is nought") {
					t.Fatalf("an empty paying population read as nothing due: %q", line.Diagnosis)
				}
			},
		},
		{
			name: "no sanctioned cost entered",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				batch, _ := r.Batch("b1")
				batch.CostPerTrainee = 0
				if _, err := r.PutBatch(batch); err != nil {
					t.Fatal(err)
				}
				fullTrainingEvidence(t, r)
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				if !hasProblem(rec, "no-sanctioned-cost", "blocker") {
					t.Fatalf("a missing sanctioned cost was not a blocker: %+v", rec.Problems)
				}
				line := milestone(t, rec, "training")
				if line.ExpectedKnown || line.Status != StatusShareNotSet {
					t.Fatalf("an amount was computed with no cost: %s, %q", line.Expected, line.Status)
				}
			},
		},
		{
			name: "a required document kind that has left the catalogue",
			build: func(t *testing.T) *Register {
				r := fixture(t, 5)
				// Simulating a hand-edited file: the kind is gone from the
				// catalogue but the profile still requires it.
				kept := r.Catalogue[:0]
				for _, def := range r.Catalogue {
					if def.Kind != "attendance" {
						kept = append(kept, def)
					}
				}
				r.Catalogue = kept
				return r
			},
			check: func(t *testing.T, rec Reconciliation) {
				if !hasProblem(rec, "unknown-evidence-kind", "blocker") {
					t.Fatalf("a requirement this tool cannot check was not a blocker: %+v", rec.Problems)
				}
				line := milestone(t, rec, "training")
				if line.EvidenceComplete {
					t.Fatal("a requirement this tool cannot check was treated as satisfied")
				}
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := c.build(t)
			rec, err := r.Reconcile("b1", Date{})
			if err != nil {
				t.Fatal(err)
			}
			c.check(t, rec)
		})
	}
}

func milestone(t *testing.T, rec Reconciliation, id string) MilestoneLine {
	t.Helper()
	for _, l := range rec.Milestones {
		if l.ID == id {
			return l
		}
	}
	t.Fatalf("no milestone %q in the reconciliation", id)
	return MilestoneLine{}
}

func hasProblem(rec Reconciliation, code, severity string) bool {
	for _, p := range rec.Problems {
		if p.Code == code && p.Severity == severity {
			return true
		}
	}
	return false
}

func problemMessage(rec Reconciliation, code string) string {
	for _, p := range rec.Problems {
		if p.Code == code {
			return p.Message
		}
	}
	return ""
}

// ─────────────────────────────────────────────────────────────────────────────
// Replay, corrections and as-of
// ─────────────────────────────────────────────────────────────────────────────

func TestBalancesAreDerivedByReplay(t *testing.T) {
	r := fixture(t, 5)
	fullTrainingEvidence(t, r)
	first := mustPayment(t, r, "training", 1000000)
	mustPayment(t, r, "training", 700000)

	rec, err := r.Reconcile("b1", Date{})
	if err != nil {
		t.Fatal(err)
	}
	if got := milestone(t, rec, "training").Received; got != 1700000 {
		t.Fatalf("replay summed to %s", got)
	}

	// The first receipt was ₹10,000 but the advice said ₹12,000. The
	// correction is a new line, not an edit.
	corrected, err := r.AppendPayment(PaymentEntry{
		BatchID: "b1", MilestoneID: "training", Amount: 1200000,
		Reference: "UTR-TEST", AssertedOn: MustParseDate("2026-07-01"),
		Supersedes: first.Seq, Reason: "mis-keyed from the advice",
	})
	if err != nil {
		t.Fatal(err)
	}
	if corrected.Seq == first.Seq {
		t.Fatal("a correction reused the original's sequence number")
	}
	if len(r.Payments) != 3 {
		t.Fatalf("the register holds %d lines; a correction must add, never replace", len(r.Payments))
	}
	rec, err = r.Reconcile("b1", Date{})
	if err != nil {
		t.Fatal(err)
	}
	if got := milestone(t, rec, "training").Received; got != 1900000 {
		t.Fatalf("after the correction the replay gave %s, wanted ₹19,000", got)
	}
	// And the superseded line is still visible in the history.
	history := r.BatchPaymentHistory("b1")
	if len(history) != 3 {
		t.Fatalf("history holds %d lines", len(history))
	}
}

func TestWithdrawingEvidenceUnblocksNothing(t *testing.T) {
	r := fixture(t, 2)
	mustEvidence(t, r, "batch-commencement", "")
	mustEvidence(t, r, "attendance", "t01")
	attendance := mustEvidence(t, r, "attendance", "t02")

	rec, _ := r.Reconcile("b1", Date{})
	if !milestone(t, rec, "training").EvidenceComplete {
		t.Fatal("tranche 1 should be complete")
	}

	// The attendance sheet for t02 turns out to be for another batch.
	if _, err := r.AppendEvidence(EvidenceEntry{
		BatchID: "b1", TraineeID: "t02", Kind: "attendance",
		Supersedes: attendance.Seq, Void: true, Reason: "sheet belonged to another batch",
	}); err != nil {
		t.Fatal(err)
	}
	rec, _ = r.Reconcile("b1", Date{})
	line := milestone(t, rec, "training")
	if line.EvidenceComplete {
		t.Fatal("a withdrawn attendance sheet still counted as held")
	}
	if len(line.Missing) != 1 || line.Missing[0].MissingFor[0] != "t02" {
		t.Fatalf("the withdrawal did not reopen the right gap: %+v", line.Missing)
	}
	if len(r.Evidence) != 4 {
		t.Fatalf("a withdrawal removed a line instead of adding one: %d lines", len(r.Evidence))
	}
}

func TestAsOfFiltersByTheAssertedDate(t *testing.T) {
	r := fixture(t, 1)
	mustEvidence(t, r, "batch-commencement", "")
	if _, err := r.AppendEvidence(EvidenceEntry{
		BatchID: "b1", TraineeID: "t01", Kind: "attendance",
		AssertedOn: MustParseDate("2026-09-15"), Reference: "file",
	}); err != nil {
		t.Fatal(err)
	}
	early, err := r.Reconcile("b1", MustParseDate("2026-08-31"))
	if err != nil {
		t.Fatal(err)
	}
	if milestone(t, early, "training").EvidenceComplete {
		t.Fatal("a document dated after the as-of date counted towards it")
	}
	late, err := r.Reconcile("b1", MustParseDate("2026-09-30"))
	if err != nil {
		t.Fatal(err)
	}
	if !milestone(t, late, "training").EvidenceComplete {
		t.Fatal("a document dated before the as-of date did not count")
	}
}

func TestRecordingTimeIsNotTheAssertedDate(t *testing.T) {
	r := fixture(t, 1)
	e := mustEvidence(t, r, "batch-commencement", "")
	if e.AssertedOn.String() != "2026-06-01" {
		t.Fatalf("asserted date was %s", e.AssertedOn)
	}
	if e.RecordedAt.Format("2006-01-02T15:04:05Z") != "2026-08-14T09:30:00Z" {
		t.Fatalf("recording stamp was %s", e.RecordedAt)
	}
	// A caller cannot back-date the recording stamp.
	forged, err := r.AppendEvidence(EvidenceEntry{
		BatchID: "b1", Kind: "trainer-record",
		RecordedAt: time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if forged.RecordedAt.Year() != 2026 {
		t.Fatalf("a caller back-dated the recording stamp to %s", forged.RecordedAt)
	}
}

func TestPortfolioPutsTheWorstFirst(t *testing.T) {
	r := fixture(t, 2)
	fullTrainingEvidence(t, r)
	mustPayment(t, r, "training", 1080000) // settled: 30% of 18,000 x 2

	// A second batch with an anomaly.
	if _, err := r.PutBatch(Batch{
		ID: "b2", Name: "Batch 2", ProfileID: "test-scheme",
		SanctionedTrainees: 2, CostPerTrainee: 1800000, CostConfirmed: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutTrainee("b2", Trainee{ID: "t01"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AppendPayment(PaymentEntry{BatchID: "b2", MilestoneID: "training", Amount: 500000, Reference: "UTR-2"}); err != nil {
		t.Fatal(err)
	}

	portfolio, err := r.Portfolio(Date{})
	if err != nil {
		t.Fatal(err)
	}
	if len(portfolio) != 2 {
		t.Fatalf("portfolio holds %d batches", len(portfolio))
	}
	if portfolio[0].BatchID != "b2" {
		t.Fatalf("the batch with the anomaly is not first: %s", portfolio[0].BatchID)
	}
}

func TestNoBatchIsAnError(t *testing.T) {
	r := fixture(t, 1)
	if _, err := r.Reconcile("nope", Date{}); err == nil {
		t.Fatal("reconciling a batch that does not exist returned a clean sheet")
	}
}
