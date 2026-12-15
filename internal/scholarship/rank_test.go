package scholarship

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

// paper is the fixture every ranking test is built on: two sections of 100,
// a ₹38,500 fee, and bands that put a boundary between rank 10 and rank 11 —
// which is exactly where the awkward ties in these tests land.
func paper() TestConfig {
	return TestConfig{
		Name:        "Scholarship cum admission test",
		HeldOn:      MustParseDate("2026-11-15"),
		Sections:    []Section{{Name: "Mathematics", MaxMarks: 100}, {Name: "Science", MaxMarks: 100}},
		FeePaise:    3850000,
		Bands:       []Band{{Label: "Band A", FromRank: 1, ToRank: 10, WaiverBP: 7500}, {Label: "Band B", FromRank: 11, ToRank: 25, WaiverBP: 5000}, {Label: "Band C", FromRank: 26, ToRank: 100, WaiverBP: 0}},
		TieBreakers: []TieBreaker{},
		ResidualTie: ShareBestRank,
		Version:     1,
	}
}

func candidate(id string, maths, science int) Candidate {
	return Candidate{
		ID:     id,
		RollNo: id,
		Name:   "Candidate " + id,
		Marks: []SectionMark{
			{Section: "Mathematics", Marks: maths},
			{Section: "Science", Marks: science},
		},
	}
}

// leaders builds n candidates on strictly descending totals, so ranks 1..n are
// never in doubt and the test can put its tie exactly where it wants it.
func leaders(n int) []Candidate {
	out := make([]Candidate, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, candidate(fmt.Sprintf("SCH-%04d", i+1), 100, 99-i))
	}
	return out
}

func rankOf(list RankList, roll string) (Ranked, bool) {
	for _, r := range list.Ranked {
		if r.RollNo == roll {
			return r, true
		}
	}
	return Ranked{}, false
}

// A tie at a band boundary is the fairness case, and it is not hypothetical:
// with two hundred candidates on a two-hundred-mark paper, several ties are
// certain and some of them will straddle a cut-off. The rule that resolves
// them is configured, published, and the same for everybody — and above all,
// both candidates get the SAME answer.
func TestTieAtABandBoundary(t *testing.T) {
	cases := []struct {
		name       string
		residual   ResidualTie
		tiedCount  int
		wantRank   int
		wantBand   string
		wantWaiver string
		nextRank   int
	}{
		{
			name:       "two candidates straddling the rank 10/11 cut-off, best rank shared",
			residual:   ShareBestRank,
			tiedCount:  2,
			wantRank:   10,
			wantBand:   "Band A",
			wantWaiver: "75%",
			nextRank:   12,
		},
		{
			name:       "two candidates straddling the rank 10/11 cut-off, worst rank shared",
			residual:   ShareWorstRank,
			tiedCount:  2,
			wantRank:   11,
			wantBand:   "Band B",
			wantWaiver: "50%",
			nextRank:   12,
		},
		{
			name:       "three candidates spanning the cut-off, best rank shared",
			residual:   ShareBestRank,
			tiedCount:  3,
			wantRank:   10,
			wantBand:   "Band A",
			wantWaiver: "75%",
			nextRank:   13,
		},
		{
			name:       "three candidates spanning the cut-off, worst rank shared",
			residual:   ShareWorstRank,
			tiedCount:  3,
			wantRank:   12,
			wantBand:   "Band B",
			wantWaiver: "50%",
			nextRank:   13,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := paper()
			config.ResidualTie = c.residual

			candidates := leaders(9) // ranks 1 to 9, no doubt about them
			tied := []string{}
			for i := 0; i < c.tiedCount; i++ {
				roll := fmt.Sprintf("TIE-%d", i+1)
				tied = append(tied, roll)
				candidates = append(candidates, candidate(roll, 90, 1))
			}
			candidates = append(candidates, candidate("AFTER-1", 80, 1))

			list := Rank(config, candidates)
			awards := Awards(config, list)
			byRoll := map[string]Award{}
			for _, a := range awards {
				byRoll[a.RollNo] = a
			}

			for _, roll := range tied {
				ranked, ok := rankOf(list, roll)
				if !ok {
					t.Fatalf("%s is missing from the merit list", roll)
				}
				if ranked.Rank != c.wantRank {
					t.Errorf("%s got rank %d, want %d", roll, ranked.Rank, c.wantRank)
				}
				if !ranked.SharedRank {
					t.Errorf("%s should be marked as sharing its rank", roll)
				}
				if len(ranked.TiedWith) != c.tiedCount-1 {
					t.Errorf("%s should name the %d other candidate(s) it is level with, got %v", roll, c.tiedCount-1, ranked.TiedWith)
				}
				if !strings.Contains(ranked.TieNote, "Level on 91 marks") {
					t.Errorf("%s should carry a readable tie note, got %q", roll, ranked.TieNote)
				}
				award := byRoll[roll]
				if award.Fee == nil {
					t.Fatalf("%s has no fee decision", roll)
				}
				if award.Fee.BandLabel != c.wantBand {
					t.Errorf("%s landed in %q, want %q", roll, award.Fee.BandLabel, c.wantBand)
				}
				if award.Fee.WaiverPercent != c.wantWaiver {
					t.Errorf("%s got a %s waiver, want %s", roll, award.Fee.WaiverPercent, c.wantWaiver)
				}
			}

			// The whole point: every candidate in the tie is offered exactly
			// the same fee, to the paisa.
			first := byRoll[tied[0]].Fee.PayablePaise
			for _, roll := range tied[1:] {
				if byRoll[roll].Fee.PayablePaise != first {
					t.Errorf("%s is being asked for ₹%s while %s is asked for ₹%s on the same marks",
						roll, FormatPaise(byRoll[roll].Fee.PayablePaise), tied[0], FormatPaise(first))
				}
			}

			after, ok := rankOf(list, "AFTER-1")
			if !ok {
				t.Fatalf("the candidate after the tie is missing from the merit list")
			}
			if after.Rank != c.nextRank {
				t.Errorf("the candidate after a %d-way tie got rank %d, want %d", c.tiedCount, after.Rank, c.nextRank)
			}
		})
	}
}

// The same input set ranked twice has to come out identical. A merit list that
// depends on the order papers were keyed in is not a merit list.
func TestRankingIsDeterministicWhateverOrderTheInputArrivesIn(t *testing.T) {
	config := paper()
	config.TieBreakers = []TieBreaker{{Key: TieSectionScore, Section: "Mathematics"}}

	candidates := []Candidate{
		candidate("SCH-0001", 95, 90),
		candidate("SCH-0002", 90, 95), // same total as 0001, lower maths
		candidate("SCH-0003", 90, 95), // level with 0002 on everything
		candidate("SCH-0004", 88, 88),
		candidate("SCH-0005", 70, 100),
		candidate("SCH-0006", 100, 70), // same total as 0005, higher maths
		candidate("SCH-0007", 10, 10),
	}

	reference := Rank(config, candidates)
	if len(reference.Ranked) != len(candidates) {
		t.Fatalf("every marked candidate should be ranked, got %d of %d", len(reference.Ranked), len(candidates))
	}

	source := rand.New(rand.NewPCG(7, 11))
	for attempt := 0; attempt < 50; attempt++ {
		shuffled := append([]Candidate(nil), candidates...)
		source.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		got := Rank(config, shuffled)
		if !reflect.DeepEqual(got, reference) {
			t.Fatalf("shuffle %d produced a different merit list\n got %+v\nwant %+v", attempt, got.Ranked, reference.Ranked)
		}
	}
}

// A configured tie-breaker separates candidates on the same total, and the
// explanation names which one did it.
func TestTieBreakersSeparateAndSaySo(t *testing.T) {
	config := paper()
	config.TieBreakers = []TieBreaker{{Key: TieSectionScore, Section: "Mathematics"}}

	candidates := append(leaders(9),
		candidate("HI-MATHS", 95, 0),
		candidate("LO-MATHS", 90, 5), // same total of 95, lower maths
	)
	list := Rank(config, candidates)

	hi, _ := rankOf(list, "HI-MATHS")
	lo, _ := rankOf(list, "LO-MATHS")
	if hi.Rank != 10 || lo.Rank != 11 {
		t.Fatalf("the higher maths mark should take rank 10 and the other rank 11, got %d and %d", hi.Rank, lo.Rank)
	}
	if hi.SharedRank || lo.SharedRank {
		t.Errorf("neither candidate shares a rank once the tie-breaker has separated them")
	}
	if !strings.Contains(hi.TieNote, "Equal on 95 marks with 1 other") {
		t.Errorf("the separated candidate should still be told it was a tie: %q", hi.TieNote)
	}

	var steps []string
	for _, g := range list.TieGroups {
		if g.Score == 95 {
			steps = g.Steps
		}
	}
	if len(steps) != 1 || !strings.Contains(steps[0], "higher mark in Mathematics put HI-MATHS ahead of LO-MATHS") {
		t.Errorf("the tie group should name the step that decided it, got %v", steps)
	}
}

// Each tie-breaker in the chain, and the fact that a step with nothing to work
// with hands on to the next rather than inventing an order.
func TestTieBreakerChain(t *testing.T) {
	withWrong := func(id string, maths, science, wrong int) Candidate {
		c := candidate(id, maths, science)
		c.Marks[0].Wrong = wrong
		return c
	}
	cases := []struct {
		name     string
		breakers []TieBreaker
		a, b     Candidate
		wantHead string
	}{
		{
			name:     "fewer wrong answers wins",
			breakers: []TieBreaker{{Key: TieFewerWrong}},
			a:        withWrong("A", 50, 50, 4),
			b:        withWrong("B", 50, 50, 2),
			wantHead: "B",
		},
		{
			name:     "the earlier paper wins",
			breakers: []TieBreaker{{Key: TieEarlierSubmitted}},
			a:        func() Candidate { c := candidate("A", 50, 50); c.HandedInMin = 95; return c }(),
			b:        func() Candidate { c := candidate("B", 50, 50); c.HandedInMin = 80; return c }(),
			wantHead: "B",
		},
		{
			name:     "the older candidate wins",
			breakers: []TieBreaker{{Key: TieOlderCandidate}},
			a:        func() Candidate { c := candidate("A", 50, 50); c.BornOn = MustParseDate("2012-06-01"); return c }(),
			b:        func() Candidate { c := candidate("B", 50, 50); c.BornOn = MustParseDate("2011-06-01"); return c }(),
			wantHead: "B",
		},
		{
			name:     "the younger candidate wins",
			breakers: []TieBreaker{{Key: TieYoungerCandidate}},
			a:        func() Candidate { c := candidate("A", 50, 50); c.BornOn = MustParseDate("2012-06-01"); return c }(),
			b:        func() Candidate { c := candidate("B", 50, 50); c.BornOn = MustParseDate("2011-06-01"); return c }(),
			wantHead: "A",
		},
		{
			name:     "a step with no data hands on to the next",
			breakers: []TieBreaker{{Key: TieEarlierSubmitted}, {Key: TieFewerWrong}},
			a:        withWrong("A", 50, 50, 6), // no hand-in time on either
			b:        withWrong("B", 50, 50, 1),
			wantHead: "B",
		},
		{
			name:     "the first step that separates them decides",
			breakers: []TieBreaker{{Key: TieSectionScore, Section: "Mathematics"}, {Key: TieFewerWrong}},
			a:        withWrong("A", 60, 40, 9),
			b:        withWrong("B", 40, 60, 0),
			wantHead: "A",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := paper()
			config.TieBreakers = c.breakers
			list := Rank(config, []Candidate{c.a, c.b})
			head, _ := rankOf(list, c.wantHead)
			if head.Rank != 1 {
				t.Fatalf("%s should be at rank 1, got %d (%v)", c.wantHead, head.Rank, list.Ranked)
			}
			if head.SharedRank {
				t.Fatalf("%s should not be sharing a rank", c.wantHead)
			}
		})
	}
}

// An unbroken tie never silently depends on the slice order, in either
// direction, and the pair is marked as sharing.
func TestAnUnbrokenTieSharesARank(t *testing.T) {
	config := paper()
	config.TieBreakers = []TieBreaker{{Key: TieSectionScore, Section: "Mathematics"}, {Key: TieFewerWrong}}
	forwards := Rank(config, []Candidate{candidate("A", 50, 50), candidate("B", 50, 50)})
	backwards := Rank(config, []Candidate{candidate("B", 50, 50), candidate("A", 50, 50)})
	if !reflect.DeepEqual(forwards, backwards) {
		t.Fatalf("two candidates this tool cannot separate must rank identically whichever way round they arrive")
	}
	for _, r := range forwards.Ranked {
		if r.Rank != 1 || !r.SharedRank {
			t.Errorf("%s should hold a shared rank 1, got rank %d shared=%v", r.RollNo, r.Rank, r.SharedRank)
		}
	}
}

// Absent and part-marked papers are kept off the merit list and named. A paper
// with one section un-keyed must never be ranked on a partial total: it would
// rank below where it belongs and quietly cost the child a band.
func TestAbsentAndPartMarkedPapersAreNotRanked(t *testing.T) {
	config := paper()
	absent := candidate("ABSENT-1", 0, 0)
	absent.Marks = nil
	absent.Absent = true
	partial := candidate("PART-1", 98, 0)
	partial.Marks = partial.Marks[:1] // Science never keyed in

	list := Rank(config, []Candidate{candidate("SCH-0001", 50, 50), absent, partial})

	if len(list.Ranked) != 1 {
		t.Fatalf("only the fully marked paper should be ranked, got %d", len(list.Ranked))
	}
	if len(list.Absent) != 1 || list.Absent[0] != "ABSENT-1" {
		t.Errorf("the absent candidate should be named, got %v", list.Absent)
	}
	if len(list.Incomplete) != 1 || !strings.Contains(list.Incomplete[0], "PART-1") || !strings.Contains(list.Incomplete[0], "Science") {
		t.Errorf("the part-marked paper should be named with the missing section, got %v", list.Incomplete)
	}
}

// A tie-breaker with no data behind it is a trap: a blank wrong-answer count
// is indistinguishable from a genuine nought, so the operator is told.
func TestTieBreakersWithNoDataRaiseAProblem(t *testing.T) {
	config := paper()
	config.TieBreakers = []TieBreaker{{Key: TieFewerWrong}, {Key: TieEarlierSubmitted}, {Key: TieOlderCandidate}}
	list := Rank(config, []Candidate{candidate("SCH-0001", 50, 50), candidate("SCH-0002", 40, 40)})

	joined := strings.Join(list.Problems, "\n")
	for _, want := range []string{"no wrong-answer count", "no hand-in time", "no date of birth"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the operator should be warned about %q; problems were:\n%s", want, joined)
		}
	}
}

func TestEmptyRegisterRanksNobodyWithoutComplaining(t *testing.T) {
	list := Rank(paper(), nil)
	if len(list.Ranked) != 0 || len(list.Problems) != 0 {
		t.Fatalf("an empty candidate list is not a problem, it is an empty list: %+v", list)
	}
	if list.TieRule == "" {
		t.Errorf("the published tie rule should be there even with nobody on the list")
	}
}
