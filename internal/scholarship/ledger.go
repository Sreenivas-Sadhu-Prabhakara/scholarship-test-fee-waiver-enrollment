package scholarship

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// The enrolment and fee ledger is append-only.
//
// A family agreed to a fee on a particular day on the strength of a particular
// result. That is a record, not a row in a spreadsheet, so there is no edit
// path and no delete path anywhere in this file or in anything that calls it.
// A mistake is corrected by appending a NEW entry that names the one it
// supersedes and says why; both stay in the file and both are shown. Totals —
// what has been paid, what is still owed — are DERIVED by replaying the
// entries every time they are read. Nothing is stored as a running total,
// because a running total and its entries can disagree, and when they do
// nobody can tell which one is wrong.
//
// Two dates are kept on every entry and they are never conflated: RecordedAt
// is when this tool was told, set from the machine's clock and not editable;
// EventOn is the day the operator says the thing happened, which for a payment
// received last Tuesday and keyed in today is last Tuesday.

// EntryKind is the kind of thing an entry records.
type EntryKind string

const (
	// KindEnroll converts a ranked candidate into an enrolment and locks the
	// agreed fee onto the record.
	KindEnroll EntryKind = "enroll"
	// KindPayment records money received against an enrolment.
	KindPayment EntryKind = "payment"
	// KindWithdrawal records that a student has left.
	KindWithdrawal EntryKind = "withdrawal"
)

// Entry is one immutable line of the ledger.
type Entry struct {
	Seq        int            `json:"seq"`
	Kind       EntryKind      `json:"kind"`
	RecordedAt time.Time      `json:"recordedAt"`
	EventOn    Date           `json:"eventOn"`
	Supersedes int            `json:"supersedes,omitempty"`
	Reason     string         `json:"reason,omitempty"`
	By         string         `json:"by,omitempty"`
	Enrollment *EnrollEntry   `json:"enrollment,omitempty"`
	Payment    *PaymentEntry  `json:"payment,omitempty"`
	Withdrawal *WithdrawEntry `json:"withdrawal,omitempty"`
}

// EnrollEntry carries the locked award.
//
// Award here is a SNAPSHOT taken at the moment of enrolment: the score, the
// rank, the tie note, the band, the waiver percentage, the full fee, the
// waiver and the amount payable, plus the version and fingerprint of the
// configuration that produced them. Nothing ever recomputes it. A centre that
// changes its rank bands next month changes what the NEXT candidate is
// offered; it does not change a rupee of what this family agreed to.
type EnrollEntry struct {
	EnrollmentID string `json:"enrollmentId"`
	CandidateID  string `json:"candidateId"`
	RollNo       string `json:"rollNo"`
	Course       string `json:"course"`
	Award        Award  `json:"award"`
}

// PaymentEntry is money received against an enrolment, in whole paise.
type PaymentEntry struct {
	EnrollmentID string `json:"enrollmentId"`
	AmountPaise  int64  `json:"amountPaise"`
	Method       string `json:"method"`
	ReceiptNo    string `json:"receiptNo"`
}

// WithdrawEntry records a student leaving.
type WithdrawEntry struct {
	EnrollmentID string `json:"enrollmentId"`
}

// EnrollmentFor is the enrolment an entry concerns, whatever its kind.
func (e Entry) EnrollmentFor() string {
	switch {
	case e.Enrollment != nil:
		return e.Enrollment.EnrollmentID
	case e.Payment != nil:
		return e.Payment.EnrollmentID
	case e.Withdrawal != nil:
		return e.Withdrawal.EnrollmentID
	default:
		return ""
	}
}

// Describe is a one-line human rendering, used in the ledger view and nowhere
// that a log file could pick it up.
func (e Entry) Describe() string {
	switch e.Kind {
	case KindEnroll:
		if e.Enrollment == nil {
			return "enrolment entry with nothing in it"
		}
		if e.Enrollment.Award.Fee == nil {
			return fmt.Sprintf("%s enrolled with no fee decision", e.Enrollment.RollNo)
		}
		return fmt.Sprintf("%s enrolled — %s waiver, ₹%s payable",
			e.Enrollment.RollNo, e.Enrollment.Award.Fee.WaiverPercent,
			FormatPaise(e.Enrollment.Award.Fee.PayablePaise))
	case KindPayment:
		if e.Payment == nil {
			return "payment entry with nothing in it"
		}
		return fmt.Sprintf("₹%s received", FormatPaise(e.Payment.AmountPaise))
	case KindWithdrawal:
		return "withdrawn"
	default:
		return string(e.Kind)
	}
}

// Receipt is one live payment as the ledger view shows it.
type Receipt struct {
	Seq          int       `json:"seq"`
	EventOn      Date      `json:"eventOn"`
	RecordedAt   time.Time `json:"recordedAt"`
	AmountPaise  int64     `json:"amountPaise"`
	Method       string    `json:"method"`
	ReceiptNo    string    `json:"receiptNo"`
	Superseded   bool      `json:"superseded"`
	SupersededBy int       `json:"supersededBy,omitempty"`
	Supersedes   int       `json:"supersedes,omitempty"`
	Reason       string    `json:"reason,omitempty"`
}

// Revision is one version of an enrolment's own record: the original and every
// correction after it, the live one last.
type Revision struct {
	Seq        int       `json:"seq"`
	RecordedAt time.Time `json:"recordedAt"`
	EventOn    Date      `json:"eventOn"`
	Live       bool      `json:"live"`
	Reason     string    `json:"reason,omitempty"`
	By         string    `json:"by,omitempty"`
	Summary    string    `json:"summary"`
}

// Enrollment is the derived state of one enrolment, rebuilt from the entries
// on every read. It is never stored.
type Enrollment struct {
	ID            string     `json:"id"`
	CandidateID   string     `json:"candidateId"`
	RollNo        string     `json:"rollNo"`
	Course        string     `json:"course"`
	Award         Award      `json:"award"`
	EnrolledOn    Date       `json:"enrolledOn"`
	RecordedAt    time.Time  `json:"recordedAt"`
	LiveSeq       int        `json:"liveSeq"`
	Revisions     []Revision `json:"revisions"`
	Withdrawn     bool       `json:"withdrawn"`
	WithdrawnOn   Date       `json:"withdrawnOn"`
	AgreedPaise   int64      `json:"agreedFeePaise"`
	PaidPaise     int64      `json:"paidPaise"`
	BalancePaise  int64      `json:"balancePaise"`
	Overpaid      bool       `json:"overpaid"`
	Payments      []Receipt  `json:"payments"`
	ConfigVersion int        `json:"configVersion"`
	ConfigDigest  string     `json:"configDigest"`
}

// Replay rebuilds every enrolment from the ledger.
//
// The second return value is a list of problems found in the file itself — a
// payment against an enrolment that does not exist, a correction pointing at
// nothing. They are reported loudly rather than skipped, because a ledger that
// quietly drops a ₹9,625 payment reads exactly like a ledger where the payment
// was never made.
func Replay(entries []Entry) ([]Enrollment, []string) {
	problems := []string{}

	supersededBy := map[int]int{}
	bySeq := map[int]Entry{}
	for _, e := range entries {
		bySeq[e.Seq] = e
	}
	for _, e := range entries {
		if e.Supersedes == 0 {
			continue
		}
		target, ok := bySeq[e.Supersedes]
		if !ok {
			problems = append(problems, fmt.Sprintf("entry %d corrects entry %d, which is not in this ledger", e.Seq, e.Supersedes))
			continue
		}
		if target.Kind != e.Kind {
			problems = append(problems, fmt.Sprintf("entry %d is a %s correcting entry %d, which is a %s", e.Seq, e.Kind, e.Supersedes, target.Kind))
		}
		if previous, already := supersededBy[e.Supersedes]; already {
			problems = append(problems, fmt.Sprintf("entries %d and %d both correct entry %d: only one correction of an entry can be live", previous, e.Seq, e.Supersedes))
		}
		supersededBy[e.Supersedes] = e.Seq
	}

	ordered := append([]Entry(nil), entries...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Seq < ordered[j].Seq })

	index := map[string]int{}
	out := []Enrollment{}

	// Pass one: the enrolments themselves, so a payment can always find one.
	for _, e := range ordered {
		if e.Kind != KindEnroll || e.Enrollment == nil {
			continue
		}
		id := e.Enrollment.EnrollmentID
		position, known := index[id]
		if !known {
			index[id] = len(out)
			position = len(out)
			out = append(out, Enrollment{ID: id, Revisions: []Revision{}, Payments: []Receipt{}})
		}
		live := supersededBy[e.Seq] == 0
		out[position].Revisions = append(out[position].Revisions, Revision{
			Seq:        e.Seq,
			RecordedAt: e.RecordedAt,
			EventOn:    e.EventOn,
			Live:       live,
			Reason:     e.Reason,
			By:         e.By,
			Summary:    e.Describe(),
		})
		if !live {
			continue
		}
		enrollment := &out[position]
		enrollment.CandidateID = e.Enrollment.CandidateID
		enrollment.RollNo = e.Enrollment.RollNo
		enrollment.Course = e.Enrollment.Course
		enrollment.Award = e.Enrollment.Award
		enrollment.EnrolledOn = e.EventOn
		enrollment.RecordedAt = e.RecordedAt
		enrollment.LiveSeq = e.Seq
		enrollment.ConfigVersion = e.Enrollment.Award.ConfigVersion
		enrollment.ConfigDigest = e.Enrollment.Award.ConfigDigest
		if e.Enrollment.Award.Fee != nil {
			enrollment.AgreedPaise = e.Enrollment.Award.Fee.PayablePaise
		} else {
			problems = append(problems, fmt.Sprintf("enrolment %s (entry %d) carries no fee decision: the amount agreed cannot be read from this record", id, e.Seq))
		}
	}

	// Pass two: payments and withdrawals.
	for _, e := range ordered {
		switch e.Kind {
		case KindPayment:
			if e.Payment == nil {
				problems = append(problems, fmt.Sprintf("entry %d is a payment with nothing in it", e.Seq))
				continue
			}
			position, known := index[e.Payment.EnrollmentID]
			if !known {
				problems = append(problems, fmt.Sprintf("entry %d records ₹%s against enrolment %s, which is not in this ledger",
					e.Seq, FormatPaise(e.Payment.AmountPaise), e.Payment.EnrollmentID))
				continue
			}
			live := supersededBy[e.Seq] == 0
			receipt := Receipt{
				Seq:          e.Seq,
				EventOn:      e.EventOn,
				RecordedAt:   e.RecordedAt,
				AmountPaise:  e.Payment.AmountPaise,
				Method:       e.Payment.Method,
				ReceiptNo:    e.Payment.ReceiptNo,
				Superseded:   !live,
				SupersededBy: supersededBy[e.Seq],
				Supersedes:   e.Supersedes,
				Reason:       e.Reason,
			}
			out[position].Payments = append(out[position].Payments, receipt)
			if live {
				out[position].PaidPaise += e.Payment.AmountPaise
			}
		case KindWithdrawal:
			if e.Withdrawal == nil {
				problems = append(problems, fmt.Sprintf("entry %d is a withdrawal with nothing in it", e.Seq))
				continue
			}
			position, known := index[e.Withdrawal.EnrollmentID]
			if !known {
				problems = append(problems, fmt.Sprintf("entry %d withdraws enrolment %s, which is not in this ledger", e.Seq, e.Withdrawal.EnrollmentID))
				continue
			}
			if supersededBy[e.Seq] != 0 {
				continue
			}
			out[position].Withdrawn = true
			out[position].WithdrawnOn = e.EventOn
		}
	}

	for i := range out {
		out[i].BalancePaise = out[i].AgreedPaise - out[i].PaidPaise
		out[i].Overpaid = out[i].BalancePaise < 0
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, problems
}

// ValidateAppend checks an entry against the ledger it is about to join. It is
// the only gate: once an entry is appended nothing can change it.
func ValidateAppend(entries []Entry, e Entry) error {
	if e.EventOn.Zero() {
		return fmt.Errorf("every entry needs the date the thing actually happened — not today's date unless that is the day")
	}
	if e.EventOn.After(Today()) {
		return fmt.Errorf("the event date %s is in the future: this register does not take entries for days that have not happened", e.EventOn)
	}
	if e.Supersedes != 0 {
		if strings.TrimSpace(e.Reason) == "" {
			return fmt.Errorf("a correction has to say why: the original entry stays in the register and the reason is what makes the pair readable")
		}
		var target *Entry
		for i := range entries {
			if entries[i].Seq == e.Supersedes {
				target = &entries[i]
				break
			}
		}
		if target == nil {
			return fmt.Errorf("there is no entry %d to correct", e.Supersedes)
		}
		if target.Kind != e.Kind {
			return fmt.Errorf("entry %d is a %s; a %s cannot correct it", e.Supersedes, target.Kind, e.Kind)
		}
		for _, other := range entries {
			if other.Supersedes == e.Supersedes {
				return fmt.Errorf("entry %d has already been corrected by entry %d: correct that one instead, so the trail stays a chain", e.Supersedes, other.Seq)
			}
		}
		if target.EnrollmentFor() != e.EnrollmentFor() {
			return fmt.Errorf("entry %d concerns enrolment %s; a correction cannot move it to %s", e.Supersedes, target.EnrollmentFor(), e.EnrollmentFor())
		}
	}
	switch e.Kind {
	case KindEnroll:
		if e.Enrollment == nil {
			return fmt.Errorf("an enrolment entry needs an enrolment on it")
		}
		if e.Enrollment.Award.Fee == nil {
			return fmt.Errorf("%s has no fee decision, so there is nothing to agree: a rank that matched no band cannot be enrolled until the band set covers it", e.Enrollment.RollNo)
		}
	case KindPayment:
		if e.Payment == nil {
			return fmt.Errorf("a payment entry needs a payment on it")
		}
		if e.Payment.AmountPaise < 0 {
			return fmt.Errorf("a payment cannot be for a negative amount: to reverse a receipt, correct it with an amount of nought and say why")
		}
		if e.Payment.AmountPaise > MaxFeePaise {
			return fmt.Errorf("₹%s is past anything this tool will record as one payment — check the amount", FormatPaise(e.Payment.AmountPaise))
		}
	case KindWithdrawal:
		if e.Withdrawal == nil {
			return fmt.Errorf("a withdrawal entry needs an enrolment on it")
		}
	default:
		return fmt.Errorf("%q is not a kind of entry this register holds", e.Kind)
	}
	return nil
}
