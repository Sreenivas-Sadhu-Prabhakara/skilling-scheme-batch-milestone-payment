package batches

import (
	"fmt"
	"sort"
	"strings"
)

// Reconciliation is one batch answered: for every tranche, what evidence is
// held, what is missing, what the scheme profile says is expected, what has
// actually been received, and — the question the tool exists for — which
// tranche is stuck on which document.
//
// Nothing here is a portal status. Every figure is derived from what the
// provider recorded.
type Reconciliation struct {
	BatchID   string `json:"batchId"`
	BatchName string `json:"batchName"`
	AsOf      Date   `json:"asOf"`

	HasProfile  bool   `json:"hasProfile"`
	ProfileID   string `json:"profileId"`
	ProfileName string `json:"profileName"`
	ProfileVer  string `json:"profileVersion"`
	ProfileSrc  string `json:"profileSource"`

	// Draft is true while any figure this reconciliation rests on is
	// unconfirmed. While it is true the tool will not call the sheet final:
	// the UI and every export are stamped DRAFT.
	Draft       bool     `json:"draft"`
	DraftReason []string `json:"draftReasons"`

	// Problems are the loud ones: no scheme profile, a required document kind
	// that has left the catalogue, tranche shares that do not add up, money
	// received against evidence that is not there. An empty Problems list is
	// the only thing that means "nothing wrong found".
	Problems []Problem `json:"problems"`

	Population Population      `json:"population"`
	Milestones []MilestoneLine `json:"milestones"`

	ExpectedTotal      Money `json:"expectedTotal"`
	ExpectedComputable bool  `json:"expectedComputable"`
	ReceivedTotal      Money `json:"receivedTotal"`
	Unattributed       Money `json:"unattributed"`
	OutstandingTotal   Money `json:"outstandingTotal"`

	// StuckOn is the one-line answer: the earliest tranche that is blocked,
	// and what it is blocked on. Empty when nothing is blocked.
	StuckOn string `json:"stuckOn"`
}

// Problem is something the operator has to look at. Severity is never dressed
// down: a batch with no scheme profile is a blocker, not a quiet zero.
type Problem struct {
	Severity string `json:"severity"` // "blocker", "anomaly" or "warning"
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// Population is the counts every basis is drawn from, shown so the operator
// can see which number a tranche was computed over.
type Population struct {
	Sanctioned int `json:"sanctioned"`
	Enrolled   int `json:"enrolled"`
	DroppedOut int `json:"droppedOut"`
	Active     int `json:"active"`
	Certified  int `json:"certified"`
	Placed     int `json:"placed"`
}

// MilestoneStatus is the diagnosis for one tranche.
type MilestoneStatus string

const (
	// StatusShareNotSet — the operator has not yet entered the tranche share
	// from their own scheme document. Nothing can be computed, and this is NOT
	// the same as nothing being due.
	StatusShareNotSet MilestoneStatus = "share-not-set"
	// StatusBlocked — evidence is incomplete and nothing has been received.
	StatusBlocked MilestoneStatus = "blocked"
	// StatusPaidWithoutEvidence — money has arrived against a tranche whose
	// evidence is still incomplete. A real and important anomaly: it is either
	// a misattributed receipt, evidence held but not recorded here, or a
	// release the funder may reverse. It is never silently reconciled.
	StatusPaidWithoutEvidence MilestoneStatus = "paid-without-evidence"
	// StatusDue — evidence complete, nothing received.
	StatusDue MilestoneStatus = "due"
	// StatusPartReceived — some of the expected amount has arrived.
	StatusPartReceived MilestoneStatus = "part-received"
	// StatusSettled — the expected amount has arrived exactly.
	StatusSettled MilestoneStatus = "settled"
	// StatusOverReceived — more has arrived than this tool computes as due.
	StatusOverReceived MilestoneStatus = "over-received"
	// StatusNetRecovered — recoveries have taken the tranche below nought.
	StatusNetRecovered MilestoneStatus = "net-recovered"
	// StatusNotDueYet — the basis population is nought, so nothing is payable
	// on this tranche yet (no trainee certified, nobody placed).
	StatusNotDueYet MilestoneStatus = "not-due-yet"
)

// Label is the status in words, for the interface and for an export.
func (s MilestoneStatus) Label() string {
	switch s {
	case StatusShareNotSet:
		return "Share not entered"
	case StatusBlocked:
		return "Stuck: evidence missing"
	case StatusPaidWithoutEvidence:
		return "ANOMALY: received, evidence incomplete"
	case StatusDue:
		return "Evidence complete, nothing received"
	case StatusPartReceived:
		return "Part received"
	case StatusSettled:
		return "Settled"
	case StatusOverReceived:
		return "ANOMALY: received more than expected"
	case StatusNetRecovered:
		return "ANOMALY: net recovered"
	case StatusNotDueYet:
		return "Nobody in the paying population yet"
	}
	return string(s)
}

// MilestoneLine is one tranche, reconciled.
type MilestoneLine struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Order int    `json:"order"`

	ShareBasisPoints int    `json:"shareBasisPoints"`
	SharePercent     string `json:"sharePercent"`
	ShareConfirmed   bool   `json:"shareConfirmed"`
	ShareSource      string `json:"shareSource"`

	Basis      Basis  `json:"basis"`
	BasisLabel string `json:"basisLabel"`
	BasisCount int    `json:"basisCount"`

	Expected      Money `json:"expected"`
	ExpectedKnown bool  `json:"expectedKnown"`
	Received      Money `json:"received"`
	Outstanding   Money `json:"outstanding"`
	Receipts      int   `json:"receipts"`

	EvidenceComplete bool          `json:"evidenceComplete"`
	Held             []string      `json:"held"`
	Missing          []MissingItem `json:"missing"`

	Status    MilestoneStatus `json:"status"`
	Diagnosis string          `json:"diagnosis"`
	Anomalies []string        `json:"anomalies"`
}

// MissingItem is one document a tranche is waiting on, named precisely enough
// to go and fetch it.
type MissingItem struct {
	Kind       EvidenceKind `json:"kind"`
	Label      string       `json:"label"`
	PerTrainee bool         `json:"perTrainee"`
	// MissingFor is the trainee ids with no standing document of this kind.
	MissingFor []string `json:"missingFor"`
	// Of is how many trainees the document was required of.
	Of   int    `json:"of"`
	Note string `json:"note"`
}

// Describe is the missing item in one phrase, used in the diagnosis sentence.
func (m MissingItem) Describe() string {
	if !m.PerTrainee {
		return m.Label + " (batch level) is not recorded"
	}
	return fmt.Sprintf("%s is missing for %d of %d trainees (%s)", m.Label, len(m.MissingFor), m.Of, strings.Join(m.MissingFor, ", "))
}

// Reconcile answers one batch as at a date.
//
// asOf filters evidence and payments by the date the operator asserted on the
// document or advice, so the sheet can be run as at a month end. An entry with
// no asserted date is always included: a document with no date on it is still
// a document the provider holds, and dropping it would understate what is held.
func (r *Register) Reconcile(batchID string, asOf Date) (Reconciliation, error) {
	batchID = slugify(batchID)
	batch, ok := r.Batch(batchID)
	if !ok {
		return Reconciliation{}, fmt.Errorf("no batch %q", batchID)
	}
	out := Reconciliation{
		BatchID:    batch.ID,
		BatchName:  batch.Name,
		AsOf:       asOf,
		Problems:   []Problem{},
		Milestones: []MilestoneLine{},
	}

	evidence := filterEvidenceTo(r.EffectiveEvidence(batch.ID), asOf)
	payments := filterPaymentsTo(r.EffectivePayments(batch.ID), asOf)

	out.Population = population(batch, evidence)

	// Anomaly: a document recorded against somebody who left. Found before the
	// profile check, because it is true whether or not a profile is loaded.
	out.Problems = append(out.Problems, droppedOutAnomalies(batch, evidence, r)...)

	// Every receipt for the batch, attributed or not.
	received, err := sumPayments(payments)
	if err != nil {
		return Reconciliation{}, err
	}
	out.ReceivedTotal = received
	for _, p := range payments {
		if p.MilestoneID == "" {
			total, err := AddMoney(out.Unattributed, p.Amount)
			if err != nil {
				return Reconciliation{}, err
			}
			out.Unattributed = total
		}
	}
	if out.Unattributed != 0 {
		out.Problems = append(out.Problems, Problem{
			Severity: "warning", Code: "unattributed-receipt",
			Message: fmt.Sprintf("%s has been received against this batch without being attributed to a tranche. It is counted in the batch total and in no tranche. Attribute it, or it will keep reading as money this tool cannot place.", out.Unattributed.Format()),
		})
	}

	// ── trap 11: no scheme profile is a blocker, not a quiet nought ─────────
	profile, hasProfile := r.Profile(batch.ProfileID)
	if batch.ProfileID == "" || !hasProfile {
		message := "No scheme profile is loaded for this batch, so this tool cannot say what any tranche should be. " +
			"This is NOT a finding that nothing is due. Put the batch on a scheme profile and enter the tranche shares " +
			"from your own sanction order."
		if batch.ProfileID != "" {
			message = fmt.Sprintf("This batch points at scheme profile %q, which is not in this file. %s", batch.ProfileID, message)
		}
		out.Problems = append(out.Problems, Problem{Severity: "blocker", Code: "no-scheme-profile", Message: message})
		out.Draft = true
		out.DraftReason = append(out.DraftReason, "no scheme profile is loaded for this batch")
		out.StuckOn = "No scheme profile — nothing can be computed until one is loaded and its shares entered."
		return out, nil
	}

	out.HasProfile = true
	out.ProfileID, out.ProfileName, out.ProfileVer, out.ProfileSrc = profile.ID, profile.Name, profile.Version, profile.Source

	// ── trap 3: unconfirmed figures are structurally blocking ───────────────
	if unconfirmed := profile.UnconfirmedShares(); len(unconfirmed) > 0 {
		out.Draft = true
		out.DraftReason = append(out.DraftReason,
			fmt.Sprintf("the tranche share has not been confirmed against a document for: %s", strings.Join(unconfirmed, "; ")))
	}
	if !batch.CostConfirmed {
		out.Draft = true
		out.DraftReason = append(out.DraftReason, "the sanctioned cost per trainee has not been confirmed against the sanction order")
	}
	if batch.CostPerTrainee == 0 {
		out.Problems = append(out.Problems, Problem{
			Severity: "blocker", Code: "no-sanctioned-cost",
			Message: "No sanctioned cost per trainee has been entered for this batch, so no expected tranche amount can be computed. This is not a finding that nothing is due.",
		})
	}
	if batch.SanctionedTrainees == 0 {
		out.Problems = append(out.Problems, Problem{
			Severity: "warning", Code: "no-sanctioned-seats",
			Message: "This batch has no sanctioned seat count. A tranche paid on sanctioned seats will compute as nought — which is a gap in the record, not a finding.",
		})
	}
	if total := profile.TotalShareBasisPoints(); total != 10000 {
		severity, note := "warning", "less than the whole cost"
		if total > 10000 {
			severity, note = "blocker", "MORE than the whole cost"
		}
		out.Problems = append(out.Problems, Problem{
			Severity: severity, Code: "shares-do-not-sum",
			Message: fmt.Sprintf("The tranche shares on scheme profile %q add up to %s, %s. Check them against your scheme document: a scheme may legitimately hold back a retention, but a profile part-filled will also look like this.",
				profile.Name, FormatBasisPoints(total), note),
		})
	}

	// Receipts attributed to each milestone, built once.
	byMilestone := map[string][]PaymentEntry{}
	for _, p := range payments {
		if p.MilestoneID != "" {
			byMilestone[p.MilestoneID] = append(byMilestone[p.MilestoneID], p)
		}
	}
	// A receipt attributed to a tranche this profile does not have (for
	// instance after a batch was moved to another profile) is counted in the
	// batch total and in no tranche. Say so rather than let it vanish.
	var orphanIDs []string
	for id := range byMilestone {
		if _, ok := profile.Milestone(id); !ok {
			orphanIDs = append(orphanIDs, id)
		}
	}
	sort.Strings(orphanIDs)
	for _, id := range orphanIDs {
		sum, err := sumPayments(byMilestone[id])
		if err != nil {
			return Reconciliation{}, err
		}
		out.Problems = append(out.Problems, Problem{
			Severity: "warning", Code: "receipt-for-unknown-tranche",
			Message: fmt.Sprintf("%s was received against tranche %q, which scheme profile %q does not have. It is counted in the batch total and in no tranche. Record a correcting receipt that attributes it to a tranche of this profile, or put the batch back on the profile it was received under.", sum.Format(), id, profile.Name),
		})
	}

	expectedTotal := Money(0)
	expectedComputable := true
	for _, m := range profile.Milestones {
		line, problems, err := r.reconcileMilestone(batch, m, evidence, byMilestone[m.ID])
		if err != nil {
			return Reconciliation{}, err
		}
		out.Problems = append(out.Problems, problems...)
		out.Milestones = append(out.Milestones, line)
		if !line.ExpectedKnown {
			expectedComputable = false
			continue
		}
		sum, err := AddMoney(expectedTotal, line.Expected)
		if err != nil {
			return Reconciliation{}, err
		}
		expectedTotal = sum
	}
	out.ExpectedTotal, out.ExpectedComputable = expectedTotal, expectedComputable

	// The expected total is a FLOOR, not the entitlement, whenever a tranche
	// is paid on a population that is still empty: nobody certified yet means
	// the certification tranche computes to nought, and a total that includes
	// that nought reads as if the batch were worth less than it is. Said out
	// loud, because an understated total is the quiet version of "nothing due".
	var floored []string
	for _, l := range out.Milestones {
		if l.ExpectedKnown && l.BasisCount == 0 {
			floored = append(floored, fmt.Sprintf("%s (paid on %s)", l.Name, l.Basis.Label()))
		}
	}
	if len(floored) > 0 {
		out.Problems = append(out.Problems, Problem{
			Severity: "warning", Code: "expected-is-a-floor",
			Message: fmt.Sprintf("The expected total is a FLOOR, not what this batch is finally worth. These tranches compute to nought because nobody is in the population they are paid on yet: %s. As trainees are certified and placed, the expected figure will rise.",
				strings.Join(floored, "; ")),
		})
	}

	outstanding, err := AddMoney(expectedTotal, -out.ReceivedTotal)
	if err != nil {
		return Reconciliation{}, err
	}
	out.OutstandingTotal = outstanding

	out.StuckOn = stuckOn(out.Milestones)
	return out, nil
}

// reconcileMilestone is the per-tranche arithmetic and diagnosis.
func (r *Register) reconcileMilestone(batch Batch, m Milestone, evidence []EvidenceEntry, receipts []PaymentEntry) (MilestoneLine, []Problem, error) {
	problems := []Problem{}
	line := MilestoneLine{
		ID: m.ID, Name: m.Name, Order: m.Order,
		ShareBasisPoints: m.ShareBasisPoints,
		SharePercent:     FormatBasisPoints(m.ShareBasisPoints),
		ShareConfirmed:   m.ShareConfirmed,
		ShareSource:      m.ShareSource,
		Basis:            m.Basis,
		BasisLabel:       m.Basis.Label(),
		Held:             []string{},
		Missing:          []MissingItem{},
		Anomalies:        []string{},
		Receipts:         len(receipts),
	}

	pop := population(batch, evidence)
	line.BasisCount = basisCount(pop, m.Basis)

	// Evidence completeness, document by document.
	active := batch.ActiveTrainees()
	for _, req := range m.Requires {
		label := r.KindLabel(req.Kind)
		if !r.KnownKind(req.Kind) {
			problems = append(problems, Problem{
				Severity: "blocker", Code: "unknown-evidence-kind",
				Message: fmt.Sprintf("Tranche %q requires document kind %q, which is no longer in the evidence catalogue. This tool cannot tell whether you hold it. Add the kind back, or edit the scheme profile.", m.Name, req.Kind),
			})
			line.Missing = append(line.Missing, MissingItem{
				Kind: req.Kind, Label: label, PerTrainee: req.PerTrainee,
				Note: "not in the evidence catalogue — this tool cannot check it",
			})
			continue
		}
		if !req.PerTrainee {
			if hasBatchEvidence(evidence, req.Kind) {
				line.Held = append(line.Held, label+" (batch level)")
				continue
			}
			line.Missing = append(line.Missing, MissingItem{Kind: req.Kind, Label: label, Note: req.Note})
			continue
		}
		var missingFor []string
		for _, t := range active {
			if !hasTraineeEvidence(evidence, req.Kind, t.ID) {
				missingFor = append(missingFor, t.ID)
			}
		}
		if len(active) == 0 {
			line.Missing = append(line.Missing, MissingItem{
				Kind: req.Kind, Label: label, PerTrainee: true, Of: 0,
				Note: "there is nobody on the roster to hold this for — add the trainees",
			})
			continue
		}
		if len(missingFor) == 0 {
			line.Held = append(line.Held, fmt.Sprintf("%s for all %d trainees", label, len(active)))
			continue
		}
		sort.Strings(missingFor)
		line.Missing = append(line.Missing, MissingItem{
			Kind: req.Kind, Label: label, PerTrainee: true,
			MissingFor: missingFor, Of: len(active), Note: req.Note,
		})
	}
	line.EvidenceComplete = len(line.Missing) == 0

	// Money received against this tranche, by replay.
	received, err := sumPayments(receipts)
	if err != nil {
		return MilestoneLine{}, nil, err
	}
	line.Received = received

	// Expected amount. Unset share and nought cost are different states and
	// both are reported rather than shown as nought due.
	if m.ShareBasisPoints == 0 || batch.CostPerTrainee == 0 {
		line.ExpectedKnown = false
	} else {
		perTranche, err := ShareOf(batch.CostPerTrainee, int64(m.ShareBasisPoints))
		if err != nil {
			return MilestoneLine{}, nil, fmt.Errorf("tranche %q: %w", m.Name, err)
		}
		expected, err := Times(perTranche, line.BasisCount)
		if err != nil {
			return MilestoneLine{}, nil, fmt.Errorf("tranche %q: %w", m.Name, err)
		}
		line.Expected, line.ExpectedKnown = expected, true
		outstanding, err := AddMoney(expected, -received)
		if err != nil {
			return MilestoneLine{}, nil, err
		}
		line.Outstanding = outstanding
	}

	line.Status = diagnose(line, m)
	line.Diagnosis = diagnosisSentence(line, m, batch)

	if line.Status == StatusPaidWithoutEvidence {
		problems = append(problems, Problem{
			Severity: "anomaly", Code: "paid-without-evidence",
			Message: fmt.Sprintf("%s has been received against tranche %q, but its evidence is incomplete: %s. This tool does not reconcile that away. Either the receipt is attributed to the wrong tranche, or you hold evidence you have not recorded here, or the funder released against something you cannot evidence — and the third case is the one that gets recovered.",
				line.Received.Format(), m.Name, describeMissing(line.Missing)),
		})
		line.Anomalies = append(line.Anomalies, "money received while evidence is incomplete")
	}
	if line.Status == StatusOverReceived {
		problems = append(problems, Problem{
			Severity: "anomaly", Code: "over-received",
			Message: fmt.Sprintf("Tranche %q has received %s against an expected %s, computed on %d %s. Check the tranche share, the paying population and whether a receipt is attributed to the wrong tranche.",
				m.Name, line.Received.Format(), line.Expected.Format(), line.BasisCount, m.Basis.Label()),
		})
		line.Anomalies = append(line.Anomalies, "received more than expected")
	}
	if line.Status == StatusNetRecovered {
		problems = append(problems, Problem{
			Severity: "anomaly", Code: "net-recovered",
			Message: fmt.Sprintf("Recoveries against tranche %q exceed what was received: the tranche stands at %s.", m.Name, line.Received.Format()),
		})
		line.Anomalies = append(line.Anomalies, "recoveries exceed receipts")
	}
	return line, problems, nil
}

// diagnose turns the facts into one status. The order matters: an anomaly
// outranks a clean reading of the same numbers.
func diagnose(line MilestoneLine, m Milestone) MilestoneStatus {
	if line.Received < 0 {
		return StatusNetRecovered
	}
	if !line.EvidenceComplete {
		if line.Received > 0 {
			return StatusPaidWithoutEvidence
		}
		return StatusBlocked
	}
	if m.ShareBasisPoints == 0 {
		return StatusShareNotSet
	}
	if !line.ExpectedKnown {
		return StatusShareNotSet
	}
	if line.Expected == 0 && line.BasisCount == 0 {
		if line.Received > 0 {
			return StatusOverReceived
		}
		return StatusNotDueYet
	}
	switch {
	case line.Received == 0:
		return StatusDue
	case line.Received < line.Expected:
		return StatusPartReceived
	case line.Received == line.Expected:
		return StatusSettled
	default:
		return StatusOverReceived
	}
}

// diagnosisSentence is the sentence the operator reads. It names the exact
// missing document, never "incomplete".
func diagnosisSentence(line MilestoneLine, m Milestone, batch Batch) string {
	switch line.Status {
	case StatusNetRecovered:
		return fmt.Sprintf("Recoveries have taken this tranche to %s. Check the recovery lines in the payment register.", line.Received.Format())
	case StatusBlocked:
		return fmt.Sprintf("Stuck on: %s. Nothing has been received against this tranche.", describeMissing(line.Missing))
	case StatusPaidWithoutEvidence:
		return fmt.Sprintf("%s received, but still missing: %s. Do not treat this tranche as closed.", line.Received.Format(), describeMissing(line.Missing))
	case StatusShareNotSet:
		if batch.CostPerTrainee == 0 {
			return "Evidence is complete, but no sanctioned cost per trainee has been entered, so no amount can be computed. This is not nought due."
		}
		return fmt.Sprintf("Evidence is complete, but the share for this tranche has not been entered from your scheme document. This is not nought due. Enter it on scheme profile %q.", m.Name)
	case StatusNotDueYet:
		return fmt.Sprintf("Evidence is complete, but the paying population is nought: this tranche is paid on %s, and there are none yet.", m.Basis.Label())
	case StatusDue:
		return fmt.Sprintf("Evidence is complete and %s is expected on %d %s. Nothing has been received.", line.Expected.Format(), line.BasisCount, m.Basis.Label())
	case StatusPartReceived:
		return fmt.Sprintf("%s of %s received; %s outstanding across %d receipt(s).", line.Received.Format(), line.Expected.Format(), line.Outstanding.Format(), line.Receipts)
	case StatusSettled:
		return fmt.Sprintf("%s expected and %s received. Settled on this tool's figures — the portal remains the system of record.", line.Expected.Format(), line.Received.Format())
	case StatusOverReceived:
		return fmt.Sprintf("%s received against an expected %s.", line.Received.Format(), line.Expected.Format())
	}
	return ""
}

func describeMissing(missing []MissingItem) string {
	parts := make([]string, 0, len(missing))
	for _, m := range missing {
		parts = append(parts, m.Describe())
	}
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, "; ")
}

// stuckOn is the headline: the first tranche in scheme order that is not
// moving, and why. An anomaly outranks a block, because an anomaly is a
// finding the operator has to act on before the block matters.
func stuckOn(lines []MilestoneLine) string {
	for _, l := range lines {
		if l.Status == StatusPaidWithoutEvidence || l.Status == StatusOverReceived || l.Status == StatusNetRecovered {
			return fmt.Sprintf("%s — %s: %s", l.Status.Label(), l.Name, l.Diagnosis)
		}
	}
	for _, l := range lines {
		if l.Status == StatusBlocked {
			return fmt.Sprintf("%s is stuck on: %s", l.Name, describeMissing(l.Missing))
		}
	}
	for _, l := range lines {
		if l.Status == StatusShareNotSet {
			return fmt.Sprintf("%s cannot be computed: the tranche share has not been entered from your scheme document.", l.Name)
		}
	}
	for _, l := range lines {
		if l.Status == StatusDue || l.Status == StatusPartReceived {
			return fmt.Sprintf("%s: %s", l.Name, l.Diagnosis)
		}
	}
	return ""
}

// ---------- populations and evidence lookups ----------

func population(batch Batch, evidence []EvidenceEntry) Population {
	pop := Population{Sanctioned: batch.SanctionedTrainees, Enrolled: len(batch.Trainees)}
	for _, t := range batch.Trainees {
		if t.DroppedOut {
			pop.DroppedOut++
			continue
		}
		pop.Active++
		if hasTraineeEvidence(evidence, "certification", t.ID) {
			pop.Certified++
		}
		if hasTraineeEvidence(evidence, "placement", t.ID) {
			pop.Placed++
		}
	}
	return pop
}

func basisCount(pop Population, basis Basis) int {
	switch basis {
	case BasisEnrolled:
		return pop.Enrolled
	case BasisActive:
		return pop.Active
	case BasisCertified:
		return pop.Certified
	case BasisPlaced:
		return pop.Placed
	default:
		return pop.Sanctioned
	}
}

func hasBatchEvidence(evidence []EvidenceEntry, kind EvidenceKind) bool {
	for _, e := range evidence {
		if e.Kind == kind && e.TraineeID == "" {
			return true
		}
	}
	return false
}

func hasTraineeEvidence(evidence []EvidenceEntry, kind EvidenceKind, traineeID string) bool {
	for _, e := range evidence {
		if e.Kind == kind && e.TraineeID == traineeID {
			return true
		}
	}
	return false
}

// droppedOutAnomalies finds documents recorded against somebody who left. A
// certificate or a placement proof for a trainee the roster says dropped out is
// either a wrong roster or a wrong document, and a claim built on it is the
// kind that gets recovered. It is never quietly absorbed: a dropped-out trainee
// is outside the required population, so without this check the evidence would
// simply vanish from the reconciliation.
func droppedOutAnomalies(batch Batch, evidence []EvidenceEntry, r *Register) []Problem {
	problems := []Problem{}
	for _, t := range batch.Trainees {
		if !t.DroppedOut {
			continue
		}
		var kinds []string
		for _, e := range evidence {
			if e.TraineeID == t.ID {
				kinds = append(kinds, r.KindLabel(e.Kind))
			}
		}
		if len(kinds) == 0 {
			continue
		}
		sort.Strings(kinds)
		problems = append(problems, Problem{
			Severity: "anomaly", Code: "evidence-for-dropped-out-trainee",
			Message: fmt.Sprintf("Trainee %q is marked as dropped out on %s, but these documents are recorded against them: %s. They are outside every per-trainee requirement and outside every paying population, so this evidence counts towards nothing. Either the roster is wrong or the document is.",
				t.ID, t.DroppedOutOn, strings.Join(kinds, ", ")),
		})
	}
	return problems
}

func sumPayments(payments []PaymentEntry) (Money, error) {
	amounts := make([]Money, 0, len(payments))
	for _, p := range payments {
		amounts = append(amounts, p.Amount)
	}
	return AddMoney(amounts...)
}

func filterEvidenceTo(entries []EvidenceEntry, asOf Date) []EvidenceEntry {
	if asOf.Zero() {
		return entries
	}
	out := make([]EvidenceEntry, 0, len(entries))
	for _, e := range entries {
		if e.AssertedOn.Zero() || !e.AssertedOn.After(asOf) {
			out = append(out, e)
		}
	}
	return out
}

func filterPaymentsTo(entries []PaymentEntry, asOf Date) []PaymentEntry {
	if asOf.Zero() {
		return entries
	}
	out := make([]PaymentEntry, 0, len(entries))
	for _, p := range entries {
		if p.AssertedOn.Zero() || !p.AssertedOn.After(asOf) {
			out = append(out, p)
		}
	}
	return out
}

// Portfolio is every batch reconciled, worst first, for the landing view.
func (r *Register) Portfolio(asOf Date) ([]Reconciliation, error) {
	out := make([]Reconciliation, 0, len(r.Batches))
	for _, b := range r.Batches {
		rec, err := r.Reconcile(b.ID, asOf)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	sort.SliceStable(out, func(a, b int) bool {
		return severityRank(out[a]) < severityRank(out[b])
	})
	return out, nil
}

// severityRank orders the portfolio so the batches that need somebody today
// come first: anomalies, then blockers, then the merely unpaid.
func severityRank(rec Reconciliation) int {
	for _, p := range rec.Problems {
		if p.Severity == "anomaly" {
			return 0
		}
	}
	for _, p := range rec.Problems {
		if p.Severity == "blocker" {
			return 1
		}
	}
	for _, l := range rec.Milestones {
		if l.Status == StatusBlocked {
			return 2
		}
	}
	if rec.OutstandingTotal > 0 {
		return 3
	}
	return 4
}
