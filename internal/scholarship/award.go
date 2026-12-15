package scholarship

import (
	"fmt"
	"strings"
)

// Award is one candidate's waiver decision and the whole of its reasoning.
//
// It is built to be read by the family, not only by the centre. Score, rank,
// the tie rule, the band the rank fell in, the percentage that band carries,
// and the arithmetic from the full fee to the amount payable are all here, in
// one object, so that "why is my child's fee ₹9,625?" has an answer that does
// not depend on anybody's memory.
type Award struct {
	CandidateID   string       `json:"candidateId"`
	RollNo        string       `json:"rollNo"`
	TestName      string       `json:"testName"`
	HeldOn        Date         `json:"heldOn"`
	Score         int          `json:"score"`
	MaxMarks      int          `json:"maxMarks"`
	Rank          int          `json:"rank"`
	RankedOutOf   int          `json:"rankedOutOf"`
	SharedRank    bool         `json:"sharedRank"`
	TiedWith      []string     `json:"tiedWith"`
	TieNote       string       `json:"tieNote"`
	TieRule       string       `json:"tieRule"`
	Fee           *FeeDecision `json:"fee"`
	Problem       string       `json:"problem,omitempty"`
	Basis         []string     `json:"basis"`
	ConfigVersion int          `json:"configVersion"`
	ConfigDigest  string       `json:"configDigest"`
}

// FeeDecision is the money part of an award, and it is a pointer on Award for
// one reason: when a rank falls in no configured band there is no decision,
// and a nil is the only honest way to say so. A zero-valued struct would read
// as "nought per cent waiver, full fee payable", which is a decision nobody
// made. Callers must check Award.Fee for nil; Register.Enroll refuses to lock
// a fee without one.
type FeeDecision struct {
	BandLabel     string `json:"bandLabel"`
	BandFromRank  int    `json:"bandFromRank"`
	BandToRank    int    `json:"bandToRank"`
	WaiverBP      int    `json:"waiverBasisPoints"`
	WaiverPercent string `json:"waiverPercent"`
	FullFeePaise  int64  `json:"fullFeePaise"`
	WaiverPaise   int64  `json:"waiverPaise"`
	PayablePaise  int64  `json:"payablePaise"`
	Rounding      string `json:"rounding"`
}

// Decided reports whether this award carries a fee decision at all.
func (a Award) Decided() bool { return a.Fee != nil }

// AwardFor turns a place on the merit list into a waiver decision.
//
// It never falls back to a default. If the rank is outside every configured
// band, Fee is nil and Problem says so in words a centre can act on.
func AwardFor(config TestConfig, ranked Ranked, rankedOutOf int) Award {
	a := Award{
		CandidateID:   ranked.CandidateID,
		RollNo:        ranked.RollNo,
		TestName:      config.Name,
		HeldOn:        config.HeldOn,
		Score:         ranked.Score,
		MaxMarks:      config.MaxMarks(),
		Rank:          ranked.Rank,
		RankedOutOf:   rankedOutOf,
		SharedRank:    ranked.SharedRank,
		TiedWith:      ranked.TiedWith,
		TieNote:       ranked.TieNote,
		TieRule:       config.TieRuleText(),
		ConfigVersion: config.Version,
		ConfigDigest:  config.Digest(),
	}
	if a.TiedWith == nil {
		a.TiedWith = []string{}
	}

	a.Basis = append(a.Basis, fmt.Sprintf("Scored %d out of %d in %s%s.",
		a.Score, a.MaxMarks, config.Name, heldSuffix(config.HeldOn)))
	a.Basis = append(a.Basis, fmt.Sprintf("Placed at rank %d of %d candidates on the merit list.", a.Rank, rankedOutOf))
	if a.TieNote != "" {
		a.Basis = append(a.Basis, a.TieNote)
	}

	band, ok := config.BandFor(ranked.Rank)
	if !ok {
		a.Problem = fmt.Sprintf(
			"Rank %d falls in no configured rank band — the bands cover ranks 1 to %d. No waiver has been decided for this candidate, and this tool will not assume one. Add a band that covers rank %d, or record the centre's decision for this candidate another way.",
			ranked.Rank, config.HighestBandedRank(), ranked.Rank)
		a.Basis = append(a.Basis, a.Problem)
		return a
	}

	waiver := WaiverOn(config.FeePaise, band.WaiverBP)
	a.Fee = &FeeDecision{
		BandLabel:     band.Label,
		BandFromRank:  band.FromRank,
		BandToRank:    band.ToRank,
		WaiverBP:      band.WaiverBP,
		WaiverPercent: FormatBasisPoints(band.WaiverBP),
		FullFeePaise:  config.FeePaise,
		WaiverPaise:   waiver,
		PayablePaise:  config.FeePaise - waiver,
		Rounding:      RoundingNote,
	}
	a.Basis = append(a.Basis, fmt.Sprintf("Rank %d is in band %q (%s), which carries a waiver of %s of the course fee.",
		ranked.Rank, band.Label, band.RankRange(), FormatBasisPoints(band.WaiverBP)))
	a.Basis = append(a.Basis, fmt.Sprintf("Full course fee ₹%s − waiver ₹%s = ₹%s payable.",
		FormatPaise(a.Fee.FullFeePaise), FormatPaise(a.Fee.WaiverPaise), FormatPaise(a.Fee.PayablePaise)))
	a.Basis = append(a.Basis, RoundingNote)
	a.Basis = append(a.Basis, fmt.Sprintf("Decided under test configuration version %d (fingerprint %s).",
		config.Version, a.ConfigDigest))
	return a
}

func heldSuffix(heldOn Date) string {
	if heldOn.Zero() {
		return ""
	}
	return ", held on " + heldOn.String()
}

// Awards runs every ranked candidate through AwardFor.
func Awards(config TestConfig, list RankList) []Award {
	out := make([]Award, 0, len(list.Ranked))
	for _, r := range list.Ranked {
		out = append(out, AwardFor(config, r, len(list.Ranked)))
	}
	return out
}

// BandCount is how many candidates landed in one band and what that costs the
// centre in waived fee — the number a centre needs before it publishes a band
// set, because a generous slab across two hundred candidates is a budget.
type BandCount struct {
	Label        string `json:"label"`
	RankRange    string `json:"rankRange"`
	WaiverPct    string `json:"waiverPercent"`
	Candidates   int    `json:"candidates"`
	WaivedPaise  int64  `json:"waivedPaise"`
	PayablePaise int64  `json:"payablePaise"`
}

// AwardSummary counts the merit list by band, and counts separately the
// candidates whose rank matched no band at all. That last number is shown as a
// problem, never folded into a total.
type AwardSummary struct {
	Bands         []BandCount `json:"bands"`
	Unmatched     []string    `json:"unmatched"`
	TotalWaived   int64       `json:"totalWaivedPaise"`
	TotalPayable  int64       `json:"totalPayablePaise"`
	TotalDecided  int         `json:"totalDecided"`
	FullFeeAtRisk int64       `json:"fullFeeIfNoWaiverPaise"`
}

// Summarise counts awards by band.
func Summarise(config TestConfig, awards []Award) AwardSummary {
	out := AwardSummary{Bands: []BandCount{}, Unmatched: []string{}}
	index := map[string]int{}
	for _, b := range config.Bands {
		index[b.Label] = len(out.Bands)
		out.Bands = append(out.Bands, BandCount{
			Label:     b.Label,
			RankRange: b.RankRange(),
			WaiverPct: FormatBasisPoints(b.WaiverBP),
		})
	}
	for _, a := range awards {
		if a.Fee == nil {
			out.Unmatched = append(out.Unmatched, a.RollNo)
			continue
		}
		out.TotalDecided++
		out.TotalWaived += a.Fee.WaiverPaise
		out.TotalPayable += a.Fee.PayablePaise
		out.FullFeeAtRisk += a.Fee.FullFeePaise
		if i, ok := index[a.Fee.BandLabel]; ok {
			out.Bands[i].Candidates++
			out.Bands[i].WaivedPaise += a.Fee.WaiverPaise
			out.Bands[i].PayablePaise += a.Fee.PayablePaise
		}
	}
	return out
}

// ExplainText renders an award as the printable note a centre hands to a
// family. It carries the roll number, never the name: the centre writes the
// name on it, or prints it from the candidate list where names are shown
// deliberately.
func (a Award) ExplainText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Scholarship test result and fee decision\n")
	fmt.Fprintf(&b, "Roll number: %s\n", a.RollNo)
	for _, line := range a.Basis {
		fmt.Fprintf(&b, "\n- %s", line)
	}
	fmt.Fprintf(&b, "\n\nTie rule as published: %s\n", a.TieRule)
	return b.String()
}
