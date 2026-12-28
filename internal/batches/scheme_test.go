package batches

import (
	"strings"
	"testing"
)

// The shipped profiles are the single most dangerous thing in this tool: a
// percentage here that nobody could attribute would look authoritative on a
// reconciliation sheet. This test is the guard: a shipped share must name its
// source, and no shipped share is ever pre-confirmed.
func TestShippedProfilesAssertNoUnsourcedPercentages(t *testing.T) {
	for _, p := range DefaultProfiles() {
		for _, m := range p.Milestones {
			if m.ShareBasisPoints != 0 && !strings.Contains(m.ShareSource, "section 4.2") {
				t.Errorf("shipped milestone %q of %q carries a share with no source", m.Name, p.ID)
			}
			if m.ShareConfirmed {
				t.Errorf("shipped milestone %q of %q is pre-confirmed; only the operator confirms a figure", m.Name, p.ID)
			}
		}
		if p.ID != PMKVY4ProfileID && p.TotalShareBasisPoints() != 0 {
			t.Errorf("template %q carries shares; only the sourced PMKVY 4.0 profile may", p.ID)
		}
		if len(p.UnconfirmedShares()) != len(p.Milestones) {
			t.Errorf("shipped profile %q does not report every share as unconfirmed", p.ID)
		}
		// Each shipped profile has to say, in the file, that the operator must
		// check the current guidelines.
		if !strings.Contains(strings.ToLower(p.Note), "check current guidelines") &&
			!strings.Contains(strings.ToLower(p.Note), "check your state") {
			t.Errorf("shipped profile %q does not tell the operator to check the current guidelines", p.ID)
		}
		if err := p.Validate(DefaultEvidenceCatalogue()); err != nil {
			t.Errorf("shipped profile %q does not validate: %v", p.ID, err)
		}
	}
}

// PMKVY 4.0 STT, guidelines section 4.2: 30% on commencement, 30% at 70% AEBAS
// attendance once with 50% of training over, 40% on certification of passed
// candidates. No placement tranche (section 4.4).
func TestPMKVY4ProfileIsTheGuidelineSplit(t *testing.T) {
	var p SchemeProfile
	for _, d := range DefaultProfiles() {
		if d.ID == PMKVY4ProfileID {
			p = d
		}
	}
	if len(p.Milestones) != 3 {
		t.Fatalf("PMKVY 4.0 profile has %d milestones, want 3", len(p.Milestones))
	}
	want := []int{3000, 3000, 4000}
	for i, m := range p.Milestones {
		if m.ShareBasisPoints != want[i] {
			t.Errorf("tranche %d share %d, want %d", i+1, m.ShareBasisPoints, want[i])
		}
		if m.Basis == BasisPlaced {
			t.Errorf("tranche %q is paid on placement; PMKVY 4.0 has no placement tranche", m.Name)
		}
		for _, req := range m.Requires {
			if req.Kind == "placement" {
				t.Errorf("tranche %q asks for placement proof", m.Name)
			}
		}
	}
	if p.TotalShareBasisPoints() != 10000 {
		t.Errorf("shares sum to %d", p.TotalShareBasisPoints())
	}
	if p.Milestones[2].Basis != BasisCertified {
		t.Error("tranche 3 must be paid on certified (passed) candidates only")
	}
	// the two attendance tranches need different documents, or one record would release both
	k1, k2 := p.Milestones[0].Requires[2].Kind, p.Milestones[1].Requires[0].Kind
	if k1 == k2 || k1 == "attendance" || k2 == "attendance" {
		t.Errorf("attendance kinds for tranche 1 and 2 must be distinct: %q %q", k1, k2)
	}
}

func TestEveryShippedRequirementIsInTheCatalogue(t *testing.T) {
	known := map[EvidenceKind]bool{}
	for _, def := range DefaultEvidenceCatalogue() {
		if def.Label == "" {
			t.Errorf("evidence kind %q has no label", def.Kind)
		}
		known[def.Kind] = true
	}
	for _, p := range DefaultProfiles() {
		for _, m := range p.Milestones {
			for _, req := range m.Requires {
				if !known[req.Kind] {
					t.Errorf("profile %q milestone %q requires %q, which is not in the catalogue", p.ID, m.ID, req.Kind)
				}
			}
		}
	}
}

// The portal-upload kind must say it is the provider's own note, because that
// is the one entry somebody could read as a portal status.
func TestPortalUploadKindDisclaimsThePortal(t *testing.T) {
	for _, def := range DefaultEvidenceCatalogue() {
		if def.Kind != "portal-upload-note" {
			continue
		}
		lower := strings.ToLower(def.Label + " " + def.Note)
		for _, phrase := range []string{"your own note", "not connected to any portal", "never a portal status"} {
			if !strings.Contains(lower, phrase) {
				t.Errorf("the portal-upload kind does not say %q: %s", phrase, def.Note)
			}
		}
		return
	}
	t.Fatal("the portal-upload-note kind is missing from the catalogue")
}

func TestProfileValidation(t *testing.T) {
	catalogue := DefaultEvidenceCatalogue()
	cases := []struct {
		name    string
		profile SchemeProfile
		bad     bool
	}{
		{name: "no id", profile: SchemeProfile{Name: "x", Milestones: []Milestone{{ID: "a", Name: "A"}}}, bad: true},
		{name: "no name", profile: SchemeProfile{ID: "p", Milestones: []Milestone{{ID: "a", Name: "A"}}}, bad: true},
		{name: "no milestones", profile: SchemeProfile{ID: "p", Name: "x"}, bad: true},
		{name: "a milestone with no name", profile: SchemeProfile{ID: "p", Name: "x", Milestones: []Milestone{{ID: "a"}}}, bad: true},
		{name: "two milestones with the same id", profile: SchemeProfile{ID: "p", Name: "x",
			Milestones: []Milestone{{ID: "a", Name: "A"}, {ID: "a", Name: "B"}}}, bad: true},
		{name: "a share over 100%", profile: SchemeProfile{ID: "p", Name: "x",
			Milestones: []Milestone{{ID: "a", Name: "A", ShareBasisPoints: 10001}}}, bad: true},
		{name: "a requirement not in the catalogue", profile: SchemeProfile{ID: "p", Name: "x",
			Milestones: []Milestone{{ID: "a", Name: "A", Requires: []Requirement{{Kind: "nope"}}}}}, bad: true},
		{name: "a basis that is not a population", profile: SchemeProfile{ID: "p", Name: "x",
			Milestones: []Milestone{{ID: "a", Name: "A", Basis: "guesswork"}}}, bad: true},
		{name: "an unset share is legitimate", profile: SchemeProfile{ID: "p", Name: "x",
			Milestones: []Milestone{{ID: "a", Name: "A", Requires: []Requirement{{Kind: "attendance"}}}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := c.profile
			p.Normalise()
			err := p.Validate(catalogue)
			if c.bad && err == nil {
				t.Fatal("accepted")
			}
			if !c.bad && err != nil {
				t.Fatalf("refused: %v", err)
			}
		})
	}
}

func TestNormaliseOrdersMilestonesAndDefaultsTheBasis(t *testing.T) {
	p := SchemeProfile{ID: " My Scheme ", Name: "x", Milestones: []Milestone{
		{ID: "third", Name: "Third", Order: 3},
		{ID: "first", Name: "First", Order: 1},
		{ID: "second", Name: "Second", Order: 2},
	}}
	p.Normalise()
	if p.ID != "my-scheme" {
		t.Fatalf("id normalised to %q", p.ID)
	}
	if p.Milestones[0].ID != "first" || p.Milestones[2].ID != "third" {
		t.Fatalf("milestones out of order: %v", p.Milestones)
	}
	for _, m := range p.Milestones {
		if m.Basis != BasisSanctioned {
			t.Errorf("milestone %q defaulted to basis %q", m.ID, m.Basis)
		}
	}
}

func TestParseBasis(t *testing.T) {
	if b, err := ParseBasis(""); err != nil || b != BasisSanctioned {
		t.Fatalf("an empty basis gave %q, %v", b, err)
	}
	if b, err := ParseBasis(" PLACED "); err != nil || b != BasisPlaced {
		t.Fatalf("placed gave %q, %v", b, err)
	}
	if _, err := ParseBasis("whoever-turns-up"); err == nil {
		t.Fatal("an invented basis was accepted")
	}
	for _, b := range AllBases() {
		if b.Label() == string(b) {
			t.Errorf("basis %q has no label", b)
		}
	}
}
