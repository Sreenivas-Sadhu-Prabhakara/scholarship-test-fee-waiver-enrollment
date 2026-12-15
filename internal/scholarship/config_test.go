package scholarship

import (
	"strings"
	"testing"
)

// The band set is the thing that decides a child's fee, so every malformed
// shape is refused at configuration time with a reason the operator can act
// on. None of these is a warning and none of them is silently repaired.
func TestValidateBandsRefusesEveryBrokenShape(t *testing.T) {
	cases := []struct {
		name        string
		bands       []Band
		wantErr     bool
		mustMention string
	}{
		{
			name:  "a clean contiguous set",
			bands: []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 7500}, {Label: "B", FromRank: 11, ToRank: 50, WaiverBP: 2500}},
		},
		{
			name:  "one band covering everything",
			bands: []Band{{Label: "Only", FromRank: 1, ToRank: 1000, WaiverBP: 0}},
		},
		{
			name:        "no bands at all",
			bands:       []Band{},
			wantErr:     true,
			mustMention: "no rank bands",
		},
		{
			name:        "overlapping bands",
			bands:       []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 7500}, {Label: "B", FromRank: 10, ToRank: 25, WaiverBP: 5000}},
			wantErr:     true,
			mustMention: "overlap at rank 10",
		},
		{
			name:        "a band entirely inside another",
			bands:       []Band{{Label: "A", FromRank: 1, ToRank: 50, WaiverBP: 7500}, {Label: "B", FromRank: 10, ToRank: 20, WaiverBP: 5000}},
			wantErr:     true,
			mustMention: "overlap",
		},
		{
			name:        "a gap of one rank between bands",
			bands:       []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 7500}, {Label: "B", FromRank: 12, ToRank: 25, WaiverBP: 5000}},
			wantErr:     true,
			mustMention: "rank 11 fall between",
		},
		{
			name:        "a gap of several ranks between bands",
			bands:       []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 7500}, {Label: "B", FromRank: 20, ToRank: 25, WaiverBP: 5000}},
			wantErr:     true,
			mustMention: "ranks 11–19 fall between",
		},
		{
			name:        "bands that do not start at rank 1",
			bands:       []Band{{Label: "A", FromRank: 5, ToRank: 10, WaiverBP: 7500}},
			wantErr:     true,
			mustMention: "have to start at rank 1",
		},
		{
			name:        "a band covering rank 0",
			bands:       []Band{{Label: "A", FromRank: 0, ToRank: 10, WaiverBP: 7500}},
			wantErr:     true,
			mustMention: "ranks start at 1",
		},
		{
			name:        "a band covering a negative rank",
			bands:       []Band{{Label: "A", FromRank: -3, ToRank: 10, WaiverBP: 7500}},
			wantErr:     true,
			mustMention: "ranks start at 1",
		},
		{
			name:        "a band that ends before it starts",
			bands:       []Band{{Label: "A", FromRank: 1, ToRank: 1, WaiverBP: 100}, {Label: "B", FromRank: 10, ToRank: 2, WaiverBP: 100}},
			wantErr:     true,
			mustMention: "ends before it starts",
		},
		{
			name:        "a waiver over 100 per cent",
			bands:       []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 12000}},
			wantErr:     true,
			mustMention: "cannot be more than 100%",
		},
		{
			name:  "a waiver of exactly 100 per cent is fine",
			bands: []Band{{Label: "Full", FromRank: 1, ToRank: 3, WaiverBP: 10000}, {Label: "None", FromRank: 4, ToRank: 100, WaiverBP: 0}},
		},
		{
			name:        "a negative waiver",
			bands:       []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: -500}},
			wantErr:     true,
			mustMention: "cannot be negative",
		},
		{
			name:        "two bands under one label",
			bands:       []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 7500}, {Label: "a", FromRank: 11, ToRank: 25, WaiverBP: 5000}},
			wantErr:     true,
			mustMention: "two bands labelled",
		},
		{
			name:        "a band with no label",
			bands:       []Band{{Label: "  ", FromRank: 1, ToRank: 10, WaiverBP: 7500}},
			wantErr:     true,
			mustMention: "needs a label",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateBands(c.bands)
			if c.wantErr && err == nil {
				t.Fatalf("this band set should have been refused")
			}
			if !c.wantErr && err != nil {
				t.Fatalf("this band set should have been accepted: %v", err)
			}
			if err != nil && c.mustMention != "" && !strings.Contains(err.Error(), c.mustMention) {
				t.Fatalf("the reason should mention %q, got: %v", c.mustMention, err)
			}
		})
	}
}

// Bands are validated in rank order whatever order they were typed in, so a
// centre that adds the top band last still gets the overlap it created.
func TestValidateBandsIgnoresTheOrderTheyWereTypedIn(t *testing.T) {
	jumbled := []Band{
		{Label: "C", FromRank: 26, ToRank: 50, WaiverBP: 2500},
		{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 7500},
		{Label: "B", FromRank: 11, ToRank: 25, WaiverBP: 5000},
	}
	if err := ValidateBands(jumbled); err != nil {
		t.Fatalf("a valid set typed out of order should be accepted: %v", err)
	}
	jumbled[1].ToRank = 12
	if err := ValidateBands(jumbled); err == nil {
		t.Fatalf("an overlap created out of order should still be refused")
	}
}

func TestBandForReportsNoMatchRatherThanADefault(t *testing.T) {
	config := TestConfig{Bands: []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 7500}}}
	if band, ok := config.BandFor(7); !ok || band.Label != "A" {
		t.Fatalf("rank 7 should be in band A, got %v %v", band, ok)
	}
	if _, ok := config.BandFor(11); ok {
		t.Fatalf("rank 11 is past the last band and must report no match, not a zero band")
	}
	if _, ok := config.BandFor(0); ok {
		t.Fatalf("rank 0 does not exist and must not match a band")
	}
}

func TestConfigValidate(t *testing.T) {
	base := func() TestConfig {
		return TestConfig{
			Name:        "Scholarship test",
			Sections:    []Section{{Name: "Maths", MaxMarks: 100}, {Name: "Science", MaxMarks: 50}},
			FeePaise:    3850000,
			Bands:       []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 7500}, {Label: "B", FromRank: 11, ToRank: 100, WaiverBP: 0}},
			TieBreakers: []TieBreaker{{Key: TieSectionScore, Section: "Maths"}},
			ResidualTie: ShareBestRank,
			Version:     1,
		}
	}
	if err := base().Validate(); err != nil {
		t.Fatalf("the base configuration should be valid: %v", err)
	}

	cases := []struct {
		name        string
		mutate      func(*TestConfig)
		mustMention string
	}{
		{"no name", func(c *TestConfig) { c.Name = " " }, "needs a name"},
		{"no sections", func(c *TestConfig) { c.Sections = nil }, "at least one section"},
		{"a section worth no marks", func(c *TestConfig) { c.Sections[0].MaxMarks = 0 }, "at least one mark"},
		{"two sections with one name", func(c *TestConfig) { c.Sections[1].Name = "maths" }, "two sections called"},
		{"no fee", func(c *TestConfig) { c.FeePaise = 0 }, "more than nought"},
		{"a negative fee", func(c *TestConfig) { c.FeePaise = -100 }, "more than nought"},
		{"an absurd fee", func(c *TestConfig) { c.FeePaise = MaxFeePaise + 1 }, "check the amount"},
		{"a tie-breaker on a section that is not on the paper", func(c *TestConfig) {
			c.TieBreakers[0].Section = "Reasoning"
		}, "not a section of this paper"},
		{"a tie-breaker this tool does not implement", func(c *TestConfig) {
			c.TieBreakers[0] = TieBreaker{Key: "coin-toss"}
		}, "does not implement"},
		{"the same tie-breaker twice", func(c *TestConfig) {
			c.TieBreakers = append(c.TieBreakers, TieBreaker{Key: TieSectionScore, Section: "Maths"})
		}, "appears twice"},
		{"both older and younger wins", func(c *TestConfig) {
			c.TieBreakers = []TieBreaker{{Key: TieOlderCandidate}, {Key: TieYoungerCandidate}}
		}, "cannot say both"},
		{"no rule for an unbroken tie", func(c *TestConfig) { c.ResidualTie = "" }, "still level"},
		{"a residual rule this tool does not implement", func(c *TestConfig) { c.ResidualTie = "alphabetical" }, "not a rule"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := base()
			c.mutate(&config)
			err := config.Validate()
			if err == nil {
				t.Fatalf("this configuration should have been refused")
			}
			if !strings.Contains(err.Error(), c.mustMention) {
				t.Fatalf("the reason should mention %q, got: %v", c.mustMention, err)
			}
		})
	}
}

// The digest exists so that a centre can tell two rulebooks apart. It has to
// be stable against things that cannot change a fee (the band order as typed)
// and sensitive to everything that can.
func TestDigestTracksTheRulesThatDecideAFee(t *testing.T) {
	config := TestConfig{
		Sections:    []Section{{Name: "Maths", MaxMarks: 100}},
		FeePaise:    3850000,
		Bands:       []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 7500}, {Label: "B", FromRank: 11, ToRank: 100, WaiverBP: 0}},
		TieBreakers: []TieBreaker{{Key: TieSectionScore, Section: "Maths"}},
		ResidualTie: ShareBestRank,
	}
	original := config.Digest()

	reordered := config
	reordered.Bands = []Band{config.Bands[1], config.Bands[0]}
	if reordered.Digest() != original {
		t.Errorf("typing the bands in another order does not change any fee, so it must not change the digest")
	}

	renamed := config
	renamed.Name = "A different name for the same test"
	if renamed.Digest() != original {
		t.Errorf("the test's name decides no fee, so it must not change the digest")
	}

	for _, change := range []struct {
		name   string
		mutate func(*TestConfig)
	}{
		{"the fee", func(c *TestConfig) { c.FeePaise = 4000000 }},
		{"a waiver", func(c *TestConfig) {
			c.Bands = []Band{{Label: "A", FromRank: 1, ToRank: 10, WaiverBP: 5000}, {Label: "B", FromRank: 11, ToRank: 100}}
		}},
		{"a band boundary", func(c *TestConfig) {
			c.Bands = []Band{{Label: "A", FromRank: 1, ToRank: 11, WaiverBP: 7500}, {Label: "B", FromRank: 12, ToRank: 100}}
		}},
		{"the tie rule", func(c *TestConfig) { c.ResidualTie = ShareWorstRank }},
		{"a tie-breaker", func(c *TestConfig) { c.TieBreakers = []TieBreaker{{Key: TieFewerWrong}} }},
		{"a section's marks", func(c *TestConfig) { c.Sections = []Section{{Name: "Maths", MaxMarks: 120}} }},
	} {
		changed := config
		changed.Bands = append([]Band(nil), config.Bands...)
		changed.TieBreakers = append([]TieBreaker(nil), config.TieBreakers...)
		changed.Sections = append([]Section(nil), config.Sections...)
		change.mutate(&changed)
		if changed.Digest() == original {
			t.Errorf("changing %s changes what a candidate is offered, so it must change the digest", change.name)
		}
	}
}

func TestTieRuleTextIsReadable(t *testing.T) {
	config := TestConfig{
		Sections:    []Section{{Name: "Mathematics", MaxMarks: 100}},
		TieBreakers: []TieBreaker{{Key: TieSectionScore, Section: "Mathematics"}, {Key: TieFewerWrong}},
		ResidualTie: ShareBestRank,
	}
	text := config.TieRuleText()
	for _, want := range []string{"higher mark in Mathematics", "fewer wrong answers", "highest rank the group could take", "higher band"} {
		if !strings.Contains(text, want) {
			t.Errorf("the published tie rule should mention %q; it reads: %s", want, text)
		}
	}

	none := TestConfig{ResidualTie: ShareWorstRank}
	if !strings.Contains(none.TieRuleText(), "No tie-breaker is configured") {
		t.Errorf("a test with no tie-breaker must say so plainly: %s", none.TieRuleText())
	}
	if !strings.Contains(none.TieRuleText(), "lower band") {
		t.Errorf("share-worst-rank must say which way a boundary tie falls: %s", none.TieRuleText())
	}
}
