package batches

import (
	"fmt"
	"sort"
	"strings"
)

// This is the ONE file in this tool that holds scheme parameters: the tranche
// splits, the milestone definitions and the evidence each milestone needs.
// Nothing anywhere else in the tool hardcodes a percentage or a milestone.
//
// ─────────────────────────────────────────────────────────────────────────────
// WHY THIS TOOL SHIPS NO UNSOURCED TRANCHE PERCENTAGES
// ─────────────────────────────────────────────────────────────────────────────
//
// The one exception is the PMKVY 4.0 Short Term Training profile, whose shares
// come from section 4.2 of the published guidelines and name that source on
// every milestone. Even those ship UNCONFIRMED, so they are DRAFT until the
// operator checks them against the batch's sanction order.
//
// Tranche splits and milestone definitions are scheme parameters, not
// constants. They differ between PMKVY editions, between the centrally
// sponsored and the state-engaged components, between Short Term Training and
// Recognition of Prior Learning, and between one state skill mission's MIS and
// the next — and they have been revised across PMKVY editions.
//
// A percentage this tool could not attribute to the document that governs YOUR
// batch would be worse than no percentage at all, because it would look
// authoritative on a reconciliation sheet. So the shipped profiles are
// TEMPLATES: the milestone structure and the evidence checklist are there, and
// every share is zero and unconfirmed until the operator types in the figure
// from the sanction order, Project Implementing Agency agreement or scheme
// guidelines that actually applies to the batch in front of them.
//
// An unconfirmed figure is structurally blocking. While any share a batch
// relies on is unconfirmed, every reconciliation for that batch is stamped
// DRAFT, and the tool says so on screen and at the top of every export.
type (
	// SchemeProfile is one scheme's milestone and tranche structure as the
	// operator has recorded it from their own documents.
	SchemeProfile struct {
		ID         string      `json:"id"`
		Name       string      `json:"name"`
		Version    string      `json:"version"`
		Source     string      `json:"source"`
		SourceDate Date        `json:"sourceDate"`
		Note       string      `json:"note"`
		Milestones []Milestone `json:"milestones"`
	}

	// Milestone is one tranche: what has to be evidenced, how much of the
	// sanctioned cost it releases, and which trainees it is paid on.
	Milestone struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Order int    `json:"order"`

		// ShareBasisPoints is hundredths of a per cent of the per-trainee
		// sanctioned cost, so 3000 is 30%. Zero means the operator has not yet
		// entered the figure, which is a different state from "nothing due".
		ShareBasisPoints int `json:"shareBasisPoints"`

		// ShareConfirmed is the operator's own statement that they have
		// checked this figure against the document named in Source. It is the
		// only thing that lifts the DRAFT stamp.
		ShareConfirmed bool `json:"shareConfirmed"`

		// ShareSource names the document and clause the share came from, in
		// the operator's words. Shown beside the figure.
		ShareSource string `json:"shareSource"`

		// Basis is the population the tranche is paid on.
		Basis Basis `json:"basis"`

		// Requires is the evidence this tranche cannot be released without.
		Requires []Requirement `json:"requires"`

		Note string `json:"note"`
	}

	// Requirement is one piece of evidence a milestone needs.
	Requirement struct {
		Kind EvidenceKind `json:"kind"`
		// PerTrainee requirements are checked against every trainee on the
		// roster who has not dropped out. A requirement that is not
		// per-trainee is satisfied by one batch-level record.
		PerTrainee bool   `json:"perTrainee"`
		Note       string `json:"note"`
	}

	// Basis is the population a tranche's expected amount is computed over.
	Basis string
)

// The populations a tranche can be paid on. Which one applies is a scheme
// parameter like the share is: a placement tranche computed over every
// sanctioned seat rather than over the trainees actually placed overstates
// what is owed, which is the error this field exists to stop.
const (
	BasisSanctioned Basis = "sanctioned" // the seats on the sanction order
	BasisEnrolled   Basis = "enrolled"   // everybody on the roster
	BasisActive     Basis = "active"     // on the roster and not dropped out
	BasisCertified  Basis = "certified"  // has effective certification evidence
	BasisPlaced     Basis = "placed"     // has effective placement evidence
)

// BasisLabel is how a basis reads in the interface and in an export.
func (b Basis) Label() string {
	switch b {
	case BasisSanctioned:
		return "sanctioned seats"
	case BasisEnrolled:
		return "trainees enrolled"
	case BasisActive:
		return "trainees enrolled and not dropped out"
	case BasisCertified:
		return "trainees with certification evidence"
	case BasisPlaced:
		return "trainees with placement evidence"
	}
	return string(b)
}

// AllBases is every population a tranche can be paid on, for a dropdown.
func AllBases() []Basis {
	return []Basis{BasisSanctioned, BasisEnrolled, BasisActive, BasisCertified, BasisPlaced}
}

// ParseBasis reads a basis, defaulting to the sanctioned seats for an empty
// one so an older data file still loads.
func ParseBasis(raw string) (Basis, error) {
	trimmed := Basis(strings.ToLower(strings.TrimSpace(raw)))
	if trimmed == "" {
		return BasisSanctioned, nil
	}
	for _, b := range AllBases() {
		if b == trimmed {
			return b, nil
		}
	}
	return "", fmt.Errorf("%q is not a population this tool pays a tranche on", raw)
}

// EvidenceKind is a slug naming one kind of document in the evidence catalogue.
type EvidenceKind string

// EvidenceKindDef is one entry in the catalogue, which is part of the same
// single data file and is the operator's to extend.
type EvidenceKindDef struct {
	Kind  EvidenceKind `json:"kind"`
	Label string       `json:"label"`
	Note  string       `json:"note"`
}

// DefaultEvidenceCatalogue is the starting list of document kinds. These are
// descriptions of ordinary training-centre paperwork, not a prescribed list
// from any scheme document — add, rename and delete to match what your own
// Project Implementing Agency agreement and state mission actually ask for.
//
// The last entry matters: a provider's note that they uploaded something to a
// portal is a note the provider wrote, and this tool records it as exactly
// that. It is never a portal status and this tool cannot check it.
func DefaultEvidenceCatalogue() []EvidenceKindDef {
	return []EvidenceKindDef{
		{Kind: "batch-commencement", Label: "Batch commencement record", Note: "The record showing the batch started: start date, centre, job role."},
		{Kind: "trainee-enrolment", Label: "Trainee enrolment record", Note: "Enrolment record for a trainee on this batch."},
		{Kind: "attendance", Label: "Attendance record", Note: "Attendance for the training hours the tranche depends on. Per trainee where your scheme reconciles it per trainee."},
		{Kind: "attendance-first-20-days", Label: "Batch attendance: 70% reached once in the first 20 days", Note: "PMKVY 4.0 tranche 1. NSDC words the first tranche as due when the batch reaches 70% attendance at least once within the first 20 days. Record the AEBAS report you hold."},
		{Kind: "attendance-mid-course", Label: "Batch attendance: 70% AEBAS once, with 50% of training over", Note: "PMKVY 4.0 tranche 2: the batch has reached 70% AEBAS attendance once and half the training duration is over. Record the AEBAS report you hold."},
		{Kind: "assessment", Label: "Assessment result", Note: "The assessment agency's result for a trainee or for the batch."},
		{Kind: "certification", Label: "Certificate issued", Note: "The certificate issued to a trainee who passed."},
		{Kind: "placement", Label: "Placement proof", Note: "Whatever your scheme accepts as proof of placement — offer letter, appointment letter, salary slip, employer declaration. Check what yours accepts."},
		{Kind: "trainer-record", Label: "Trainer record", Note: "Trainer identity, certification or deployment record for the batch."},
		{Kind: "centre-accreditation", Label: "Centre accreditation / affiliation record", Note: "The centre's accreditation or affiliation paper for the period of the batch."},
		{Kind: "invoice", Label: "Invoice or claim raised", Note: "Your own invoice or claim for the tranche."},
		{Kind: "utilisation-certificate", Label: "Utilisation certificate", Note: "A utilisation certificate your funder requires before the next tranche."},
		{Kind: "portal-upload-note", Label: "Your own note that you uploaded this to the portal", Note: "A note YOU wrote that you uploaded something to SDMS or your state MIS. This tool is not connected to any portal and cannot verify it. It is never a portal status."},
	}
}

// PMKVY 4.0 Short Term Training tranche split, from the scheme guidelines
// (MSDE OM dated 15 November 2023, as forwarded with the Ministry of Education
// OM dated 22 November 2023; scheme period FY 2022-26), section 4.2
// (read 29 December 2026 from
// https://www.psscive.ac.in/storage/uploads/documents/1700810327_OM%20dated%2022.11.2023%20+%20PMKVY%204.0%20guidelines.pdf;
// tranche 1 wording also from https://nsdcindia.org/products/pradhan-mantri-kaushal-vikas-yojana).
// Section 4.4 of the same guidelines delinks placement from skilling: there is
// no placement tranche. The shares are pre-filled with this source but still
// UNCONFIRMED, so a batch stays DRAFT until the operator checks them against
// its own sanction order.
const (
	PMKVY4ProfileID = "pmkvy4-stt"
	pmkvy4Source    = "PMKVY 4.0 guidelines (MSDE OM dated 15.11.2023, forwarded with Ministry of Education OM dated 22.11.2023), section 4.2"
	pmkvy4From      = "2023-11-22" // date of the document read, not a switch date: the split goes by edition

	// The name the pre-correction template shipped under. A data file that
	// still holds a profile with this id AND this name was seeded before the
	// correction and is told so; renaming it (for an older edition) silences that.
	legacyPMKVYTemplateID   = "pmkvy-stt-template"
	legacyPMKVYTemplateName = "PMKVY Short Term Training — tranche template"
)

// DefaultProfiles is the starting set of scheme profiles. Only the PMKVY 4.0
// profile carries figures, each with its source and still unconfirmed; the
// templates carry zero shares on purpose — see the long comment at the top of
// this file.
func DefaultProfiles() []SchemeProfile {
	return []SchemeProfile{
		{
			ID:         PMKVY4ProfileID,
			Name:       "PMKVY 4.0 Short Term Training",
			Version:    "PMKVY 4.0 (guidelines for FY 2022-26)",
			Source:     pmkvy4Source + ". Batches sanctioned under another edition follow their own sanction order.",
			SourceDate: mustDate(pmkvy4From),
			Note: "Shares pre-filled from the guidelines and NOT yet confirmed: tick each one after checking it against this " +
				"batch's sanction order. There is no placement tranche in PMKVY 4.0 (section 4.4 delinks placement from skilling). " +
				"Skill Hubs use the same three tranches. Recognition of Prior Learning is paid differently (80% on assessment " +
				"results, 20% on the monthly report and certificate handover) and needs its own profile. Check current guidelines: " +
				"no extension or replacement order for PMKVY 4.0 after FY 2025-26 was found when this was written.",
			Milestones: []Milestone{
				{
					ID: "t1-commencement", Name: "Tranche 1 — commencement of training", Order: 1,
					ShareBasisPoints: 3000, ShareSource: pmkvy4Source + ": 30% on commencement of training",
					Basis: BasisEnrolled,
					Requires: []Requirement{
						{Kind: "batch-commencement"},
						{Kind: "trainee-enrolment", PerTrainee: true},
						{Kind: "attendance-first-20-days", Note: "NSDC's page words tranche 1 as due once the batch reaches 70% attendance at least once within the first 20 days."},
					},
					Note: "The guidelines do not state which trainees this tranche is counted on; enrolled is assumed — set it from your sanction order.",
				},
				{
					ID: "t2-mid-course", Name: "Tranche 2 — 70% AEBAS attendance once and 50% of training over", Order: 2,
					ShareBasisPoints: 3000, ShareSource: pmkvy4Source + ": 30% on the batch achieving 70% AEBAS attendance once and 50% of the training being over",
					Basis: BasisEnrolled,
					Requires: []Requirement{
						{Kind: "attendance-mid-course", Note: "This tool records whether you hold the AEBAS report, not whether the figures in it qualify."},
					},
					Note: "The guidelines do not state which trainees this tranche is counted on; enrolled is assumed — set it from your sanction order.",
				},
				{
					ID: "t3-certification", Name: "Tranche 3 — certification (passed candidates only)", Order: 3,
					ShareBasisPoints: 4000, ShareSource: pmkvy4Source + ": 40% on certification, passed candidates only",
					Basis: BasisCertified,
					// Every trainee is assessed, but only those who passed get a
					// certificate, and only they are paid on (the certified basis).
					// Asking a certificate of everyone would flag a correct payment
					// as paid-without-evidence whenever someone failed.
					Requires: []Requirement{
						{Kind: "assessment", PerTrainee: true},
					},
					Note: "Paid on trainees with a certificate recorded. A trainee who failed needs an assessment result, never a certificate.",
				},
			},
		},
		{
			ID:      legacyPMKVYTemplateID,
			Name:    "Earlier PMKVY edition or other scheme — tranche template (with placement)",
			Version: "unset: name the scheme edition and guideline version your batch runs under",
			Source:  "Not sourced. Fill every share from the sanction order or Project Implementing Agency agreement for this batch.",
			Note: "A STRUCTURE ONLY, for batches sanctioned under an edition or scheme that is NOT PMKVY 4.0 — use the PMKVY 4.0 " +
				"profile for those. The split between milestones is set by the sanction order. This tool ships none of these " +
				"percentages. Open each milestone, type in the share from your own sanction order, name the " +
				"document you took it from, and tick the confirmation. Until you do, every reconciliation " +
				"for a batch on this profile is stamped DRAFT. Check current guidelines.",
			Milestones: []Milestone{
				{
					ID: "training", Name: "Training delivered (attendance)", Order: 1,
					Basis: BasisActive,
					Requires: []Requirement{
						{Kind: "batch-commencement"},
						{Kind: "trainee-enrolment", PerTrainee: true},
						{Kind: "attendance", PerTrainee: true, Note: "Your scheme sets the minimum attendance. This tool does not: it records whether you hold the attendance document, not whether the hours in it qualify."},
					},
					Note: "Share unset — check current guidelines and your sanction order.",
				},
				{
					ID: "assessment", Name: "Assessment and certification", Order: 2,
					Basis: BasisCertified,
					Requires: []Requirement{
						{Kind: "assessment", PerTrainee: true},
						{Kind: "certification", PerTrainee: true},
					},
					Note: "Share unset — check current guidelines and your sanction order.",
				},
				{
					ID: "placement", Name: "Placement", Order: 3,
					Basis: BasisPlaced,
					Requires: []Requirement{
						{Kind: "placement", PerTrainee: true, Note: "What counts as placement proof, and for how long the placement must hold, is set by your scheme. Record what you hold."},
					},
					Note: "Share unset — check current guidelines and your sanction order.",
				},
			},
		},
		{
			ID:      "state-mission-template",
			Name:    "State skill mission MIS — tranche template",
			Version: "unset: name your state mission's scheme and its order or circular",
			Source:  "Not sourced. Fill every share from your state skill mission's own sanction order or circular.",
			Note: "A STRUCTURE ONLY, and a deliberately plain one. State skill missions run their own MIS with " +
				"their own milestones, their own tranche splits and their own evidence lists. Rename these " +
				"milestones, add and remove them, and fill the shares from your own state's order. Check current guidelines.",
			Milestones: []Milestone{
				{
					ID: "commencement", Name: "Batch commencement", Order: 1,
					Basis:    BasisEnrolled,
					Requires: []Requirement{{Kind: "batch-commencement"}, {Kind: "trainee-enrolment", PerTrainee: true}},
					Note:     "Share unset — check your state mission's order.",
				},
				{
					ID: "completion", Name: "Training completion and assessment", Order: 2,
					Basis:    BasisCertified,
					Requires: []Requirement{{Kind: "attendance", PerTrainee: true}, {Kind: "assessment", PerTrainee: true}},
					Note:     "Share unset — check your state mission's order.",
				},
				{
					ID: "outcome", Name: "Placement or outcome", Order: 3,
					Basis:    BasisPlaced,
					Requires: []Requirement{{Kind: "placement", PerTrainee: true}},
					Note:     "Share unset — check your state mission's order.",
				},
			},
		},
	}
}

// Normalise tidies a profile in place: trims text, orders milestones and
// defaults a missing basis. It never changes a share or a confirmation.
func (p *SchemeProfile) Normalise() {
	p.ID = slugify(p.ID)
	p.Name = strings.TrimSpace(p.Name)
	p.Version = strings.TrimSpace(p.Version)
	p.Source = strings.TrimSpace(p.Source)
	p.Note = strings.TrimSpace(p.Note)
	if p.Milestones == nil {
		p.Milestones = []Milestone{}
	}
	for i := range p.Milestones {
		m := &p.Milestones[i]
		m.ID = slugify(m.ID)
		m.Name = strings.TrimSpace(m.Name)
		m.ShareSource = strings.TrimSpace(m.ShareSource)
		m.Note = strings.TrimSpace(m.Note)
		if m.Basis == "" {
			m.Basis = BasisSanctioned
		}
		if m.Requires == nil {
			m.Requires = []Requirement{}
		}
		for j := range m.Requires {
			m.Requires[j].Kind = EvidenceKind(slugify(string(m.Requires[j].Kind)))
			m.Requires[j].Note = strings.TrimSpace(m.Requires[j].Note)
		}
		if m.Order == 0 {
			m.Order = i + 1
		}
	}
	sort.SliceStable(p.Milestones, func(a, b int) bool {
		return p.Milestones[a].Order < p.Milestones[b].Order
	})
}

// Validate refuses a profile that cannot be reconciled against. It does NOT
// refuse an unset or unconfirmed share: those are legitimate states that the
// reconciliation reports rather than hides.
func (p *SchemeProfile) Validate(catalogue []EvidenceKindDef) error {
	if p.ID == "" {
		return fmt.Errorf("a scheme profile needs an id")
	}
	if p.Name == "" {
		return fmt.Errorf("scheme profile %q needs a name", p.ID)
	}
	if len(p.Milestones) == 0 {
		return fmt.Errorf("scheme profile %q has no milestones, so there is nothing to reconcile against", p.ID)
	}
	known := map[EvidenceKind]bool{}
	for _, def := range catalogue {
		known[def.Kind] = true
	}
	seen := map[string]bool{}
	for _, m := range p.Milestones {
		if m.ID == "" {
			return fmt.Errorf("a milestone of %q needs an id", p.ID)
		}
		if seen[m.ID] {
			return fmt.Errorf("scheme profile %q has two milestones called %q", p.ID, m.ID)
		}
		seen[m.ID] = true
		if m.Name == "" {
			return fmt.Errorf("milestone %q of %q needs a name", m.ID, p.Name)
		}
		if m.ShareBasisPoints < 0 || m.ShareBasisPoints > 10000 {
			return fmt.Errorf("milestone %q has a share of %d basis points; a share runs from 0 (not yet entered) to 10000 (the whole cost)", m.Name, m.ShareBasisPoints)
		}
		if _, err := ParseBasis(string(m.Basis)); err != nil {
			return fmt.Errorf("milestone %q: %w", m.Name, err)
		}
		for _, req := range m.Requires {
			if req.Kind == "" {
				return fmt.Errorf("milestone %q requires a document with no kind", m.Name)
			}
			if !known[req.Kind] {
				return fmt.Errorf("milestone %q requires %q, which is not in the evidence catalogue; add it there first", m.Name, req.Kind)
			}
		}
	}
	return nil
}

// TotalShareBasisPoints is the sum of every milestone's share. It is reported,
// not enforced: a profile part-way through being filled in will not sum to
// 100%, and a scheme that holds back a retention amount legitimately may not
// either. What the tool will not do is stay quiet about it.
func (p *SchemeProfile) TotalShareBasisPoints() int {
	total := 0
	for _, m := range p.Milestones {
		total += m.ShareBasisPoints
	}
	return total
}

// UnconfirmedShares names every milestone whose figure the operator has not
// yet confirmed against a document. While this is non-empty, every
// reconciliation on the profile is DRAFT.
func (p *SchemeProfile) UnconfirmedShares() []string {
	var out []string
	for _, m := range p.Milestones {
		if !m.ShareConfirmed {
			out = append(out, m.Name)
		}
	}
	return out
}

// Milestone finds one milestone by id.
func (p *SchemeProfile) Milestone(id string) (Milestone, bool) {
	for _, m := range p.Milestones {
		if m.ID == id {
			return m, true
		}
	}
	return Milestone{}, false
}

// slugify reduces an identifier to lower-case letters, digits and hyphens, so
// an id typed in the interface cannot collide with one typed slightly
// differently, and cannot carry anything a file path or a CSV cell would have
// to escape.
func slugify(raw string) string {
	var out []rune
	last := '-'
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			out, last = append(out, r), r
		case r == '-' || r == '_' || r == ' ' || r == '.' || r == '/':
			if last != '-' {
				out, last = append(out, '-'), '-'
			}
		}
	}
	return strings.Trim(string(out), "-")
}

func mustDate(iso string) Date {
	d, err := ParseDate(iso)
	if err != nil {
		panic(err)
	}
	return d
}

// ProfileNotice tells the operator that a profile saved in their file came
// from a default that was later corrected. It never changes the profile.
type ProfileNotice struct {
	ProfileID   string   `json:"profileId"`
	ProfileName string   `json:"profileName"`
	Message     string   `json:"message"`
	Batches     []string `json:"batches"`  // batch names still on the saved profile
	CanAdopt    string   `json:"canAdopt"` // id of the default that can be added in one action, or ""
	AdoptLabel  string   `json:"adoptLabel"`
}

// ProfileNotices lists the saved profiles that are out of date against the
// corrected defaults, with the batches that still use them.
func (r *Register) ProfileNotices() []ProfileNotice {
	out := []ProfileNotice{}
	for _, p := range r.Profiles {
		if p.ID != legacyPMKVYTemplateID || p.Name != legacyPMKVYTemplateName {
			continue
		}
		n := ProfileNotice{
			ProfileID: p.ID, ProfileName: p.Name, Batches: []string{},
			Message: "This saved profile was the tool's earlier PMKVY template. Its milestones (training, certification, placement) " +
				"are not the PMKVY 4.0 split. Under the PMKVY 4.0 guidelines (scheme period FY 2022-26, section 4.2), Short Term Training " +
				"pays 30% on commencement, 30% at 70% AEBAS attendance once with 50% of training over, and 40% on certification " +
				"(passed candidates only), with no placement tranche. Nothing in your file has been changed. Batches sanctioned under " +
				"PMKVY 4.0 should be moved to the PMKVY 4.0 profile; a batch sanctioned under an earlier edition keeps its own " +
				"sanction order — rename this profile to say which edition, and this notice goes.",
		}
		for _, b := range r.Batches {
			if b.ProfileID == p.ID {
				n.Batches = append(n.Batches, b.Name)
			}
		}
		if _, has := r.Profile(PMKVY4ProfileID); !has {
			n.CanAdopt, n.AdoptLabel = PMKVY4ProfileID, "Add the PMKVY 4.0 profile"
		}
		out = append(out, n)
	}
	return out
}

// AddDefaultProfile copies one shipped default profile into the file, with
// any evidence kinds it needs that the file's catalogue lacks. It refuses to
// overwrite a profile of the same id, so nothing the operator saved changes.
func (r *Register) AddDefaultProfile(id string) (SchemeProfile, error) {
	id = slugify(id)
	if _, has := r.Profile(id); has {
		return SchemeProfile{}, fmt.Errorf("this file already has a scheme profile %q; it has not been changed", id)
	}
	var def SchemeProfile
	found := false
	for _, p := range DefaultProfiles() {
		if p.ID == id {
			def, found = p, true
		}
	}
	if !found {
		return SchemeProfile{}, fmt.Errorf("%q is not one of this tool's default profiles", id)
	}
	catalogue := append([]EvidenceKindDef{}, r.Catalogue...)
	defaults := DefaultEvidenceCatalogue()
	for _, m := range def.Milestones {
		for _, req := range m.Requires {
			if r.KnownKind(req.Kind) || containsKind(catalogue, req.Kind) {
				continue
			}
			for _, k := range defaults {
				if k.Kind == req.Kind {
					catalogue = append(catalogue, k)
				}
			}
		}
	}
	def.Normalise()
	if err := def.Validate(catalogue); err != nil {
		return SchemeProfile{}, err
	}
	r.Catalogue = catalogue
	r.Profiles = append(r.Profiles, def)
	return def, nil
}

func containsKind(list []EvidenceKindDef, kind EvidenceKind) bool {
	for _, k := range list {
		if k.Kind == kind {
			return true
		}
	}
	return false
}
