package scholarship

import (
	"strings"
	"testing"
	"time"
)

func enrollEntry(seq int, id, roll string, payable int64) Entry {
	return Entry{
		Seq:        seq,
		Kind:       KindEnroll,
		RecordedAt: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC),
		EventOn:    MustParseDate("2026-11-20"),
		Enrollment: &EnrollEntry{
			EnrollmentID: id,
			CandidateID:  "c-" + roll,
			RollNo:       roll,
			Award: Award{
				RollNo: roll,
				Fee: &FeeDecision{
					BandLabel: "Band A", WaiverBP: 7500, WaiverPercent: "75%",
					FullFeePaise: 3850000, WaiverPaise: 3850000 - payable, PayablePaise: payable,
				},
			},
		},
	}
}

func paymentEntry(seq int, id string, amount int64, on string) Entry {
	return Entry{
		Seq:        seq,
		Kind:       KindPayment,
		RecordedAt: time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC),
		EventOn:    MustParseDate(on),
		Payment:    &PaymentEntry{EnrollmentID: id, AmountPaise: amount, Method: "cash"},
	}
}

// Balances are derived by replaying the entries, never stored. This is the
// test that holds that in place: the same entries always give the same
// balance, and there is nowhere for a stored total to drift away from them.
func TestReplayDerivesTheBalanceFromTheEntries(t *testing.T) {
	entries := []Entry{
		enrollEntry(1, "ENR-0001", "SCH-0007", 962500),
		paymentEntry(2, "ENR-0001", 500000, "2026-11-21"),
		paymentEntry(3, "ENR-0001", 200000, "2026-12-01"),
	}
	enrollments, problems := Replay(entries)
	if len(problems) != 0 {
		t.Fatalf("a clean ledger should raise no problems, got %v", problems)
	}
	if len(enrollments) != 1 {
		t.Fatalf("one enrolment expected, got %d", len(enrollments))
	}
	e := enrollments[0]
	if e.AgreedPaise != 962500 {
		t.Errorf("the agreed fee is read from the enrolment entry, got ₹%s", FormatPaise(e.AgreedPaise))
	}
	if e.PaidPaise != 700000 {
		t.Errorf("₹7,000 was received, got ₹%s", FormatPaise(e.PaidPaise))
	}
	if e.BalancePaise != 262500 {
		t.Errorf("₹2,625 should still be owed, got ₹%s", FormatPaise(e.BalancePaise))
	}
	if len(e.Payments) != 2 {
		t.Errorf("both receipts should be listed, got %d", len(e.Payments))
	}
}

// A correction is a new entry that names the one it supersedes. Both stay in
// the register and both are shown; only the live one counts towards a total.
func TestACorrectionSupersedesWithoutRemovingAnything(t *testing.T) {
	wrong := paymentEntry(2, "ENR-0001", 5000000, "2026-11-21") // a ₹50,000 fat finger
	right := paymentEntry(3, "ENR-0001", 500000, "2026-11-21")
	right.Supersedes = 2
	right.Reason = "keyed in as ₹50,000; the receipt is for ₹5,000"

	entries := []Entry{enrollEntry(1, "ENR-0001", "SCH-0007", 962500), wrong, right}
	enrollments, problems := Replay(entries)
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	e := enrollments[0]
	if e.PaidPaise != 500000 {
		t.Errorf("only the live receipt counts: expected ₹5,000 received, got ₹%s", FormatPaise(e.PaidPaise))
	}
	if len(e.Payments) != 2 {
		t.Fatalf("the superseded receipt must still be in the register, got %d receipts", len(e.Payments))
	}
	var superseded, live Receipt
	for _, r := range e.Payments {
		if r.Superseded {
			superseded = r
		} else {
			live = r
		}
	}
	if superseded.Seq != 2 || superseded.SupersededBy != 3 {
		t.Errorf("entry 2 should be marked as superseded by entry 3, got %+v", superseded)
	}
	if live.Seq != 3 || live.Supersedes != 2 || live.Reason == "" {
		t.Errorf("the live receipt should name what it corrects and why, got %+v", live)
	}
}

// Correcting an enrolment re-prices it deliberately, and the trail shows both
// the original and the correction with the reason.
func TestCorrectingAnEnrollmentKeepsBothRevisions(t *testing.T) {
	original := enrollEntry(1, "ENR-0001", "SCH-0007", 962500)
	corrected := enrollEntry(2, "ENR-0001", "SCH-0007", 1925000)
	corrected.Supersedes = 1
	corrected.Reason = "science paper re-totalled; rank moved from 7 to 14"

	enrollments, problems := Replay([]Entry{original, corrected})
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	e := enrollments[0]
	if e.AgreedPaise != 1925000 {
		t.Errorf("the live revision decides the agreed fee, got ₹%s", FormatPaise(e.AgreedPaise))
	}
	if len(e.Revisions) != 2 {
		t.Fatalf("both revisions should be in the trail, got %d", len(e.Revisions))
	}
	if e.Revisions[0].Live || !e.Revisions[1].Live {
		t.Errorf("the second revision is the live one, got %+v", e.Revisions)
	}
	if !strings.Contains(e.Revisions[1].Reason, "re-totalled") {
		t.Errorf("the correction must carry its reason")
	}
	if e.LiveSeq != 2 {
		t.Errorf("the live entry should be entry 2, got %d", e.LiveSeq)
	}
}

// Anything wrong in the ledger file itself surfaces loudly. A ledger that
// quietly drops a payment reads exactly like a ledger where the payment was
// never made.
func TestReplayReportsABrokenLedgerLoudly(t *testing.T) {
	cases := []struct {
		name        string
		entries     []Entry
		mustMention string
	}{
		{
			name:        "a payment against an enrolment that is not there",
			entries:     []Entry{paymentEntry(1, "ENR-9999", 500000, "2026-11-21")},
			mustMention: "not in this ledger",
		},
		{
			name: "a correction pointing at nothing",
			entries: []Entry{func() Entry {
				e := paymentEntry(1, "ENR-0001", 500000, "2026-11-21")
				e.Supersedes = 99
				return e
			}()},
			mustMention: "which is not in this ledger",
		},
		{
			name: "an enrolment with no fee decision on it",
			entries: []Entry{func() Entry {
				e := enrollEntry(1, "ENR-0001", "SCH-0007", 0)
				e.Enrollment.Award.Fee = nil
				return e
			}()},
			mustMention: "carries no fee decision",
		},
		{
			name: "two corrections of the same entry",
			entries: []Entry{
				enrollEntry(1, "ENR-0001", "SCH-0007", 962500),
				func() Entry { e := paymentEntry(2, "ENR-0001", 500000, "2026-11-21"); return e }(),
				func() Entry {
					e := paymentEntry(3, "ENR-0001", 400000, "2026-11-21")
					e.Supersedes = 2
					return e
				}(),
				func() Entry {
					e := paymentEntry(4, "ENR-0001", 300000, "2026-11-21")
					e.Supersedes = 2
					return e
				}(),
			},
			mustMention: "only one correction of an entry can be live",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, problems := Replay(c.entries)
			joined := strings.Join(problems, "\n")
			if !strings.Contains(joined, c.mustMention) {
				t.Fatalf("expected a problem mentioning %q, got:\n%s", c.mustMention, joined)
			}
		})
	}
}

func TestWithdrawalIsRecordedAndNothingIsRemoved(t *testing.T) {
	entries := []Entry{
		enrollEntry(1, "ENR-0001", "SCH-0007", 962500),
		paymentEntry(2, "ENR-0001", 500000, "2026-11-21"),
		{Seq: 3, Kind: KindWithdrawal, EventOn: MustParseDate("2026-12-15"),
			Withdrawal: &WithdrawEntry{EnrollmentID: "ENR-0001"}, Reason: "moved city"},
	}
	enrollments, problems := Replay(entries)
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	e := enrollments[0]
	if !e.Withdrawn || e.WithdrawnOn.String() != "2026-12-15" {
		t.Errorf("the withdrawal should be recorded with its date, got %v on %s", e.Withdrawn, e.WithdrawnOn)
	}
	if e.AgreedPaise != 962500 || e.PaidPaise != 500000 {
		t.Errorf("a withdrawal removes nothing: the fee and the receipt stay, got ₹%s agreed and ₹%s paid",
			FormatPaise(e.AgreedPaise), FormatPaise(e.PaidPaise))
	}
}

func TestOverpaymentIsFlaggedNotHidden(t *testing.T) {
	entries := []Entry{
		enrollEntry(1, "ENR-0001", "SCH-0007", 962500),
		paymentEntry(2, "ENR-0001", 1000000, "2026-11-21"),
	}
	enrollments, _ := Replay(entries)
	if !enrollments[0].Overpaid || enrollments[0].BalancePaise != -37500 {
		t.Errorf("₹10,000 against a ₹9,625 fee is ₹375 overpaid and must be flagged, got %+v", enrollments[0])
	}
}

// ValidateAppend is the only gate there is: once an entry is in the register
// nothing can change it, so every rule has to be applied before it goes in.
func TestValidateAppend(t *testing.T) {
	existing := []Entry{
		enrollEntry(1, "ENR-0001", "SCH-0007", 962500),
		paymentEntry(2, "ENR-0001", 500000, "2026-11-21"),
	}
	cases := []struct {
		name        string
		entry       Entry
		mustMention string
	}{
		{
			name:        "no event date",
			entry:       Entry{Kind: KindPayment, Payment: &PaymentEntry{EnrollmentID: "ENR-0001", AmountPaise: 100}},
			mustMention: "the date the thing actually happened",
		},
		{
			name: "an event date in the future",
			entry: Entry{Kind: KindPayment, EventOn: NewDate(Today().Year+1, time.January, 1),
				Payment: &PaymentEntry{EnrollmentID: "ENR-0001", AmountPaise: 100}},
			mustMention: "days that have not happened",
		},
		{
			name: "a correction with no reason",
			entry: Entry{Kind: KindPayment, EventOn: MustParseDate("2026-11-21"), Supersedes: 2,
				Payment: &PaymentEntry{EnrollmentID: "ENR-0001", AmountPaise: 100}},
			mustMention: "has to say why",
		},
		{
			name: "a correction of an entry that is not there",
			entry: Entry{Kind: KindPayment, EventOn: MustParseDate("2026-11-21"), Supersedes: 77, Reason: "typo",
				Payment: &PaymentEntry{EnrollmentID: "ENR-0001", AmountPaise: 100}},
			mustMention: "no entry 77 to correct",
		},
		{
			name: "a payment correcting an enrolment",
			entry: Entry{Kind: KindPayment, EventOn: MustParseDate("2026-11-21"), Supersedes: 1, Reason: "typo",
				Payment: &PaymentEntry{EnrollmentID: "ENR-0001", AmountPaise: 100}},
			mustMention: "cannot correct it",
		},
		{
			name: "a correction moving an entry to another enrolment",
			entry: Entry{Kind: KindPayment, EventOn: MustParseDate("2026-11-21"), Supersedes: 2, Reason: "wrong student",
				Payment: &PaymentEntry{EnrollmentID: "ENR-0002", AmountPaise: 100}},
			mustMention: "cannot move it",
		},
		{
			name: "a negative payment",
			entry: Entry{Kind: KindPayment, EventOn: MustParseDate("2026-11-21"),
				Payment: &PaymentEntry{EnrollmentID: "ENR-0001", AmountPaise: -100}},
			mustMention: "amount of nought and say why",
		},
		{
			name: "an enrolment with no fee decision",
			entry: Entry{Kind: KindEnroll, EventOn: MustParseDate("2026-11-21"),
				Enrollment: &EnrollEntry{EnrollmentID: "ENR-0002", RollNo: "SCH-0142", Award: Award{RollNo: "SCH-0142"}}},
			mustMention: "no fee decision",
		},
		{
			name:        "a kind this register does not hold",
			entry:       Entry{Kind: "refund", EventOn: MustParseDate("2026-11-21")},
			mustMention: "not a kind of entry",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateAppend(existing, c.entry)
			if err == nil {
				t.Fatalf("this entry should have been refused")
			}
			if !strings.Contains(err.Error(), c.mustMention) {
				t.Fatalf("the reason should mention %q, got: %v", c.mustMention, err)
			}
		})
	}

	// Correcting an already-corrected entry is refused, so the trail stays a
	// chain rather than a fork nobody can read.
	corrected := append(append([]Entry(nil), existing...), func() Entry {
		e := paymentEntry(3, "ENR-0001", 400000, "2026-11-21")
		e.Supersedes = 2
		e.Reason = "first correction"
		return e
	}())
	second := paymentEntry(4, "ENR-0001", 300000, "2026-11-21")
	second.Supersedes = 2
	second.Reason = "second correction of the same entry"
	err := ValidateAppend(corrected, second)
	if err == nil || !strings.Contains(err.Error(), "has already been corrected") {
		t.Fatalf("correcting an already-corrected entry should be refused, got %v", err)
	}
}
