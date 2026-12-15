package scholarship

import (
	"strings"
	"testing"
)

// registerWithSeven builds a register where the candidate TARGET sits at
// rank 7, inside band A, so that the band set can then be edited out from
// under them.
func registerWithSeven(t *testing.T) (*Register, Candidate) {
	t.Helper()
	r := New()
	r.Centre = Centre{Name: "A coaching centre", RollPrefix: "SCH"}
	if err := r.SetTest(paper()); err != nil {
		t.Fatalf("the fixture paper should be valid: %v", err)
	}
	for i := 0; i < 6; i++ {
		if _, err := r.PutCandidate(candidate(leaders(6)[i].RollNo, 100, 99-i)); err != nil {
			t.Fatalf("putting a leader: %v", err)
		}
	}
	target, err := r.PutCandidate(candidate("TARGET", 93, 0)) // total 93, rank 7
	if err != nil {
		t.Fatalf("putting the target candidate: %v", err)
	}
	award, err := r.AwardFor(target.ID)
	if err != nil {
		t.Fatalf("the target should have an award: %v", err)
	}
	if award.Rank != 7 {
		t.Fatalf("the fixture expects the target at rank 7, got %d", award.Rank)
	}
	return r, target
}

// This is the test this tool exists to pass.
//
// A family agreed to ₹9,625 on the strength of a 75 per cent waiver at rank 7.
// The centre then rewrites its rank bands — which it is entitled to do for the
// next test — and the agreed fee must not move by a paisa. Recomputing it from
// the current configuration would retroactively alter a fee a family has
// already agreed to, which is the worst bug this tool could have.
func TestAgreedFeeSurvivesABandEdit(t *testing.T) {
	r, target := registerWithSeven(t)

	entry, err := r.Enroll(EnrollRequest{CandidateID: target.ID, EnrolledOn: Today(), By: "front desk"})
	if err != nil {
		t.Fatalf("enrolling: %v", err)
	}
	locked := entry.Enrollment.Award
	if locked.Fee == nil || locked.Fee.PayablePaise != 962500 || locked.Fee.WaiverPercent != "75%" {
		t.Fatalf("the enrolment should have locked a 75%% waiver and ₹9,625 payable, got %+v", locked.Fee)
	}
	lockedVersion, lockedDigest := locked.ConfigVersion, locked.ConfigDigest

	// The centre narrows band A to the top three and drops the fee. Every one
	// of these changes would move the target's waiver if anything recomputed
	// it.
	changed := paper()
	changed.Bands = []Band{
		{Label: "Band A", FromRank: 1, ToRank: 3, WaiverBP: 7500},
		{Label: "Band B", FromRank: 4, ToRank: 25, WaiverBP: 5000},
		{Label: "Band C", FromRank: 26, ToRank: 100, WaiverBP: 0},
	}
	changed.FeePaise = 4500000
	if err := r.SetTest(changed); err != nil {
		t.Fatalf("the edited configuration should be valid: %v", err)
	}
	if r.Test.Version != lockedVersion+1 {
		t.Errorf("a change to the rules should bump the version, got %d", r.Test.Version)
	}

	views := r.EnrollmentViews()
	if len(views) != 1 {
		t.Fatalf("one enrolment expected, got %d", len(views))
	}
	view := views[0]
	if view.AgreedPaise != 962500 {
		t.Fatalf("the agreed fee moved from ₹9,625 to ₹%s after a band edit", FormatPaise(view.AgreedPaise))
	}
	if view.Award.Fee.WaiverPercent != "75%" || view.Award.Fee.BandLabel != "Band A" {
		t.Errorf("the locked award should still read band A at 75%%, got %q at %s",
			view.Award.Fee.BandLabel, view.Award.Fee.WaiverPercent)
	}
	if view.Award.Fee.FullFeePaise != 3850000 || view.Award.Fee.WaiverPaise != 2887500 {
		t.Errorf("the locked full fee and waiver should be the ones agreed, got ₹%s and ₹%s",
			FormatPaise(view.Award.Fee.FullFeePaise), FormatPaise(view.Award.Fee.WaiverPaise))
	}
	if view.ConfigVersion != lockedVersion || view.ConfigDigest != lockedDigest {
		t.Errorf("the enrolment should still name the configuration it was priced under")
	}

	// The change is not hidden either: the centre is told what its own edit
	// would mean for this candidate today, without the agreed figure moving.
	divergence := strings.Join(view.Divergence, "\n")
	for _, want := range []string{"priced under test configuration version", "has not been recomputed", "would be offered band \"Band B\" at 50%"} {
		if !strings.Contains(divergence, want) {
			t.Errorf("the divergence should mention %q, it reads:\n%s", want, divergence)
		}
	}

	// And what a NEW candidate is offered does follow the new rules.
	fresh, err := r.PutCandidate(candidate("FRESH", 92, 0))
	if err != nil {
		t.Fatalf("putting a new candidate: %v", err)
	}
	freshAward, err := r.AwardFor(fresh.ID)
	if err != nil {
		t.Fatalf("the new candidate should have an award: %v", err)
	}
	if freshAward.Fee.WaiverPercent != "50%" || freshAward.Fee.FullFeePaise != 4500000 {
		t.Errorf("a candidate enrolling now should be priced under the new rules, got %s of ₹%s",
			freshAward.Fee.WaiverPercent, FormatPaise(freshAward.Fee.FullFeePaise))
	}
}

// Re-keying a mark after enrolment changes the merit list. It does not change
// what was agreed; the tool flags the difference and leaves the fee alone.
func TestAgreedFeeSurvivesAMarkCorrection(t *testing.T) {
	r, target := registerWithSeven(t)
	if _, err := r.Enroll(EnrollRequest{CandidateID: target.ID}); err != nil {
		t.Fatalf("enrolling: %v", err)
	}

	reMarked := candidate("TARGET", 20, 0)
	reMarked.ID = target.ID
	if _, err := r.PutCandidate(reMarked); err != nil {
		t.Fatalf("re-keying the marks: %v", err)
	}

	view := r.EnrollmentViews()[0]
	if view.AgreedPaise != 962500 {
		t.Fatalf("the agreed fee moved to ₹%s after a mark was re-keyed", FormatPaise(view.AgreedPaise))
	}
	divergence := strings.Join(view.Divergence, "\n")
	if !strings.Contains(divergence, "priced on 93 marks; the candidate's marks now total 20") {
		t.Errorf("the mark change should be flagged, it reads:\n%s", divergence)
	}
	if !strings.Contains(strings.Join(r.Problems(), "\n"), "priced on 93 marks") {
		t.Errorf("a divergence should show up in the register's problem list too")
	}
}

// A rank in no band cannot be enrolled. There is no zero-waiver fallback to
// enrol them on, and inventing one would put a fee nobody decided in front of
// a family.
func TestEnrollRefusesARankThatMatchesNoBand(t *testing.T) {
	r := New()
	config := paper()
	config.Bands = []Band{{Label: "Top three", FromRank: 1, ToRank: 3, WaiverBP: 10000}}
	if err := r.SetTest(config); err != nil {
		t.Fatalf("configuring: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := r.PutCandidate(candidate(leaders(3)[i].RollNo, 100, 99-i)); err != nil {
			t.Fatalf("putting a leader: %v", err)
		}
	}
	fourth, err := r.PutCandidate(candidate("FOURTH", 50, 0))
	if err != nil {
		t.Fatalf("putting the fourth candidate: %v", err)
	}

	if _, err := r.Enroll(EnrollRequest{CandidateID: fourth.ID}); err == nil {
		t.Fatalf("a candidate at rank 4 with bands covering only 1 to 3 must not be enrollable")
	} else if !strings.Contains(err.Error(), "no configured rank band") {
		t.Fatalf("the refusal should say why, got: %v", err)
	}
	if len(r.Entries) != 0 {
		t.Fatalf("a refused enrolment must leave nothing in the register, got %d entries", len(r.Entries))
	}
	if !strings.Contains(strings.Join(r.Problems(), "\n"), "FOURTH") {
		t.Errorf("the unmatched candidate should be named in the problem list")
	}
}

func TestEnrollRefusesWhileTheConfigurationIsBroken(t *testing.T) {
	r, target := registerWithSeven(t)
	// Reach past SetTest to leave a broken band set in place, the way a
	// hand-edited data file would.
	r.Test.Bands = []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 7500}, {Label: "B", FromRank: 10, ToRank: 25, WaiverBP: 5000}}
	if _, err := r.Enroll(EnrollRequest{CandidateID: target.ID}); err == nil {
		t.Fatalf("no fee should be lockable while the bands overlap")
	} else if !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("the refusal should name the problem, got: %v", err)
	}
	if !strings.Contains(strings.Join(r.Problems(), "\n"), "Test configuration:") {
		t.Errorf("a broken configuration should head the problem list")
	}
}

func TestEnrollRefusesASecondLiveEnrollment(t *testing.T) {
	r, target := registerWithSeven(t)
	if _, err := r.Enroll(EnrollRequest{CandidateID: target.ID}); err != nil {
		t.Fatalf("enrolling: %v", err)
	}
	_, err := r.Enroll(EnrollRequest{CandidateID: target.ID})
	if err == nil {
		t.Fatalf("a candidate should not be enrollable twice")
	}
	if !strings.Contains(err.Error(), "already enrolled") || !strings.Contains(err.Error(), "correct entry 1") {
		t.Fatalf("the refusal should point at the correction path, got: %v", err)
	}
}

// Correcting an enrolment is the one way an agreed fee changes: a new entry,
// with a reason, that re-prices under the configuration in force now.
func TestCorrectingAnEnrollmentRePricesDeliberately(t *testing.T) {
	r, target := registerWithSeven(t)
	first, err := r.Enroll(EnrollRequest{CandidateID: target.ID})
	if err != nil {
		t.Fatalf("enrolling: %v", err)
	}

	changed := paper()
	changed.Bands = []Band{
		{Label: "Band A", FromRank: 1, ToRank: 3, WaiverBP: 7500},
		{Label: "Band B", FromRank: 4, ToRank: 25, WaiverBP: 5000},
		{Label: "Band C", FromRank: 26, ToRank: 100, WaiverBP: 0},
	}
	if err := r.SetTest(changed); err != nil {
		t.Fatalf("configuring: %v", err)
	}

	if _, err := r.Enroll(EnrollRequest{CandidateID: target.ID, Supersedes: first.Seq}); err == nil {
		t.Fatalf("a correction with no reason should be refused")
	}

	corrected, err := r.Enroll(EnrollRequest{
		CandidateID: target.ID,
		Supersedes:  first.Seq,
		Reason:      "band A was narrowed to the top three before the offer letter went out; re-priced with the family's agreement",
	})
	if err != nil {
		t.Fatalf("correcting: %v", err)
	}
	if corrected.Enrollment.EnrollmentID != first.Enrollment.EnrollmentID {
		t.Errorf("a correction stays on the same enrolment, got %s then %s",
			first.Enrollment.EnrollmentID, corrected.Enrollment.EnrollmentID)
	}
	view := r.EnrollmentViews()[0]
	if view.AgreedPaise != 1925000 {
		t.Errorf("the corrected fee should be the 50%% band's ₹19,250, got ₹%s", FormatPaise(view.AgreedPaise))
	}
	if len(view.Revisions) != 2 {
		t.Fatalf("both revisions should be in the trail, got %d", len(view.Revisions))
	}
	if len(r.Entries) != 2 {
		t.Errorf("the original entry must still be in the register, got %d entries", len(r.Entries))
	}
	if r.NextEnroll != 2 {
		t.Errorf("a correction should not consume a new enrolment number, got next %d", r.NextEnroll)
	}
}

func TestAnEnrolledCandidateIsNotRemoved(t *testing.T) {
	r, target := registerWithSeven(t)
	if _, err := r.Enroll(EnrollRequest{CandidateID: target.ID}); err != nil {
		t.Fatalf("enrolling: %v", err)
	}
	err := r.RemoveCandidate(target.ID)
	if err == nil {
		t.Fatalf("removing an enrolled candidate should be refused")
	}
	if !strings.Contains(err.Error(), "Withdraw the enrolment instead") {
		t.Fatalf("the refusal should say what to do instead, got: %v", err)
	}
	if _, ok := r.Candidate(target.ID); !ok {
		t.Fatalf("the candidate should still be on the register")
	}
}

func TestPutCandidateValidatesAgainstThePaper(t *testing.T) {
	r, _ := registerWithSeven(t)
	cases := []struct {
		name        string
		candidate   Candidate
		mustMention string
	}{
		{
			name:        "a mark for a section the paper does not have",
			candidate:   Candidate{Name: "A", RollNo: "X-1", Marks: []SectionMark{{Section: "Reasoning", Marks: 10}}},
			mustMention: "not a section of this paper",
		},
		{
			name:        "a mark above what the section is worth",
			candidate:   Candidate{Name: "A", RollNo: "X-2", Marks: []SectionMark{{Section: "Mathematics", Marks: 101}}},
			mustMention: "which is worth 100 marks",
		},
		{
			name:        "a negative mark",
			candidate:   Candidate{Name: "A", RollNo: "X-3", Marks: []SectionMark{{Section: "Mathematics", Marks: -5}}},
			mustMention: "cannot be negative",
		},
		{
			name:        "no name",
			candidate:   Candidate{RollNo: "X-4"},
			mustMention: "needs a name",
		},
		{
			name:        "absent but with marks",
			candidate:   Candidate{Name: "A", RollNo: "X-5", Absent: true, Marks: []SectionMark{{Section: "Mathematics", Marks: 10}}},
			mustMention: "one or the other",
		},
		{
			name:        "a roll number already in use",
			candidate:   Candidate{Name: "A", RollNo: "TARGET"},
			mustMention: "already used",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := r.PutCandidate(c.candidate); err == nil {
				t.Fatalf("this candidate should have been refused")
			} else if !strings.Contains(err.Error(), c.mustMention) {
				t.Fatalf("the reason should mention %q, got: %v", c.mustMention, err)
			}
		})
	}
}

// A part-marked paper is not ranked, and asking for its award says exactly why
// rather than returning a rank from a partial total.
func TestAwardForSaysWhyACandidateIsNotOnTheMeritList(t *testing.T) {
	r, _ := registerWithSeven(t)
	partial, err := r.PutCandidate(Candidate{Name: "Half marked", RollNo: "PART-1",
		Marks: []SectionMark{{Section: "Mathematics", Marks: 98}}})
	if err != nil {
		t.Fatalf("putting the part-marked candidate: %v", err)
	}
	_, err = r.AwardFor(partial.ID)
	if err == nil || !strings.Contains(err.Error(), "no mark yet for Science") {
		t.Fatalf("the refusal should name the missing section, got: %v", err)
	}

	absent, err := r.PutCandidate(Candidate{Name: "Did not sit", RollNo: "ABS-1", Absent: true})
	if err != nil {
		t.Fatalf("putting the absent candidate: %v", err)
	}
	if _, err := r.AwardFor(absent.ID); err == nil || !strings.Contains(err.Error(), "absent") {
		t.Fatalf("an absent candidate should not get an award, got: %v", err)
	}
}

func TestTotalsAreDerivedFromTheLedger(t *testing.T) {
	r, target := registerWithSeven(t)
	entry, err := r.Enroll(EnrollRequest{CandidateID: target.ID})
	if err != nil {
		t.Fatalf("enrolling: %v", err)
	}
	id := entry.Enrollment.EnrollmentID
	if _, err := r.RecordPayment(PaymentRequest{EnrollmentID: id, AmountPaise: 500000, PaidOn: Today(), Method: "UPI"}); err != nil {
		t.Fatalf("recording a payment: %v", err)
	}

	totals := r.Totals()
	if totals.Enrollments != 1 || totals.AgreedPaise != 962500 || totals.WaivedPaise != 2887500 {
		t.Errorf("totals read wrong: %+v", totals)
	}
	if totals.CollectedPais != 500000 || totals.OutstandingP != 462500 {
		t.Errorf("₹5,000 collected should leave ₹4,625 outstanding, got %+v", totals)
	}

	if _, err := r.Withdraw(WithdrawRequest{EnrollmentID: id, LeftOn: Today(), Reason: "moved city"}); err != nil {
		t.Fatalf("withdrawing: %v", err)
	}
	if r.Totals().Withdrawn != 1 {
		t.Errorf("the withdrawal should be counted")
	}
	if _, err := r.Withdraw(WithdrawRequest{EnrollmentID: id, LeftOn: Today()}); err == nil {
		t.Errorf("withdrawing twice should be refused")
	}
}

// Normalise has to survive a data file written by hand: a missing roll
// counter, entries out of order, a residual tie rule nobody recognises.
func TestNormaliseRepairsACountersAndOrdering(t *testing.T) {
	r := &Register{
		Centre:     Centre{RollPrefix: " sch "},
		Test:       paper(),
		Candidates: []Candidate{{ID: "a", RollNo: "SCH-0042", Name: " Someone "}},
		Entries: []Entry{
			paymentEntry(3, "ENR-0007", 100, "2026-11-21"),
			enrollEntry(1, "ENR-0007", "SCH-0042", 962500),
		},
	}
	r.Test.ResidualTie = "alphabetical"
	r.Normalise()

	if r.Centre.RollPrefix != "SCH" {
		t.Errorf("the roll prefix should be trimmed and upper-cased, got %q", r.Centre.RollPrefix)
	}
	if r.NextRoll != 43 {
		t.Errorf("the next roll number should follow the highest one in the file, got %d", r.NextRoll)
	}
	if r.NextEnroll != 8 {
		t.Errorf("the next enrolment number should follow the highest one in the file, got %d", r.NextEnroll)
	}
	if r.Entries[0].Seq != 1 {
		t.Errorf("entries should be in sequence order after loading")
	}
	if r.Test.ResidualTie != ShareBestRank {
		t.Errorf("an unrecognised residual tie rule should fall back to the documented default, got %q", r.Test.ResidualTie)
	}
	if r.Candidates[0].Name != "Someone" {
		t.Errorf("candidate fields should be trimmed")
	}
}

// A roomful of papers gets keyed in one after another as fast as somebody can
// type. Every candidate has to end up with their own record: an identifier
// derived from the clock would collide and silently overwrite one child's
// paper with another's.
func TestCandidatesKeyedInRapidlyGetDistinctIdentifiers(t *testing.T) {
	r := New()
	if err := r.SetTest(paper()); err != nil {
		t.Fatalf("configuring: %v", err)
	}
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		saved, err := r.PutCandidate(Candidate{Name: "Candidate", Marks: []SectionMark{
			{Section: "Mathematics", Marks: i % 101}, {Section: "Science", Marks: 100 - i%101},
		}})
		if err != nil {
			t.Fatalf("putting candidate %d: %v", i, err)
		}
		if seen[saved.ID] {
			t.Fatalf("candidate %d reused the identifier %q", i, saved.ID)
		}
		seen[saved.ID] = true
	}
	if len(r.Candidates) != 200 {
		t.Fatalf("200 candidates were keyed in, the register holds %d", len(r.Candidates))
	}
	if len(r.RankList().Ranked) != 200 {
		t.Fatalf("every one of them should be on the merit list, got %d", len(r.RankList().Ranked))
	}
}
