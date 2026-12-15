package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/scholarship-test-fee-waiver-enrollment/internal/scholarship"
)

func TestOpenStoreOnAMissingFileLeavesNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("opening: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("opening a register that does not exist should not create the file")
	}
	var count int
	store.Read(func(r *scholarship.Register) { count = len(r.Candidates) })
	if count != 0 {
		t.Fatalf("a fresh register has no candidates, got %d", count)
	}
}

// The data file holds children's names, dates of birth and marks. It is
// written owner-only, and a round trip must not lose a locked fee.
func TestStoreRoundTripKeepsTheLockedFeeAndStaysOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("opening: %v", err)
	}

	var enrollmentID string
	if err := store.Write(func(r *scholarship.Register) error {
		config := scholarship.TestConfig{
			Name:        "Scholarship test",
			HeldOn:      scholarship.MustParseDate("2026-11-15"),
			Sections:    []scholarship.Section{{Name: "Mathematics", MaxMarks: 100}},
			FeePaise:    3850000,
			Bands:       []scholarship.Band{{Label: "Band A", FromRank: 1, ToRank: 10, WaiverBP: 7500}, {Label: "Band B", FromRank: 11, ToRank: 100, WaiverBP: 0}},
			ResidualTie: scholarship.ShareBestRank,
		}
		if err := r.SetTest(config); err != nil {
			return err
		}
		saved, err := r.PutCandidate(scholarship.Candidate{
			Name:   "Asha Kumari",
			BornOn: scholarship.MustParseDate("2012-04-09"),
			Marks:  []scholarship.SectionMark{{Section: "Mathematics", Marks: 91}},
		})
		if err != nil {
			return err
		}
		entry, err := r.Enroll(scholarship.EnrollRequest{CandidateID: saved.ID, By: "front desk"})
		if err != nil {
			return err
		}
		enrollmentID = entry.Enrollment.EnrollmentID
		_, err = r.RecordPayment(scholarship.PaymentRequest{
			EnrollmentID: enrollmentID, AmountPaise: 500000, Method: "UPI", ReceiptNo: "R-1",
		})
		return err
	}); err != nil {
		t.Fatalf("writing: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("the data file should exist after a write: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the data file holds personal data about minors and must be owner-only, got %v", mode)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatalf("reopening: %v", err)
	}
	reopened.Read(func(r *scholarship.Register) {
		enrollments := r.Enrollments()
		if len(enrollments) != 1 {
			t.Fatalf("one enrolment expected after a reload, got %d", len(enrollments))
		}
		e := enrollments[0]
		if e.AgreedPaise != 962500 {
			t.Errorf("the agreed fee should survive the round trip, got ₹%s", scholarship.FormatPaise(e.AgreedPaise))
		}
		if e.PaidPaise != 500000 || e.BalancePaise != 462500 {
			t.Errorf("the derived balance should be rebuilt from the entries, got %+v", e)
		}
		if e.Award.Fee == nil || e.Award.Fee.WaiverPercent != "75%" {
			t.Errorf("the locked award should survive the round trip, got %+v", e.Award.Fee)
		}
		if len(e.Award.Basis) == 0 {
			t.Errorf("the reasoning shown to the family should survive the round trip too")
		}
	})
}

func TestStoreRefusesAFileThatIsNotJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	if err := os.WriteFile(path, []byte("this is not a register"), 0o600); err != nil {
		t.Fatalf("writing the broken file: %v", err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatalf("a data file that is not JSON must be refused loudly, not read as an empty register")
	}
}

// A rejected change leaves the file exactly as it was.
func TestAFailedWriteChangesNothingOnDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("opening: %v", err)
	}
	if err := store.Write(func(r *scholarship.Register) error {
		r.Centre.Name = "A coaching centre"
		return nil
	}); err != nil {
		t.Fatalf("writing: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	err = store.Write(func(r *scholarship.Register) error {
		return r.SetTest(scholarship.TestConfig{Name: "broken", Bands: []scholarship.Band{{Label: "A", FromRank: 0, ToRank: 5}}})
	})
	if err == nil {
		t.Fatalf("a band starting at rank 0 should have been refused")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if string(before) != string(after) {
		t.Fatalf("a refused change must not touch the file")
	}
}
