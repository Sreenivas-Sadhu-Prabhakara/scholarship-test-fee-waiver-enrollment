package scholarship

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
)

func exportFixture(t *testing.T) *Register {
	t.Helper()
	r := New()
	config := paper()
	config.Bands = []Band{{Label: "Band A", FromRank: 1, ToRank: 2, WaiverBP: 7500}, {Label: "Band B", FromRank: 3, ToRank: 4, WaiverBP: 5000}}
	if err := r.SetTest(config); err != nil {
		t.Fatalf("configuring: %v", err)
	}
	for _, c := range []Candidate{
		{Name: "Asha Kumari", Guardian: "R Kumari", Grade: "IX", RollNo: "SCH-0001", Marks: []SectionMark{{Section: "Mathematics", Marks: 95}, {Section: "Science", Marks: 90}}},
		{Name: "Bilal Ahmed", Guardian: "S Ahmed", Grade: "IX", RollNo: "SCH-0002", Marks: []SectionMark{{Section: "Mathematics", Marks: 80}, {Section: "Science", Marks: 80}}},
		{Name: "Chandra Rao", Guardian: "V Rao", Grade: "IX", RollNo: "SCH-0003", Marks: []SectionMark{{Section: "Mathematics", Marks: 70}, {Section: "Science", Marks: 70}}},
		{Name: "Divya Nair", Guardian: "P Nair", Grade: "IX", RollNo: "SCH-0004", Marks: []SectionMark{{Section: "Mathematics", Marks: 60}, {Section: "Science", Marks: 60}}},
		{Name: "Eshan Patel", Guardian: "K Patel", Grade: "IX", RollNo: "SCH-0005", Marks: []SectionMark{{Section: "Mathematics", Marks: 10}, {Section: "Science", Marks: 10}}},
		{Name: "Farah Sheikh", Guardian: "N Sheikh", Grade: "IX", RollNo: "SCH-0006", Absent: true},
		{Name: "Gautam Das", Guardian: "B Das", Grade: "IX", RollNo: "SCH-0007", Marks: []SectionMark{{Section: "Mathematics", Marks: 88}}},
	} {
		if _, err := r.PutCandidate(c); err != nil {
			t.Fatalf("putting %s: %v", c.RollNo, err)
		}
	}
	return r
}

// A merit list is a list of roll numbers until somebody deliberately decides
// otherwise. The default export carries no names at all.
func TestMeritCSVLeavesNamesOutByDefault(t *testing.T) {
	r := exportFixture(t)

	var plain bytes.Buffer
	if err := WriteMeritCSV(&plain, r, false); err != nil {
		t.Fatalf("writing the merit list: %v", err)
	}
	text := plain.String()
	for _, name := range []string{"Asha", "Kumari", "Bilal", "Nair", "Sheikh"} {
		if strings.Contains(text, name) {
			t.Errorf("the default merit list must not carry %q", name)
		}
	}
	if !strings.Contains(text, "SCH-0001") {
		t.Errorf("the merit list should carry roll numbers")
	}
	if strings.Contains(text, "name,guardian") {
		t.Errorf("the default merit list should not even have the columns")
	}

	var named bytes.Buffer
	if err := WriteMeritCSV(&named, r, true); err != nil {
		t.Fatalf("writing the named merit list: %v", err)
	}
	if !strings.Contains(named.String(), "Asha Kumari") {
		t.Errorf("the explicit export should carry names")
	}
}

// Everybody who sat the test appears on the sheet, whatever happened to their
// paper. A sheet of five rows for seven candidates is a silent two.
func TestMeritCSVAccountsForEveryCandidate(t *testing.T) {
	r := exportFixture(t)
	var buf bytes.Buffer
	if err := WriteMeritCSV(&buf, r, false); err != nil {
		t.Fatalf("writing the merit list: %v", err)
	}
	rows, err := csv.NewReader(bytes.NewReader(buf.Bytes())).ReadAll()
	if err != nil {
		t.Fatalf("the export should be well-formed CSV: %v", err)
	}
	if len(rows) != 1+7 {
		t.Fatalf("a header and seven candidates expected, got %d rows", len(rows))
	}

	text := buf.String()
	// Rank 5 is past the last band, so there is no decision for that
	// candidate and the sheet says so instead of printing a nought.
	if !strings.Contains(text, "NO BAND MATCHES") {
		t.Errorf("a rank in no band must be marked on the sheet, got:\n%s", text)
	}
	if !strings.Contains(text, "ABSENT — did not sit the paper") {
		t.Errorf("the absent candidate must be on the sheet, marked absent")
	}
	if !strings.Contains(text, "NOT RANKED — paper not fully marked") {
		t.Errorf("the part-marked candidate must be on the sheet, marked not ranked")
	}

	// The unmatched candidate's money columns are empty, not nought.
	for _, row := range rows[1:] {
		if row[0] == "SCH-0005" {
			if row[len(row)-2] == "decided" {
				t.Errorf("SCH-0005 is past the last band and must not read as decided")
			}
			for _, cell := range row[8:11] {
				if cell != "" {
					t.Errorf("an undecided candidate's money columns must be blank, got %q", cell)
				}
			}
		}
	}
}

// The ledger export is the whole register, superseded entries included,
// because the correction and the thing it corrected are both the record.
func TestLedgerCSVKeepsSupersededEntries(t *testing.T) {
	r, target := registerWithSeven(t)
	entry, err := r.Enroll(EnrollRequest{CandidateID: target.ID, By: "front desk"})
	if err != nil {
		t.Fatalf("enrolling: %v", err)
	}
	id := entry.Enrollment.EnrollmentID
	wrong, err := r.RecordPayment(PaymentRequest{EnrollmentID: id, AmountPaise: 5000000, PaidOn: Today(), Method: "cash"})
	if err != nil {
		t.Fatalf("recording a payment: %v", err)
	}
	if _, err := r.RecordPayment(PaymentRequest{EnrollmentID: id, AmountPaise: 500000, PaidOn: Today(),
		Method: "cash", Supersedes: wrong.Seq, Reason: "keyed in as ₹50,000"}); err != nil {
		t.Fatalf("correcting the payment: %v", err)
	}

	var buf bytes.Buffer
	if err := WriteLedgerCSV(&buf, r); err != nil {
		t.Fatalf("writing the ledger: %v", err)
	}
	rows, err := csv.NewReader(bytes.NewReader(buf.Bytes())).ReadAll()
	if err != nil {
		t.Fatalf("the export should be well-formed CSV: %v", err)
	}
	if len(rows) != 1+3 {
		t.Fatalf("a header and three entries expected, got %d rows", len(rows))
	}
	text := buf.String()
	if !strings.Contains(text, "50,000.00") {
		t.Errorf("the superseded receipt should still be in the export")
	}
	if !strings.Contains(text, "keyed in as ₹50,000") {
		t.Errorf("the correction's reason should be in the export")
	}
}
