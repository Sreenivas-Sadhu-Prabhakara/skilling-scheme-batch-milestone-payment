package batches

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Register is everything the tool holds: the provider's own details, the
// scheme profiles, the evidence catalogue, the batches and their rosters, and
// the two append-only registers — evidence and payments.
//
// ─────────────────────────────────────────────────────────────────────────────
// THIS IS THE PROVIDER'S OWN RECORD. IT IS NOT SDMS.
// ─────────────────────────────────────────────────────────────────────────────
//
// Nothing here is read from, written to, or checked against the Skill India
// Digital Hub / SDMS or any state skill-mission MIS. The tool makes no
// outbound network call of any kind and holds no portal credentials. The
// portal remains the system of record for what has actually been uploaded,
// approved and released. This register holds what the PROVIDER recorded, so
// that the provider can see which tranche is stuck on which missing document
// before the portal tells them — and nothing in it should ever be read as a
// portal status.
type Register struct {
	Provider   Provider          `json:"provider"`
	Profiles   []SchemeProfile   `json:"profiles"`
	Catalogue  []EvidenceKindDef `json:"evidenceCatalogue"`
	Batches    []Batch           `json:"batches"`
	Evidence   []EvidenceEntry   `json:"evidence"`
	Payments   []PaymentEntry    `json:"payments"`
	NextSeq    int               `json:"nextSeq"`
	DataNotice string            `json:"dataNotice"`
}

// Provider is who is keeping the record, printed on exports so a sheet handed
// to a funder says whose it is.
type Provider struct {
	Name          string `json:"name"`
	Centre        string `json:"centre"`
	SPOCName      string `json:"spocName"`
	SchemeBodyRef string `json:"schemeBodyRef"` // the provider's own registration or PIA reference, in their words
}

// Batch is one sanctioned batch of trainees.
type Batch struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ProfileID string `json:"profileId"`
	JobRole   string `json:"jobRole"`
	// QPCode is the qualification pack code from the sanction order, recorded
	// as typed. This tool ships no QP list and validates nothing about it.
	QPCode string `json:"qpCode"`

	SanctionedTrainees int   `json:"sanctionedTrainees"`
	CostPerTrainee     Money `json:"costPerTrainee"`
	// CostSource names where the per-trainee cost came from, in the operator's
	// words, and CostConfirmed is their statement that they checked it.
	CostSource    string `json:"costSource"`
	CostConfirmed bool   `json:"costConfirmed"`

	SanctionRef string `json:"sanctionRef"`
	StartedOn   Date   `json:"startedOn"`
	EndedOn     Date   `json:"endedOn"`
	Note        string `json:"note"`

	Trainees []Trainee `json:"trainees"`
}

// Trainee is one person on the batch roster.
//
// The roster is the provider's own working list and stays editable — it is not
// the append-only part of this tool. What is append-only is every piece of
// evidence and every rupee received against this batch.
type Trainee struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	EnrolledOn Date   `json:"enrolledOn"`
	// DroppedOut and DroppedOutOn record that the trainee left. A dropped-out
	// trainee is out of the population a per-trainee document is required of,
	// and placement or certification evidence recorded against one is an
	// anomaly the reconciliation names rather than absorbs.
	DroppedOut   bool   `json:"droppedOut"`
	DroppedOutOn Date   `json:"droppedOutOn"`
	Note         string `json:"note"`
}

// EvidenceEntry is one line of the append-only evidence register.
//
// There is no edit path and no delete path. A correction is a NEW entry that
// names the entry it supersedes, and a withdrawal is a superseding entry with
// Void set. RecordedAt is stamped by the tool and never accepted from a
// caller, so an entry cannot be back-dated; AssertedOn is the date the
// operator says the document itself bears, and the two are separate fields on
// purpose.
type EvidenceEntry struct {
	Seq       int          `json:"seq"`
	BatchID   string       `json:"batchId"`
	TraineeID string       `json:"traineeId"` // empty for a batch-level document
	Kind      EvidenceKind `json:"kind"`

	// Reference is where the document itself is kept: a file path, a folder, a
	// register page, a sentence. The document is never copied into this tool.
	Reference string `json:"reference"`

	AssertedOn Date      `json:"assertedOn"` // the date on the document, as the operator reads it
	RecordedAt time.Time `json:"recordedAt"` // when this line was written, stamped by the tool
	RecordedBy string    `json:"recordedBy"`

	Supersedes int    `json:"supersedes"` // 0, or the Seq of the entry this one replaces
	Void       bool   `json:"void"`       // a superseding entry that withdraws rather than replaces
	Reason     string `json:"reason"`     // why the correction was made
	Note       string `json:"note"`
}

// PaymentEntry is one line of the append-only payment register: money actually
// received, or recovered.
//
// A negative amount is a recovery or clawback. Balances are never stored: they
// are derived by replaying these entries, every time they are shown.
type PaymentEntry struct {
	Seq     int    `json:"seq"`
	BatchID string `json:"batchId"`
	// MilestoneID is which tranche the operator attributes the receipt to. An
	// empty one is a receipt they could not attribute, which is reported as
	// exactly that rather than spread across tranches.
	MilestoneID string `json:"milestoneId"`
	Amount      Money  `json:"amount"`
	Reference   string `json:"reference"` // UTR or advice number from the bank statement

	AssertedOn Date      `json:"assertedOn"` // the value date on the advice, as the operator reads it
	RecordedAt time.Time `json:"recordedAt"`
	RecordedBy string    `json:"recordedBy"`

	Supersedes int    `json:"supersedes"`
	Void       bool   `json:"void"`
	Reason     string `json:"reason"`
	Note       string `json:"note"`
}

// New starts an empty register with the starting profiles and the starting
// evidence catalogue.
func New() *Register {
	r := &Register{
		Profiles:  DefaultProfiles(),
		Catalogue: DefaultEvidenceCatalogue(),
		Batches:   []Batch{},
		Evidence:  []EvidenceEntry{},
		Payments:  []PaymentEntry{},
		NextSeq:   1,
		DataNotice: "This file is the provider's own parallel record. It is not SDMS and not a state MIS. " +
			"Nothing in it has been read from or written to any portal.",
	}
	r.Normalise()
	return r
}

// Normalise tidies a loaded register and repairs the sequence counter, so a
// hand-edited file cannot produce two entries with the same Seq.
func (r *Register) Normalise() {
	if r.Profiles == nil {
		r.Profiles = []SchemeProfile{}
	}
	if r.Catalogue == nil || len(r.Catalogue) == 0 {
		r.Catalogue = DefaultEvidenceCatalogue()
	}
	if r.Batches == nil {
		r.Batches = []Batch{}
	}
	if r.Evidence == nil {
		r.Evidence = []EvidenceEntry{}
	}
	if r.Payments == nil {
		r.Payments = []PaymentEntry{}
	}
	for i := range r.Profiles {
		r.Profiles[i].Normalise()
	}
	for i := range r.Catalogue {
		r.Catalogue[i].Kind = EvidenceKind(slugify(string(r.Catalogue[i].Kind)))
		r.Catalogue[i].Label = strings.TrimSpace(r.Catalogue[i].Label)
	}
	for i := range r.Batches {
		r.Batches[i].normalise()
	}
	highest := 0
	for _, e := range r.Evidence {
		if e.Seq > highest {
			highest = e.Seq
		}
	}
	for _, p := range r.Payments {
		if p.Seq > highest {
			highest = p.Seq
		}
	}
	if r.NextSeq <= highest {
		r.NextSeq = highest + 1
	}
	sort.SliceStable(r.Evidence, func(a, b int) bool { return r.Evidence[a].Seq < r.Evidence[b].Seq })
	sort.SliceStable(r.Payments, func(a, b int) bool { return r.Payments[a].Seq < r.Payments[b].Seq })
}

func (b *Batch) normalise() {
	b.ID = slugify(b.ID)
	b.Name = strings.TrimSpace(b.Name)
	b.ProfileID = slugify(b.ProfileID)
	b.JobRole = strings.TrimSpace(b.JobRole)
	b.QPCode = strings.TrimSpace(b.QPCode)
	b.CostSource = strings.TrimSpace(b.CostSource)
	b.SanctionRef = strings.TrimSpace(b.SanctionRef)
	b.Note = strings.TrimSpace(b.Note)
	if b.Trainees == nil {
		b.Trainees = []Trainee{}
	}
	for i := range b.Trainees {
		b.Trainees[i].ID = slugify(b.Trainees[i].ID)
		b.Trainees[i].Name = strings.TrimSpace(b.Trainees[i].Name)
		b.Trainees[i].Note = strings.TrimSpace(b.Trainees[i].Note)
	}
}

// ---------- lookups ----------

// Profile finds a scheme profile by id.
func (r *Register) Profile(id string) (SchemeProfile, bool) {
	for _, p := range r.Profiles {
		if p.ID == id {
			return p, true
		}
	}
	return SchemeProfile{}, false
}

// Batch finds a batch by id.
func (r *Register) Batch(id string) (Batch, bool) {
	for _, b := range r.Batches {
		if b.ID == id {
			return b, true
		}
	}
	return Batch{}, false
}

// KindLabel is how an evidence kind reads for a human, falling back to the
// slug itself for a kind that is required but is no longer in the catalogue —
// which the reconciliation reports as a problem rather than hiding.
func (r *Register) KindLabel(kind EvidenceKind) string {
	for _, def := range r.Catalogue {
		if def.Kind == kind {
			return def.Label
		}
	}
	return string(kind)
}

// KnownKind reports whether a kind is in the catalogue.
func (r *Register) KnownKind(kind EvidenceKind) bool {
	for _, def := range r.Catalogue {
		if def.Kind == kind {
			return true
		}
	}
	return false
}

// Trainee finds one trainee on a batch.
func (b Batch) Trainee(id string) (Trainee, bool) {
	for _, t := range b.Trainees {
		if t.ID == id {
			return t, true
		}
	}
	return Trainee{}, false
}

// ActiveTrainees is the roster minus everybody who dropped out — the
// population a per-trainee document is required of.
func (b Batch) ActiveTrainees() []Trainee {
	out := make([]Trainee, 0, len(b.Trainees))
	for _, t := range b.Trainees {
		if !t.DroppedOut {
			out = append(out, t)
		}
	}
	return out
}

// ---------- the mutable parts: profiles, catalogue, batches, roster ----------

// PutProfile adds or replaces a scheme profile. Profiles are settings, not a
// register: the operator is meant to correct a share they typed wrongly.
func (r *Register) PutProfile(p SchemeProfile) (SchemeProfile, error) {
	p.Normalise()
	if err := p.Validate(r.Catalogue); err != nil {
		return SchemeProfile{}, err
	}
	for i := range r.Profiles {
		if r.Profiles[i].ID == p.ID {
			r.Profiles[i] = p
			return p, nil
		}
	}
	r.Profiles = append(r.Profiles, p)
	return p, nil
}

// RemoveProfile deletes a profile, refusing while a batch still points at it —
// a batch whose profile vanished would reconcile against nothing, and this
// tool refuses to produce that state by accident.
func (r *Register) RemoveProfile(id string) error {
	id = slugify(id)
	for _, b := range r.Batches {
		if b.ProfileID == id {
			return fmt.Errorf("batch %q is on this scheme profile; move it to another profile first", b.Name)
		}
	}
	for i := range r.Profiles {
		if r.Profiles[i].ID == id {
			r.Profiles = append(r.Profiles[:i], r.Profiles[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no scheme profile %q", id)
}

// PutEvidenceKind adds or relabels a kind in the catalogue.
func (r *Register) PutEvidenceKind(def EvidenceKindDef) (EvidenceKindDef, error) {
	def.Kind = EvidenceKind(slugify(string(def.Kind)))
	def.Label = strings.TrimSpace(def.Label)
	if def.Kind == "" {
		return def, fmt.Errorf("an evidence kind needs an id made of letters, digits and hyphens")
	}
	if def.Label == "" {
		return def, fmt.Errorf("evidence kind %q needs a label", def.Kind)
	}
	for i := range r.Catalogue {
		if r.Catalogue[i].Kind == def.Kind {
			r.Catalogue[i] = def
			return def, nil
		}
	}
	r.Catalogue = append(r.Catalogue, def)
	return def, nil
}

// PutBatch adds or replaces a batch, keeping the roster of an existing one
// unless the caller sent trainees.
func (r *Register) PutBatch(b Batch) (Batch, error) {
	b.normalise()
	if b.ID == "" {
		return Batch{}, fmt.Errorf("a batch needs an id made of letters, digits and hyphens")
	}
	if b.Name == "" {
		return Batch{}, fmt.Errorf("batch %q needs a name", b.ID)
	}
	if b.SanctionedTrainees < 0 {
		return Batch{}, fmt.Errorf("batch %q cannot have %d sanctioned seats", b.Name, b.SanctionedTrainees)
	}
	if b.CostPerTrainee < 0 {
		return Batch{}, fmt.Errorf("batch %q cannot have a negative sanctioned cost per trainee", b.Name)
	}
	if b.ProfileID != "" {
		if _, ok := r.Profile(b.ProfileID); !ok {
			return Batch{}, fmt.Errorf("no scheme profile %q; create it before putting a batch on it", b.ProfileID)
		}
	}
	if !b.StartedOn.Zero() && !b.EndedOn.Zero() && b.EndedOn.Before(b.StartedOn) {
		return Batch{}, fmt.Errorf("batch %q ends on %s, before it starts on %s", b.Name, b.EndedOn, b.StartedOn)
	}
	for i := range r.Batches {
		if r.Batches[i].ID == b.ID {
			if len(b.Trainees) == 0 {
				b.Trainees = r.Batches[i].Trainees
			}
			r.Batches[i] = b
			return b, nil
		}
	}
	r.Batches = append(r.Batches, b)
	return b, nil
}

// RemoveBatch deletes a batch, refusing while evidence or payments reference
// it. Deleting a batch that has a payment against it would delete part of the
// payment register, which this tool does not do.
func (r *Register) RemoveBatch(id string) error {
	id = slugify(id)
	for _, e := range r.Evidence {
		if e.BatchID == id {
			return fmt.Errorf("batch %q has evidence recorded against it; the evidence register is append-only, so the batch stays", id)
		}
	}
	for _, p := range r.Payments {
		if p.BatchID == id {
			return fmt.Errorf("batch %q has payments recorded against it; the payment register is append-only, so the batch stays", id)
		}
	}
	for i := range r.Batches {
		if r.Batches[i].ID == id {
			r.Batches = append(r.Batches[:i], r.Batches[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no batch %q", id)
}

// PutTrainee adds or updates one trainee on a batch roster.
func (r *Register) PutTrainee(batchID string, t Trainee) (Trainee, error) {
	batchID = slugify(batchID)
	t.ID = slugify(t.ID)
	t.Name = strings.TrimSpace(t.Name)
	if t.ID == "" {
		return t, fmt.Errorf("a trainee needs an id made of letters, digits and hyphens — use your own roll number, never an Aadhaar number")
	}
	if t.DroppedOut && t.DroppedOutOn.Zero() {
		return t, fmt.Errorf("trainee %q is marked as dropped out but has no date; record the date they left", t.ID)
	}
	for i := range r.Batches {
		if r.Batches[i].ID != batchID {
			continue
		}
		for j := range r.Batches[i].Trainees {
			if r.Batches[i].Trainees[j].ID == t.ID {
				r.Batches[i].Trainees[j] = t
				return t, nil
			}
		}
		r.Batches[i].Trainees = append(r.Batches[i].Trainees, t)
		return t, nil
	}
	return t, fmt.Errorf("no batch %q", batchID)
}

// RemoveTrainee takes a trainee off a roster, refusing while evidence names
// them.
func (r *Register) RemoveTrainee(batchID, traineeID string) error {
	batchID, traineeID = slugify(batchID), slugify(traineeID)
	for _, e := range r.Evidence {
		if e.BatchID == batchID && e.TraineeID == traineeID {
			return fmt.Errorf("trainee %q has evidence recorded against them; mark them as dropped out instead of removing them", traineeID)
		}
	}
	for i := range r.Batches {
		if r.Batches[i].ID != batchID {
			continue
		}
		for j := range r.Batches[i].Trainees {
			if r.Batches[i].Trainees[j].ID == traineeID {
				r.Batches[i].Trainees = append(r.Batches[i].Trainees[:j], r.Batches[i].Trainees[j+1:]...)
				return nil
			}
		}
		return fmt.Errorf("no trainee %q on batch %q", traineeID, batchID)
	}
	return fmt.Errorf("no batch %q", batchID)
}

// ---------- the append-only registers ----------

// now is the clock the registers stamp with. It is a variable so a test can
// freeze it; nothing in the interface can set it.
var now = time.Now

// AppendEvidence writes one line of the evidence register. Seq and RecordedAt
// are the tool's, never the caller's.
func (r *Register) AppendEvidence(in EvidenceEntry) (EvidenceEntry, error) {
	in.BatchID, in.TraineeID = slugify(in.BatchID), slugify(in.TraineeID)
	in.Kind = EvidenceKind(slugify(string(in.Kind)))
	in.Reference, in.Note, in.Reason = strings.TrimSpace(in.Reference), strings.TrimSpace(in.Note), strings.TrimSpace(in.Reason)
	in.RecordedBy = strings.TrimSpace(in.RecordedBy)

	batch, ok := r.Batch(in.BatchID)
	if !ok {
		return EvidenceEntry{}, fmt.Errorf("no batch %q", in.BatchID)
	}
	if in.Kind == "" {
		return EvidenceEntry{}, fmt.Errorf("an evidence line needs a document kind")
	}
	if !r.KnownKind(in.Kind) {
		return EvidenceEntry{}, fmt.Errorf("%q is not in the evidence catalogue; add it there first", in.Kind)
	}
	if in.TraineeID != "" {
		if _, ok := batch.Trainee(in.TraineeID); !ok {
			return EvidenceEntry{}, fmt.Errorf("no trainee %q on batch %q", in.TraineeID, batch.Name)
		}
	}
	if err := r.checkSupersedes(in.Supersedes, in.Void, in.Reason, func(seq int) (string, bool) {
		for _, e := range r.Evidence {
			if e.Seq == seq {
				return e.BatchID, true
			}
		}
		return "", false
	}, in.BatchID, "evidence"); err != nil {
		return EvidenceEntry{}, err
	}

	in.Seq = r.NextSeq
	r.NextSeq++
	in.RecordedAt = now().UTC().Truncate(time.Second)
	r.Evidence = append(r.Evidence, in)
	return in, nil
}

// AppendPayment writes one line of the payment register.
func (r *Register) AppendPayment(in PaymentEntry) (PaymentEntry, error) {
	in.BatchID, in.MilestoneID = slugify(in.BatchID), slugify(in.MilestoneID)
	in.Reference, in.Note, in.Reason = strings.TrimSpace(in.Reference), strings.TrimSpace(in.Note), strings.TrimSpace(in.Reason)
	in.RecordedBy = strings.TrimSpace(in.RecordedBy)

	batch, ok := r.Batch(in.BatchID)
	if !ok {
		return PaymentEntry{}, fmt.Errorf("no batch %q", in.BatchID)
	}
	if in.Amount == 0 && !in.Void {
		return PaymentEntry{}, fmt.Errorf("a payment line of nought rupees records nothing; use a recovery (a negative amount) or do not write the line")
	}
	// An unattributable receipt is allowed and reported as such. A receipt
	// attributed to a milestone the batch's profile does not have is refused,
	// because it would otherwise sit outside every tranche and look like it
	// had been accounted for.
	if in.MilestoneID != "" {
		profile, ok := r.Profile(batch.ProfileID)
		if !ok {
			return PaymentEntry{}, fmt.Errorf("batch %q has no scheme profile, so there is no milestone %q to attribute this receipt to; record it unattributed, or put the batch on a profile first", batch.Name, in.MilestoneID)
		}
		if _, ok := profile.Milestone(in.MilestoneID); !ok {
			return PaymentEntry{}, fmt.Errorf("scheme profile %q has no milestone %q", profile.Name, in.MilestoneID)
		}
	}
	if err := r.checkSupersedes(in.Supersedes, in.Void, in.Reason, func(seq int) (string, bool) {
		for _, p := range r.Payments {
			if p.Seq == seq {
				return p.BatchID, true
			}
		}
		return "", false
	}, in.BatchID, "payment"); err != nil {
		return PaymentEntry{}, err
	}

	in.Seq = r.NextSeq
	r.NextSeq++
	in.RecordedAt = now().UTC().Truncate(time.Second)
	r.Payments = append(r.Payments, in)
	return in, nil
}

// checkSupersedes enforces the one rule that makes a correction a correction:
// it names a real earlier line of the same register and the same batch, says
// why, and is not already superseded by something else.
func (r *Register) checkSupersedes(seq int, void bool, reason string, lookup func(int) (string, bool), batchID, which string) error {
	if seq == 0 {
		if void {
			return fmt.Errorf("a withdrawal has to name the %s line it withdraws", which)
		}
		return nil
	}
	if seq < 0 {
		return fmt.Errorf("%d is not a %s line number", seq, which)
	}
	owner, ok := lookup(seq)
	if !ok {
		return fmt.Errorf("there is no %s line %d to correct", which, seq)
	}
	if owner != batchID {
		return fmt.Errorf("%s line %d belongs to another batch", which, seq)
	}
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("a correction has to say why; give a reason for superseding %s line %d", which, seq)
	}
	if other, found := r.supersededBy(seq, which); found {
		return fmt.Errorf("%s line %d has already been superseded by line %d", which, seq, other)
	}
	return nil
}

func (r *Register) supersededBy(seq int, which string) (int, bool) {
	if which == "evidence" {
		for _, e := range r.Evidence {
			if e.Supersedes == seq {
				return e.Seq, true
			}
		}
		return 0, false
	}
	for _, p := range r.Payments {
		if p.Supersedes == seq {
			return p.Seq, true
		}
	}
	return 0, false
}

// ---------- replay ----------

// EffectiveEvidence replays the evidence register for one batch and returns
// the lines that still stand: nothing superseding them, and not withdrawn.
//
// Nothing is ever removed from r.Evidence. This is derivation, not deletion,
// and the whole chain stays visible in the register view.
func (r *Register) EffectiveEvidence(batchID string) []EvidenceEntry {
	superseded := map[int]bool{}
	for _, e := range r.Evidence {
		if e.Supersedes != 0 {
			superseded[e.Supersedes] = true
		}
	}
	out := []EvidenceEntry{}
	for _, e := range r.Evidence {
		if e.BatchID != batchID || superseded[e.Seq] || e.Void {
			continue
		}
		out = append(out, e)
	}
	return out
}

// EffectivePayments replays the payment register for one batch the same way.
func (r *Register) EffectivePayments(batchID string) []PaymentEntry {
	superseded := map[int]bool{}
	for _, p := range r.Payments {
		if p.Supersedes != 0 {
			superseded[p.Supersedes] = true
		}
	}
	out := []PaymentEntry{}
	for _, p := range r.Payments {
		if p.BatchID != batchID || superseded[p.Seq] || p.Void {
			continue
		}
		out = append(out, p)
	}
	return out
}

// BatchEvidenceHistory is every evidence line for a batch, standing or not,
// newest first, with the correction chain shown.
func (r *Register) BatchEvidenceHistory(batchID string) []EvidenceEntry {
	out := []EvidenceEntry{}
	for _, e := range r.Evidence {
		if e.BatchID == batchID {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Seq > out[b].Seq })
	return out
}

// BatchPaymentHistory is every payment line for a batch, newest first.
func (r *Register) BatchPaymentHistory(batchID string) []PaymentEntry {
	out := []PaymentEntry{}
	for _, p := range r.Payments {
		if p.BatchID == batchID {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Seq > out[b].Seq })
	return out
}
