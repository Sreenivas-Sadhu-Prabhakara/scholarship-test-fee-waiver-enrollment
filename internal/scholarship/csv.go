package scholarship

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
)

// Exports are deliberately plain CSV with fixed, anonymous file names.
//
// The merit list goes out as roll numbers by default. Names are an explicit
// choice the operator makes each time, because the ordinary fate of an
// exported merit list is a WhatsApp group, and a list of children's names
// against their marks and their family's fee is not a thing to make easy to
// forward by accident.

// MeritHeader is the column order of the merit list export.
func MeritHeader(withNames bool) []string {
	header := []string{"roll_no"}
	if withNames {
		header = append(header, "name", "guardian", "grade")
	}
	return append(header,
		"rank", "shared_rank", "score", "max_marks", "band", "band_ranks",
		"waiver_percent", "full_fee_rupees", "waiver_rupees", "payable_rupees",
		"decision", "tie_note")
}

// WriteMeritCSV writes the merit list with each candidate's waiver decision.
//
// A candidate whose rank matched no band is written with the word
// "NO BAND MATCHES" in the decision column and empty money columns — never a
// nought that could be read as a decision to give no waiver.
func WriteMeritCSV(w io.Writer, r *Register, withNames bool) error {
	out := csv.NewWriter(w)
	if err := out.Write(MeritHeader(withNames)); err != nil {
		return err
	}
	byID := map[string]Candidate{}
	for _, c := range r.Candidates {
		byID[c.ID] = c
	}
	for _, award := range r.Awards() {
		row := []string{award.RollNo}
		if withNames {
			candidate := byID[award.CandidateID]
			row = append(row, candidate.Name, candidate.Guardian, candidate.Grade)
		}
		row = append(row,
			strconv.Itoa(award.Rank),
			yesNo(award.SharedRank),
			strconv.Itoa(award.Score),
			strconv.Itoa(award.MaxMarks),
		)
		if award.Fee == nil {
			row = append(row, "", "", "", "", "", "", "NO BAND MATCHES — no waiver decided", award.TieNote)
		} else {
			row = append(row,
				award.Fee.BandLabel,
				fmt.Sprintf("%d-%d", award.Fee.BandFromRank, award.Fee.BandToRank),
				award.Fee.WaiverPercent,
				FormatPaise(award.Fee.FullFeePaise),
				FormatPaise(award.Fee.WaiverPaise),
				FormatPaise(award.Fee.PayablePaise),
				"decided",
				award.TieNote,
			)
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	// Candidates kept off the merit list are written too, so that a sheet of
	// 120 rows for 124 candidates is never a silent four.
	list := r.RankList()
	for _, roll := range list.Absent {
		if err := out.Write(absentRow(roll, withNames, "ABSENT — did not sit the paper")); err != nil {
			return err
		}
	}
	for _, note := range list.Incomplete {
		if err := out.Write(absentRow(note, withNames, "NOT RANKED — paper not fully marked")); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func absentRow(roll string, withNames bool, decision string) []string {
	row := []string{roll}
	if withNames {
		row = append(row, "", "", "")
	}
	return append(row, "", "", "", "", "", "", "", "", "", "", decision, "")
}

// WriteLedgerCSV writes the enrolment and fee ledger, one line per entry, in
// the order the entries were appended — including superseded ones, marked as
// such, because the whole point of an append-only register is that the
// correction and the thing it corrected are both still there.
func WriteLedgerCSV(w io.Writer, r *Register) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"seq", "kind", "recorded_at_utc", "event_on", "enrollment_id", "roll_no",
		"amount_rupees", "supersedes", "superseded_by", "reason", "recorded_by", "detail",
	}); err != nil {
		return err
	}
	supersededBy := map[int]int{}
	for _, e := range r.Entries {
		if e.Supersedes != 0 {
			supersededBy[e.Supersedes] = e.Seq
		}
	}
	for _, e := range r.Entries {
		amount := ""
		roll := ""
		switch {
		case e.Enrollment != nil:
			roll = e.Enrollment.RollNo
			if e.Enrollment.Award.Fee != nil {
				amount = FormatPaise(e.Enrollment.Award.Fee.PayablePaise)
			}
		case e.Payment != nil:
			amount = FormatPaise(e.Payment.AmountPaise)
		}
		supersededByText := ""
		if seq := supersededBy[e.Seq]; seq != 0 {
			supersededByText = strconv.Itoa(seq)
		}
		supersedesText := ""
		if e.Supersedes != 0 {
			supersedesText = strconv.Itoa(e.Supersedes)
		}
		if err := out.Write([]string{
			strconv.Itoa(e.Seq),
			string(e.Kind),
			e.RecordedAt.Format("2006-01-02T15:04:05Z"),
			e.EventOn.String(),
			e.EnrollmentFor(),
			roll,
			amount,
			supersedesText,
			supersededByText,
			e.Reason,
			e.By,
			e.Describe(),
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
