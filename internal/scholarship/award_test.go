package scholarship

import (
	"strings"
	"testing"
)

// Every waiver decision has to show its basis, because the family is the
// person who most needs to understand it: the score, the rank, the band the
// rank fell in, and the arithmetic that got to the amount payable.
func TestAwardShowsItsBasis(t *testing.T) {
	config := paper()
	ranked := Ranked{CandidateID: "c1", RollNo: "SCH-0007", Score: 173, Rank: 7}
	award := AwardFor(config, ranked, 124)

	if award.Fee == nil {
		t.Fatalf("rank 7 is inside band A and must carry a fee decision")
	}
	if award.Fee.BandLabel != "Band A" || award.Fee.WaiverPercent != "75%" {
		t.Errorf("rank 7 should be band A at 75%%, got %q at %s", award.Fee.BandLabel, award.Fee.WaiverPercent)
	}
	if award.Fee.WaiverPaise != 2887500 || award.Fee.PayablePaise != 962500 {
		t.Errorf("75%% of ₹38,500 is ₹28,875 waived and ₹9,625 payable, got ₹%s and ₹%s",
			FormatPaise(award.Fee.WaiverPaise), FormatPaise(award.Fee.PayablePaise))
	}
	if award.Fee.WaiverPaise+award.Fee.PayablePaise != award.Fee.FullFeePaise {
		t.Errorf("the waiver and the payable amount have to add back to the full fee")
	}

	basis := strings.Join(award.Basis, "\n")
	for _, want := range []string{
		"Scored 173 out of 200",
		"held on 2026-11-15",
		"rank 7 of 124 candidates",
		`band "Band A" (ranks 1–10)`,
		"waiver of 75%",
		"₹38,500.00 − waiver ₹28,875.00 = ₹9,625.00 payable",
		"rounded half-up",
		"configuration version 1",
	} {
		if !strings.Contains(basis, want) {
			t.Errorf("the basis shown to a family should say %q; it reads:\n%s", want, basis)
		}
	}
	if award.ConfigDigest != config.Digest() {
		t.Errorf("the award should carry the fingerprint of the rules that decided it")
	}
	if award.TieRule == "" {
		t.Errorf("the award should carry the published tie rule")
	}
}

// A rank that falls in no band has had no decision made about it. Reporting
// that as a nought-per-cent waiver would present the tool's silence as the
// centre's decision, which is the worst failure mode in this catalogue.
func TestARankInNoBandIsAProblemNotAZeroWaiver(t *testing.T) {
	config := paper() // bands cover ranks 1 to 100
	award := AwardFor(config, Ranked{RollNo: "SCH-0142", Score: 12, Rank: 142}, 160)

	if award.Fee != nil {
		t.Fatalf("rank 142 is past the last band, so there must be no fee decision at all, got %+v", award.Fee)
	}
	if award.Decided() {
		t.Errorf("Decided() must be false when no band matched")
	}
	for _, want := range []string{"no configured rank band", "ranks 1 to 100", "No waiver has been decided", "rank 142"} {
		if !strings.Contains(award.Problem, want) {
			t.Errorf("the problem should say %q, it reads: %s", want, award.Problem)
		}
	}
	if !strings.Contains(strings.Join(award.Basis, "\n"), "no configured rank band") {
		t.Errorf("the basis shown to the operator should carry the problem too")
	}
}

func TestSummariseCountsByBandAndKeepsUnmatchedSeparate(t *testing.T) {
	config := paper()
	awards := []Award{
		AwardFor(config, Ranked{RollNo: "A", Rank: 1}, 5),
		AwardFor(config, Ranked{RollNo: "B", Rank: 10}, 5),
		AwardFor(config, Ranked{RollNo: "C", Rank: 11}, 5),
		AwardFor(config, Ranked{RollNo: "D", Rank: 26}, 5),
		AwardFor(config, Ranked{RollNo: "E", Rank: 500}, 5),
	}
	summary := Summarise(config, awards)

	if len(summary.Unmatched) != 1 || summary.Unmatched[0] != "E" {
		t.Fatalf("rank 500 matched no band and must be listed separately, got %v", summary.Unmatched)
	}
	if summary.TotalDecided != 4 {
		t.Errorf("four candidates had a decision, got %d", summary.TotalDecided)
	}
	want := map[string]int{"Band A": 2, "Band B": 1, "Band C": 1}
	for _, b := range summary.Bands {
		if b.Candidates != want[b.Label] {
			t.Errorf("%s has %d candidates, want %d", b.Label, b.Candidates, want[b.Label])
		}
	}
	// Two at 75%, one at 50%, one at nought, on a ₹38,500 fee.
	if summary.TotalWaived != 2*2887500+1925000 {
		t.Errorf("total waived is ₹%s, which is not the sum of the bands", FormatPaise(summary.TotalWaived))
	}
	if summary.TotalWaived+summary.TotalPayable != summary.FullFeeAtRisk {
		t.Errorf("waived plus payable has to equal the full fee across every decided candidate")
	}
}

// The printable note a family gets carries the roll number and no name: the
// centre writes the name on it. A sheet left on a desk is a sheet of numbers.
func TestExplainTextCarriesTheRollNumberAndNoName(t *testing.T) {
	award := AwardFor(paper(), Ranked{CandidateID: "c1", RollNo: "SCH-0007", Score: 173, Rank: 7}, 124)
	text := award.ExplainText()
	if !strings.Contains(text, "SCH-0007") {
		t.Errorf("the note should carry the roll number")
	}
	if !strings.Contains(text, "Tie rule as published") {
		t.Errorf("the note should carry the published tie rule")
	}
	if strings.Contains(strings.ToLower(text), "candidate c1") {
		t.Errorf("the note should not carry an internal identifier")
	}
}
