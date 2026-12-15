package scholarship

import (
	"fmt"
	"strings"
)

// Candidate is one child who sat the scholarship test.
//
// Everything in this struct is personal data about a minor: a name, a
// guardian's phone number, a date of birth, a mark. It lives in one file on
// one machine and goes nowhere else. The roll number — not the name — is the
// identifier used in every list, export and explanation this tool produces, so
// that a results sheet left on a desk is a sheet of numbers.
type Candidate struct {
	ID           string        `json:"id"`
	RollNo       string        `json:"rollNo"`
	Name         string        `json:"name"`
	Guardian     string        `json:"guardian"`
	Contact      string        `json:"contact"`
	Grade        string        `json:"grade"`
	BornOn       Date          `json:"bornOn"`
	Absent       bool          `json:"absent"`
	HandedInMin  int           `json:"handedInMinutes"`
	Marks        []SectionMark `json:"marks"`
	Note         string        `json:"note"`
	RegisteredOn Date          `json:"registeredOn"`
}

// SectionMark is what one candidate scored in one section, with the number of
// wrong answers kept separately because a tie rule can turn on it.
type SectionMark struct {
	Section string `json:"section"`
	Marks   int    `json:"marks"`
	Wrong   int    `json:"wrong"`
}

// Score is the candidate's total across the sections recorded.
//
// It is only meaningful for a candidate whose marks are complete. Callers rank
// from Rankable, which refuses to put a partially marked paper on the merit
// list at all, rather than ranking it on a total that is missing a section.
func (c Candidate) Score() int {
	total := 0
	for _, m := range c.Marks {
		total += m.Marks
	}
	return total
}

// Wrong is the candidate's total wrong answers across the sections recorded.
func (c Candidate) Wrong() int {
	total := 0
	for _, m := range c.Marks {
		total += m.Wrong
	}
	return total
}

// SectionScore returns the mark in one named section.
func (c Candidate) SectionScore(section string) (int, bool) {
	for _, m := range c.Marks {
		if strings.EqualFold(strings.TrimSpace(m.Section), strings.TrimSpace(section)) {
			return m.Marks, true
		}
	}
	return 0, false
}

// Display is how a candidate is referred to in anything that might be shown or
// printed: the roll number alone. Names are added only where the operator has
// explicitly asked for them.
func (c Candidate) Display() string { return c.RollNo }

// Status is one of three states, and the two that are not "marked" keep a
// candidate off the merit list entirely.
type Status string

const (
	// StatusMarked: every section of the paper has a mark recorded.
	StatusMarked Status = "marked"
	// StatusIncomplete: at least one section has no mark recorded yet. The
	// candidate is NOT ranked — a paper with the science section un-keyed
	// would rank below where it belongs and quietly cost the child a band.
	StatusIncomplete Status = "incomplete"
	// StatusAbsent: the candidate did not sit the paper.
	StatusAbsent Status = "absent"
)

// Status against a given paper. The configuration decides which sections have
// to be present, so adding a section to the paper correctly puts every
// already-marked candidate back into "incomplete" until it is keyed in.
func (c Candidate) Status(config TestConfig) Status {
	if c.Absent {
		return StatusAbsent
	}
	for _, s := range config.Sections {
		if _, ok := c.SectionScore(s.Name); !ok {
			return StatusIncomplete
		}
	}
	return StatusMarked
}

// MissingSections names the sections of the paper this candidate has no mark
// for, so the interface can say which one to go and find.
func (c Candidate) MissingSections(config TestConfig) []string {
	missing := []string{}
	for _, s := range config.Sections {
		if _, ok := c.SectionScore(s.Name); !ok {
			missing = append(missing, s.Name)
		}
	}
	return missing
}

// Validate checks one candidate against the paper. A mark for a section the
// paper does not have, or a mark above what the section is worth, is refused
// here rather than silently inflating a total.
func (c Candidate) Validate(config TestConfig) error {
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("the candidate needs a name — it stays on this machine, but the centre has to know whose paper this is")
	}
	if strings.TrimSpace(c.RollNo) == "" {
		return fmt.Errorf("the candidate needs a roll number")
	}
	if c.HandedInMin < 0 {
		return fmt.Errorf("%s: a paper cannot be handed in %d minutes after the start", c.RollNo, c.HandedInMin)
	}
	seen := map[string]bool{}
	for _, m := range c.Marks {
		name := strings.TrimSpace(m.Section)
		section, ok := config.Section(name)
		if !ok {
			return fmt.Errorf("%s has a mark for %q, which is not a section of this paper", c.RollNo, name)
		}
		key := strings.ToLower(name)
		if seen[key] {
			return fmt.Errorf("%s has two marks recorded for %q", c.RollNo, name)
		}
		seen[key] = true
		if m.Marks < 0 {
			return fmt.Errorf("%s has %d in %s: a mark cannot be negative. If the paper has negative marking, key in the net mark for the section, which cannot fall below nought", c.RollNo, m.Marks, name)
		}
		if m.Marks > section.MaxMarks {
			return fmt.Errorf("%s has %d in %s, which is worth %d marks", c.RollNo, m.Marks, name, section.MaxMarks)
		}
		if m.Wrong < 0 {
			return fmt.Errorf("%s has %d wrong answers in %s", c.RollNo, m.Wrong, name)
		}
	}
	if c.Absent && len(c.Marks) > 0 {
		return fmt.Errorf("%s is marked absent but has marks recorded: a candidate is one or the other", c.RollNo)
	}
	return nil
}

// Normalise trims the text fields and drops empty mark rows.
func (c *Candidate) Normalise() {
	c.Name = strings.TrimSpace(c.Name)
	c.Guardian = strings.TrimSpace(c.Guardian)
	c.Contact = strings.TrimSpace(c.Contact)
	c.Grade = strings.TrimSpace(c.Grade)
	c.Note = strings.TrimSpace(c.Note)
	c.RollNo = strings.TrimSpace(c.RollNo)
	c.ID = strings.TrimSpace(c.ID)
	kept := make([]SectionMark, 0, len(c.Marks))
	for _, m := range c.Marks {
		m.Section = strings.TrimSpace(m.Section)
		if m.Section == "" {
			continue
		}
		kept = append(kept, m)
	}
	c.Marks = kept
}
