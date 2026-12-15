package scholarship

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// TestConfig is the whole of a scholarship test's rulebook: the paper, the fee
// the waiver comes off, the rank bands that decide the waiver, and the tie
// rule that decides what happens when two candidates finish level.
//
// It is versioned because the fees already agreed with families were agreed
// under a particular version of it. Nothing in this package ever recomputes an
// agreed fee from the current configuration — see Award and the ledger. The
// version and the digest exist so that a centre can see, years later, that an
// enrolment was priced under rules that have since been changed, and what they
// were at the time.
type TestConfig struct {
	Name        string       `json:"name"`
	HeldOn      Date         `json:"heldOn"`
	Course      string       `json:"course"`
	Sections    []Section    `json:"sections"`
	FeePaise    int64        `json:"fullFeePaise"`
	FeeNote     string       `json:"feeNote"`
	Bands       []Band       `json:"bands"`
	TieBreakers []TieBreaker `json:"tieBreakers"`
	ResidualTie ResidualTie  `json:"residualTie"`
	Version     int          `json:"version"`
}

// Section is one part of the paper. Sections exist for two reasons: a centre
// marks and reports them separately, and the commonest real tie rule in
// test-prep admissions is "the higher mark in the Mathematics section wins".
type Section struct {
	Name     string `json:"name"`
	MaxMarks int    `json:"maxMarks"`
}

// Band is one rank slab and the waiver it carries. Ranks are inclusive at both
// ends and bands must be contiguous from rank 1 — see ValidateBands for every
// shape that is refused and why.
type Band struct {
	Label    string `json:"label"`
	FromRank int    `json:"fromRank"`
	ToRank   int    `json:"toRank"`
	WaiverBP int    `json:"waiverBasisPoints"`
}

// Covers reports whether a rank falls in this band.
func (b Band) Covers(rank int) bool { return rank >= b.FromRank && rank <= b.ToRank }

// RankRange is the human form, "ranks 1–10" or "rank 1".
func (b Band) RankRange() string {
	if b.FromRank == b.ToRank {
		return fmt.Sprintf("rank %d", b.FromRank)
	}
	return fmt.Sprintf("ranks %d–%d", b.FromRank, b.ToRank)
}

// TieBreaker is one configured, documented step for splitting candidates who
// finished on the same total. The list is applied in order; the first step
// that separates two candidates decides between them, and that step is named
// in the explanation shown to the family.
type TieBreaker struct {
	Key     TieKey `json:"key"`
	Section string `json:"section,omitempty"`
}

// TieKey names the kinds of tie-breaker this tool implements. There are
// deliberately few: each one has to be something a centre can print on a
// notice board before the test and a parent can check afterwards.
type TieKey string

const (
	// TieSectionScore: the higher mark in a named section wins.
	TieSectionScore TieKey = "section-score"
	// TieFewerWrong: the candidate with fewer wrong answers wins.
	TieFewerWrong TieKey = "fewer-wrong"
	// TieEarlierSubmitted: the paper handed in earlier wins.
	TieEarlierSubmitted TieKey = "earlier-submitted"
	// TieOlderCandidate: the older candidate wins, by date of birth.
	TieOlderCandidate TieKey = "older-candidate"
	// TieYoungerCandidate: the younger candidate wins, by date of birth.
	TieYoungerCandidate TieKey = "younger-candidate"
)

// Describe is the tie-breaker in the words that go on the notice board.
func (t TieBreaker) Describe() string {
	switch t.Key {
	case TieSectionScore:
		return fmt.Sprintf("higher mark in %s", t.Section)
	case TieFewerWrong:
		return "fewer wrong answers"
	case TieEarlierSubmitted:
		return "paper handed in earlier"
	case TieOlderCandidate:
		return "older candidate"
	case TieYoungerCandidate:
		return "younger candidate"
	default:
		return string(t.Key)
	}
}

// ResidualTie is what happens to candidates who are still exactly level after
// every configured tie-breaker. There is no third option and in particular
// there is no "whatever the sort produced": two candidates this tool cannot
// separate get the same rank, so they get the same band and the same fee.
type ResidualTie string

const (
	// ShareBestRank gives every candidate in an unbroken tie the best rank the
	// group could take — 1, 2, 2, 4. On a band boundary this puts all of them
	// in the better band.
	ShareBestRank ResidualTie = "share-best-rank"
	// ShareWorstRank gives them the worst rank the group could take —
	// 1, 3, 3, 4. On a band boundary this puts all of them in the lower band.
	ShareWorstRank ResidualTie = "share-worst-rank"
)

// Describe is the residual rule in the words that go on the notice board.
func (r ResidualTie) Describe() string {
	switch r {
	case ShareWorstRank:
		return "candidates still level share the lowest rank the group could take, so a tie across a band boundary puts all of them in the lower band"
	default:
		return "candidates still level share the highest rank the group could take, so a tie across a band boundary puts all of them in the higher band"
	}
}

// TieRuleText is the whole tie rule as one paragraph, shown in the interface
// and printed on a candidate's explanation. A tie rule nobody can read is not
// a rule, it is a tiebreak nobody agreed to.
func (c TestConfig) TieRuleText() string {
	var b strings.Builder
	b.WriteString("Candidates are ranked on total marks, highest first. ")
	if len(c.TieBreakers) == 0 {
		b.WriteString("No tie-breaker is configured, so candidates on the same total are not separated at all: ")
	} else {
		steps := make([]string, 0, len(c.TieBreakers))
		for _, t := range c.TieBreakers {
			steps = append(steps, t.Describe())
		}
		b.WriteString("Candidates on the same total are separated, in this order, by: ")
		b.WriteString(strings.Join(steps, "; then "))
		b.WriteString(". If that leaves them exactly level, ")
	}
	b.WriteString(c.ResidualTie.Describe())
	b.WriteString(".")
	return b.String()
}

// MaxMarks is the paper's total, the sum of its sections.
func (c TestConfig) MaxMarks() int {
	total := 0
	for _, s := range c.Sections {
		total += s.MaxMarks
	}
	return total
}

// Section finds a section by name, case-insensitively.
func (c TestConfig) Section(name string) (Section, bool) {
	for _, s := range c.Sections {
		if strings.EqualFold(strings.TrimSpace(s.Name), strings.TrimSpace(name)) {
			return s, true
		}
	}
	return Section{}, false
}

// HighestBandedRank is the last rank any configured band covers. A candidate
// ranked past it matches no band, which is reported as a problem rather than
// quietly treated as a nought-per-cent waiver.
func (c TestConfig) HighestBandedRank() int {
	highest := 0
	for _, b := range c.Bands {
		if b.ToRank > highest {
			highest = b.ToRank
		}
	}
	return highest
}

// BandFor finds the band a rank falls in.
//
// The second return value is the whole point of this function. There is no
// zero-waiver default band and there never will be: a rank that falls outside
// every configured band has had no decision made about it, and reporting that
// as "no waiver" would present the tool's silence as the centre's decision.
// Callers must check it. Enroll refuses to lock a fee without a match.
func (c TestConfig) BandFor(rank int) (Band, bool) {
	for _, b := range c.Bands {
		if b.Covers(rank) {
			return b, true
		}
	}
	return Band{}, false
}

// Digest is a fingerprint of the rules that decide a fee: the sections, the
// fee, the bands and the tie rule. Two configurations with the same digest
// decide every fee identically.
//
// It is a fingerprint and nothing more. It is not a seal, it proves nothing
// about whether the data file has been edited, and this tool does not claim
// that it does. Its job is to let a centre tell at a glance that an enrolment
// from last March was priced under different rules from today's.
func (c TestConfig) Digest() string {
	var b strings.Builder
	fmt.Fprintf(&b, "fee=%d\n", c.FeePaise)
	for _, s := range c.Sections {
		fmt.Fprintf(&b, "section=%s/%d\n", strings.TrimSpace(s.Name), s.MaxMarks)
	}
	bands := append([]Band(nil), c.Bands...)
	sort.Slice(bands, func(i, j int) bool { return bands[i].FromRank < bands[j].FromRank })
	for _, band := range bands {
		fmt.Fprintf(&b, "band=%s/%d-%d/%d\n", strings.TrimSpace(band.Label), band.FromRank, band.ToRank, band.WaiverBP)
	}
	for _, t := range c.TieBreakers {
		fmt.Fprintf(&b, "tie=%s/%s\n", t.Key, strings.TrimSpace(t.Section))
	}
	fmt.Fprintf(&b, "residual=%s\n", c.ResidualTie)
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])[:16]
}

// Validate refuses a configuration rather than letting it reach a child's fee.
//
// Everything here is checked when the configuration is saved, not when a
// waiver is computed, because the only safe moment to find out that two bands
// overlap is before anybody has been told what they owe.
func (c TestConfig) Validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("the test needs a name")
	}
	if len(c.Sections) == 0 {
		return fmt.Errorf("the paper needs at least one section, with its maximum marks")
	}
	seenSection := map[string]bool{}
	for _, s := range c.Sections {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			return fmt.Errorf("every section needs a name")
		}
		key := strings.ToLower(name)
		if seenSection[key] {
			return fmt.Errorf("there are two sections called %q: section names have to be distinct, because marks are keyed in against them", name)
		}
		seenSection[key] = true
		if s.MaxMarks <= 0 {
			return fmt.Errorf("section %q has a maximum of %d marks: a section has to be worth at least one mark", name, s.MaxMarks)
		}
		if s.MaxMarks > 100000 {
			return fmt.Errorf("section %q is worth %d marks, which is past anything this tool will accept as a paper", name, s.MaxMarks)
		}
	}
	if c.FeePaise <= 0 {
		return fmt.Errorf("the full course fee has to be more than nought: the waiver is a percentage of it, and a percentage of nothing tells a family nothing")
	}
	if c.FeePaise > MaxFeePaise {
		return fmt.Errorf("a full course fee of ₹%s is past anything this tool will hold — check the amount", FormatPaise(c.FeePaise))
	}
	if err := ValidateBands(c.Bands); err != nil {
		return err
	}
	for i, t := range c.TieBreakers {
		switch t.Key {
		case TieSectionScore:
			if _, ok := c.Section(t.Section); !ok {
				return fmt.Errorf("tie-breaker %d uses the section %q, which is not a section of this paper", i+1, t.Section)
			}
		case TieFewerWrong, TieEarlierSubmitted, TieOlderCandidate, TieYoungerCandidate:
			// nothing further to check
		default:
			return fmt.Errorf("tie-breaker %d is %q, which this tool does not implement", i+1, t.Key)
		}
		for j := 0; j < i; j++ {
			if c.TieBreakers[j].Key == t.Key && strings.EqualFold(c.TieBreakers[j].Section, t.Section) {
				return fmt.Errorf("tie-breaker %q appears twice: the second one could never change anything", t.Describe())
			}
		}
	}
	if c.TieBreakersContain(TieOlderCandidate) && c.TieBreakersContain(TieYoungerCandidate) {
		return fmt.Errorf("the tie rule cannot say both older candidate and younger candidate wins")
	}
	switch c.ResidualTie {
	case ShareBestRank, ShareWorstRank:
	case "":
		return fmt.Errorf("the tie rule has to say what happens to candidates who are still level after every tie-breaker: %q or %q", ShareBestRank, ShareWorstRank)
	default:
		return fmt.Errorf("%q is not a rule for candidates who are still level: use %q or %q", c.ResidualTie, ShareBestRank, ShareWorstRank)
	}
	return nil
}

// TieBreakersContain reports whether a key is in the configured list.
func (c TestConfig) TieBreakersContain(key TieKey) bool {
	for _, t := range c.TieBreakers {
		if t.Key == key {
			return true
		}
	}
	return false
}

// ValidateBands checks a set of rank bands on its own, so the interface can
// show the reason a band set is refused while it is still being typed.
//
// The rules, and why each one is a refusal rather than a warning:
//
//   - at least one band, or no candidate has a waiver decided at all;
//   - a band starts at rank 1 or later — there is no rank 0 and no rank -5,
//     and a band that claims to cover them is a typo that would silently widen
//     somebody's slab;
//   - a band ends at or after it starts;
//   - a waiver between nought and a full 100 per cent — over 100 per cent is a
//     centre paying the student, which is not what anybody meant to type;
//   - no two bands overlap, because a rank in two bands has two different fees
//     and which one a family is told would depend on the order of a slice;
//   - the bands run contiguously from rank 1, because a gap is a set of ranks
//     with no decision, and the gap is invisible until the day a child lands
//     in it.
func ValidateBands(bands []Band) error {
	if len(bands) == 0 {
		return fmt.Errorf("there are no rank bands: without at least one, no candidate's waiver can be decided")
	}
	seenLabel := map[string]bool{}
	for _, b := range bands {
		label := strings.TrimSpace(b.Label)
		if label == "" {
			return fmt.Errorf("every band needs a label — it is what a family is told they qualified for")
		}
		key := strings.ToLower(label)
		if seenLabel[key] {
			return fmt.Errorf("there are two bands labelled %q: two different waivers under one name is the kind of thing nobody notices until a parent compares notes", label)
		}
		seenLabel[key] = true
		if b.FromRank < 1 {
			return fmt.Errorf("band %q starts at rank %d: ranks start at 1, so there is no rank %d for a band to cover", label, b.FromRank, b.FromRank)
		}
		if b.ToRank < b.FromRank {
			return fmt.Errorf("band %q covers ranks %d to %d, which ends before it starts", label, b.FromRank, b.ToRank)
		}
		if b.WaiverBP < 0 {
			return fmt.Errorf("band %q has a waiver of %s: a waiver cannot be negative", label, FormatBasisPoints(b.WaiverBP))
		}
		if b.WaiverBP > 10000 {
			return fmt.Errorf("band %q has a waiver of %s: a waiver cannot be more than 100%% of the fee", label, FormatBasisPoints(b.WaiverBP))
		}
	}

	ordered := append([]Band(nil), bands...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].FromRank != ordered[j].FromRank {
			return ordered[i].FromRank < ordered[j].FromRank
		}
		return ordered[i].ToRank < ordered[j].ToRank
	})
	if ordered[0].FromRank != 1 {
		return fmt.Errorf("the bands start at rank %d, so ranks 1 to %d fall in no band: rank bands have to start at rank 1",
			ordered[0].FromRank, ordered[0].FromRank-1)
	}
	for i := 1; i < len(ordered); i++ {
		previous, current := ordered[i-1], ordered[i]
		if current.FromRank <= previous.ToRank {
			return fmt.Errorf("bands %q (%s) and %q (%s) overlap at rank %d: a rank in two bands has two different fees",
				strings.TrimSpace(previous.Label), previous.RankRange(),
				strings.TrimSpace(current.Label), current.RankRange(), current.FromRank)
		}
		if current.FromRank > previous.ToRank+1 {
			gap := fmt.Sprintf("rank %d", previous.ToRank+1)
			if current.FromRank-1 > previous.ToRank+1 {
				gap = fmt.Sprintf("ranks %d–%d", previous.ToRank+1, current.FromRank-1)
			}
			return fmt.Errorf("%s fall between band %q (%s) and band %q (%s): rank bands have to be contiguous, with no gap",
				gap, strings.TrimSpace(previous.Label), previous.RankRange(),
				strings.TrimSpace(current.Label), current.RankRange())
		}
	}
	return nil
}

// Normalise tidies a configuration read from the data file or a form: trimmed
// names, bands in rank order, and a residual tie rule that is one of the two
// this tool implements. It does not fix anything Validate would refuse — a
// broken band set stays broken and visible.
func (c *TestConfig) Normalise() {
	c.Name = strings.TrimSpace(c.Name)
	c.Course = strings.TrimSpace(c.Course)
	c.FeeNote = strings.TrimSpace(c.FeeNote)
	for i := range c.Sections {
		c.Sections[i].Name = strings.TrimSpace(c.Sections[i].Name)
	}
	for i := range c.Bands {
		c.Bands[i].Label = strings.TrimSpace(c.Bands[i].Label)
	}
	sort.Slice(c.Bands, func(i, j int) bool {
		if c.Bands[i].FromRank != c.Bands[j].FromRank {
			return c.Bands[i].FromRank < c.Bands[j].FromRank
		}
		return c.Bands[i].ToRank < c.Bands[j].ToRank
	})
	for i := range c.TieBreakers {
		c.TieBreakers[i].Section = strings.TrimSpace(c.TieBreakers[i].Section)
	}
	if c.ResidualTie != ShareBestRank && c.ResidualTie != ShareWorstRank {
		c.ResidualTie = ShareBestRank
	}
	if c.Sections == nil {
		c.Sections = []Section{}
	}
	if c.Bands == nil {
		c.Bands = []Band{}
	}
	if c.TieBreakers == nil {
		c.TieBreakers = []TieBreaker{}
	}
}

// DefaultConfig is a starting shape, not a recommendation. The marks, the fee
// and the band percentages are placeholders a centre replaces with its own —
// there is no national scholarship-test slab table and this tool invents none.
func DefaultConfig() TestConfig {
	return TestConfig{
		Name:     "Scholarship cum admission test",
		Course:   "",
		Sections: []Section{{Name: "Mathematics", MaxMarks: 100}, {Name: "Science", MaxMarks: 100}},
		FeePaise: 0,
		Bands: []Band{
			{Label: "Band A", FromRank: 1, ToRank: 10, WaiverBP: 7500},
			{Label: "Band B", FromRank: 11, ToRank: 25, WaiverBP: 5000},
			{Label: "Band C", FromRank: 26, ToRank: 50, WaiverBP: 2500},
			{Label: "Band D", FromRank: 51, ToRank: 500, WaiverBP: 0},
		},
		TieBreakers: []TieBreaker{{Key: TieSectionScore, Section: "Mathematics"}},
		ResidualTie: ShareBestRank,
		Version:     1,
	}
}
