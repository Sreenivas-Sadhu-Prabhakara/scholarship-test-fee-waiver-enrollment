package scholarship

import (
	"fmt"
	"sort"
	"strings"
)

// Ranked is one candidate's place on the merit list, with everything needed to
// say how it was arrived at.
type Ranked struct {
	CandidateID string   `json:"candidateId"`
	RollNo      string   `json:"rollNo"`
	Score       int      `json:"score"`
	Rank        int      `json:"rank"`
	SharedRank  bool     `json:"sharedRank"`
	TiedWith    []string `json:"tiedWith"`
	TieNote     string   `json:"tieNote"`
}

// SharedRank is a set of candidates this tool could not separate, and the one
// rank all of them hold.
type SharedRank struct {
	Rank    int      `json:"rank"`
	RollNos []string `json:"rollNos"`
}

// TieGroup is every candidate who finished on one total, and what the tie rule
// did with them. It exists so that a centre can show its working on the one
// thing parents argue about.
type TieGroup struct {
	Score       int          `json:"score"`
	RollNos     []string     `json:"rollNos"`
	Split       bool         `json:"split"`
	Steps       []string     `json:"steps"`
	SharedRanks []SharedRank `json:"sharedRanks"`
}

// RankList is a whole merit list plus the candidates that are deliberately not
// on it. Absent and part-marked papers are kept out and named, never ranked on
// a total that is missing a section.
type RankList struct {
	Ranked     []Ranked   `json:"ranked"`
	TieGroups  []TieGroup `json:"tieGroups"`
	Absent     []string   `json:"absent"`
	Incomplete []string   `json:"incomplete"`
	Problems   []string   `json:"problems"`
	TieRule    string     `json:"tieRule"`
}

// Rank builds the merit list.
//
// Three properties this function is built to hold, each covered by a test:
//
//  1. It is a pure function of the candidate set and the configuration. Shuffle
//     the input and the output is identical, so a merit list cannot change
//     because of the order papers happened to be keyed in.
//  2. Candidates this tool cannot separate get the SAME rank, and therefore the
//     same band and the same fee. There is no position that depends on where a
//     sort put somebody.
//  3. Only fully marked papers are ranked. An absent candidate and a candidate
//     with one section un-keyed are reported separately, by roll number.
func Rank(config TestConfig, candidates []Candidate) RankList {
	out := RankList{
		Ranked:     []Ranked{},
		TieGroups:  []TieGroup{},
		Absent:     []string{},
		Incomplete: []string{},
		Problems:   []string{},
		TieRule:    config.TieRuleText(),
	}

	sitters := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		switch c.Status(config) {
		case StatusAbsent:
			out.Absent = append(out.Absent, c.RollNo)
		case StatusIncomplete:
			out.Incomplete = append(out.Incomplete, fmt.Sprintf("%s (no mark yet for %s)",
				c.RollNo, strings.Join(c.MissingSections(config), ", ")))
		default:
			sitters = append(sitters, c)
		}
	}
	sort.Strings(out.Absent)
	sort.Strings(out.Incomplete)
	out.Problems = append(out.Problems, tieDataProblems(config, sitters)...)

	// Highest total first. The identifier is the last key only so that the
	// slice order is defined; candidates who compare equal under the whole
	// tie rule are given one shared rank below, so this fallback can never
	// change anybody's band.
	ordered := append([]Candidate(nil), sitters...)
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.Score() != b.Score() {
			return a.Score() > b.Score()
		}
		if d := compareTieBreakers(config, a, b); d != 0 {
			return d < 0
		}
		return a.ID < b.ID
	})

	ahead := 0
	for start := 0; start < len(ordered); {
		end := start
		for end < len(ordered) && ordered[end].Score() == ordered[start].Score() {
			end++
		}
		group := ordered[start:end]
		subgroups := splitByTieBreakers(config, group)
		out.TieGroups = append(out.TieGroups, rankSubgroups(config, &out, subgroups, &ahead))
		start = end
	}

	// A tie group of one is not a tie; drop it from the explanation.
	kept := out.TieGroups[:0]
	for _, g := range out.TieGroups {
		if len(g.RollNos) > 1 {
			kept = append(kept, g)
		}
	}
	out.TieGroups = kept
	return out
}

// rankSubgroups assigns ranks to one score group's subgroups and records the
// explanation. ahead is the count of candidates placed strictly before this
// group and is advanced as the group is consumed.
func rankSubgroups(config TestConfig, out *RankList, subgroups [][]Candidate, ahead *int) TieGroup {
	group := TieGroup{Steps: []string{}, SharedRanks: []SharedRank{}}
	if len(subgroups) > 0 && len(subgroups[0]) > 0 {
		group.Score = subgroups[0][0].Score()
	}
	for _, sub := range subgroups {
		for _, c := range sub {
			group.RollNos = append(group.RollNos, c.RollNo)
		}
	}
	group.Split = len(subgroups) > 1

	// Which tie-breaker separated each pair of adjacent subgroups.
	for i := 1; i < len(subgroups); i++ {
		front, behind := subgroups[i-1][0], subgroups[i][0]
		if name, ok := decidingTieBreaker(config, front, behind); ok {
			group.Steps = append(group.Steps, fmt.Sprintf("%s put %s ahead of %s",
				name, front.RollNo, behind.RollNo))
		}
	}

	total := len(group.RollNos)
	for _, sub := range subgroups {
		rank := *ahead + 1
		if config.ResidualTie == ShareWorstRank {
			rank = *ahead + len(sub)
		}
		shared := len(sub) > 1
		rolls := make([]string, 0, len(sub))
		for _, c := range sub {
			rolls = append(rolls, c.RollNo)
		}
		if shared {
			group.SharedRanks = append(group.SharedRanks, SharedRank{Rank: rank, RollNos: rolls})
		}
		for _, c := range sub {
			r := Ranked{
				CandidateID: c.ID,
				RollNo:      c.RollNo,
				Score:       c.Score(),
				Rank:        rank,
				SharedRank:  shared,
				TiedWith:    others(rolls, c.RollNo),
			}
			switch {
			case shared:
				r.TieNote = fmt.Sprintf("Level on %d marks with %s after every configured tie-breaker, so they share rank %d — %s.",
					c.Score(), strings.Join(r.TiedWith, ", "), rank, config.ResidualTie.Describe())
			case total > 1:
				r.TieNote = fmt.Sprintf("Equal on %d marks with %d other candidate(s); the configured tie rule separated them.",
					c.Score(), total-1)
			}
			out.Ranked = append(out.Ranked, r)
		}
		*ahead += len(sub)
	}
	return group
}

func others(all []string, self string) []string {
	rest := make([]string, 0, len(all))
	for _, v := range all {
		if v != self {
			rest = append(rest, v)
		}
	}
	return rest
}

// splitByTieBreakers takes candidates already ordered within one score and cuts
// them into runs that the tie rule cannot separate. Each run shares a rank.
func splitByTieBreakers(config TestConfig, group []Candidate) [][]Candidate {
	subgroups := [][]Candidate{}
	for start := 0; start < len(group); {
		end := start + 1
		for end < len(group) && compareTieBreakers(config, group[start], group[end]) == 0 {
			end++
		}
		sub := append([]Candidate(nil), group[start:end]...)
		// Presentation order inside a shared rank only — every member holds
		// the same rank, so this cannot affect a waiver.
		sort.Slice(sub, func(i, j int) bool { return sub[i].RollNo < sub[j].RollNo })
		subgroups = append(subgroups, sub)
		start = end
	}
	return subgroups
}

// compareTieBreakers walks the configured tie-breakers in order and returns
// -1 if a goes ahead of b, +1 if behind, and 0 if every configured step left
// them exactly level.
func compareTieBreakers(config TestConfig, a, b Candidate) int {
	for _, t := range config.TieBreakers {
		if d := compareOne(t, a, b); d != 0 {
			return d
		}
	}
	return 0
}

// decidingTieBreaker names the first configured step that separated two
// candidates, for the explanation shown to a family.
func decidingTieBreaker(config TestConfig, a, b Candidate) (string, bool) {
	for _, t := range config.TieBreakers {
		if compareOne(t, a, b) != 0 {
			return t.Describe(), true
		}
	}
	return "", false
}

// compareOne applies a single tie-breaker. A step that has nothing to work
// with — no wrong-answer count, no hand-in time, no date of birth — returns 0
// and the next step is tried; it never invents an order. Register-level
// problems warn the operator when a configured step has no data behind it.
func compareOne(t TieBreaker, a, b Candidate) int {
	switch t.Key {
	case TieSectionScore:
		as, aok := a.SectionScore(t.Section)
		bs, bok := b.SectionScore(t.Section)
		if !aok || !bok || as == bs {
			return 0
		}
		return sign(bs - as) // higher section mark goes ahead
	case TieFewerWrong:
		if a.Wrong() == b.Wrong() {
			return 0
		}
		return sign(a.Wrong() - b.Wrong()) // fewer wrong goes ahead
	case TieEarlierSubmitted:
		if a.HandedInMin == 0 || b.HandedInMin == 0 || a.HandedInMin == b.HandedInMin {
			return 0
		}
		return sign(a.HandedInMin - b.HandedInMin) // earlier goes ahead
	case TieOlderCandidate:
		if a.BornOn.Zero() || b.BornOn.Zero() || a.BornOn.Equal(b.BornOn) {
			return 0
		}
		if a.BornOn.Before(b.BornOn) {
			return -1
		}
		return 1
	case TieYoungerCandidate:
		if a.BornOn.Zero() || b.BornOn.Zero() || a.BornOn.Equal(b.BornOn) {
			return 0
		}
		if a.BornOn.After(b.BornOn) {
			return -1
		}
		return 1
	default:
		return 0
	}
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	default:
		return 0
	}
}

// tieDataProblems warns where a configured tie-breaker has nothing to work
// with. This matters most for "fewer wrong answers": a blank wrong-answer
// count is indistinguishable from a genuine nought, so a centre that keys in
// wrong counts for some candidates and not others would rank the un-keyed ones
// ahead without ever being told.
func tieDataProblems(config TestConfig, sitters []Candidate) []string {
	problems := []string{}
	if len(sitters) == 0 {
		return problems
	}
	for _, t := range config.TieBreakers {
		missing := []string{}
		for _, c := range sitters {
			switch t.Key {
			case TieFewerWrong:
				if c.Wrong() == 0 {
					missing = append(missing, c.RollNo)
				}
			case TieEarlierSubmitted:
				if c.HandedInMin == 0 {
					missing = append(missing, c.RollNo)
				}
			case TieOlderCandidate, TieYoungerCandidate:
				if c.BornOn.Zero() {
					missing = append(missing, c.RollNo)
				}
			}
		}
		if len(missing) > 0 {
			noun := map[TieKey]string{
				TieFewerWrong:       "no wrong-answer count",
				TieEarlierSubmitted: "no hand-in time",
				TieOlderCandidate:   "no date of birth",
				TieYoungerCandidate: "no date of birth",
			}[t.Key]
			if noun == "" {
				continue
			}
			problems = append(problems, fmt.Sprintf(
				"The tie rule uses %q but %d of %d marked candidates have %s recorded (%s). That step cannot separate them, so the next step decides — record the missing figures before publishing, or take the step out of the tie rule.",
				t.Describe(), len(missing), len(sitters), noun, rollList(missing)))
		}
	}
	return problems
}

// rollList prints up to six roll numbers and then a count, so a problem line
// stays readable with three hundred candidates.
func rollList(rolls []string) string {
	sorted := append([]string(nil), rolls...)
	sort.Strings(sorted)
	if len(sorted) <= 6 {
		return strings.Join(sorted, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(sorted[:6], ", "), len(sorted)-6)
}
