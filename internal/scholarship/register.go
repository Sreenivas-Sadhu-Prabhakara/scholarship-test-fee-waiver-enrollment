package scholarship

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Register is everything the tool holds for one scholarship test: the centre,
// the test's rulebook, the candidates who sat it, and the append-only ledger
// of enrolments and fees.
type Register struct {
	Centre     Centre      `json:"centre"`
	Test       TestConfig  `json:"test"`
	Candidates []Candidate `json:"candidates"`
	Entries    []Entry     `json:"entries"`
	NextRoll   int         `json:"nextRoll"`
	NextEnroll int         `json:"nextEnroll"`
}

// Centre is the coaching centre running the test.
//
// PublishNames is off by default and is the only switch that puts a child's
// name into a list or an export. A merit list pinned to a notice board is a
// list of roll numbers until somebody deliberately decides otherwise.
type Centre struct {
	Name         string `json:"name"`
	Branch       string `json:"branch"`
	RollPrefix   string `json:"rollPrefix"`
	PublishNames bool   `json:"publishNames"`
}

// New starts an empty register with a starting test shape.
func New() *Register {
	return &Register{
		Centre:     Centre{RollPrefix: "SCH"},
		Test:       DefaultConfig(),
		Candidates: []Candidate{},
		Entries:    []Entry{},
		NextRoll:   1,
		NextEnroll: 1,
	}
}

// Normalise tidies a register loaded from the data file.
func (r *Register) Normalise() {
	r.Centre.Name = strings.TrimSpace(r.Centre.Name)
	r.Centre.Branch = strings.TrimSpace(r.Centre.Branch)
	r.Centre.RollPrefix = strings.ToUpper(strings.TrimSpace(r.Centre.RollPrefix))
	if r.Centre.RollPrefix == "" {
		r.Centre.RollPrefix = "SCH"
	}
	r.Test.Normalise()
	if r.Test.Version < 1 {
		r.Test.Version = 1
	}
	if r.Candidates == nil {
		r.Candidates = []Candidate{}
	}
	for i := range r.Candidates {
		r.Candidates[i].Normalise()
	}
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	sort.Slice(r.Entries, func(i, j int) bool { return r.Entries[i].Seq < r.Entries[j].Seq })
	highestRoll := 0
	for _, c := range r.Candidates {
		if n := rollNumber(r.Centre.RollPrefix, c.RollNo); n > highestRoll {
			highestRoll = n
		}
	}
	if r.NextRoll <= highestRoll {
		r.NextRoll = highestRoll + 1
	}
	if r.NextRoll < 1 {
		r.NextRoll = 1
	}
	highestEnroll := 0
	for _, e := range r.Entries {
		if e.Enrollment == nil {
			continue
		}
		var n int
		if _, err := fmt.Sscanf(e.Enrollment.EnrollmentID, "ENR-%d", &n); err == nil && n > highestEnroll {
			highestEnroll = n
		}
	}
	if r.NextEnroll <= highestEnroll {
		r.NextEnroll = highestEnroll + 1
	}
	if r.NextEnroll < 1 {
		r.NextEnroll = 1
	}
}

func rollNumber(prefix, roll string) int {
	var n int
	if _, err := fmt.Sscanf(roll, prefix+"-%d", &n); err == nil {
		return n
	}
	return 0
}

// ---------- candidates ----------

// Candidate finds one by its identifier.
func (r *Register) Candidate(id string) (Candidate, bool) {
	for _, c := range r.Candidates {
		if c.ID == id {
			return c, true
		}
	}
	return Candidate{}, false
}

// nextCandidateID counts on from the highest identifier already on the
// register. It is deliberately not derived from the clock: two candidates
// keyed in within the same instant would collide, and a collision here would
// silently overwrite one child's paper with another's.
func (r *Register) nextCandidateID() string {
	highest := 0
	for _, c := range r.Candidates {
		var n int
		if _, err := fmt.Sscanf(c.ID, "c%d", &n); err == nil && n > highest {
			highest = n
		}
	}
	return fmt.Sprintf("c%d", highest+1)
}

// PutCandidate adds a candidate or replaces one by identifier.
//
// Candidate records are not the append-only part of this tool. Marks get
// re-keyed, a name gets spelled properly, a paper turns up after being
// mislaid; all of that is ordinary editing and happens before any fee has been
// agreed. The moment a fee IS agreed it is snapshotted onto a ledger entry
// that this function cannot reach — so correcting a mark after enrolment
// changes the merit list and the tool flags the divergence, but it cannot
// change what a family was told they owed.
func (r *Register) PutCandidate(in Candidate) (Candidate, error) {
	in.Normalise()
	if in.ID == "" {
		in.ID = r.nextCandidateID()
	}
	if in.RollNo == "" {
		in.RollNo = fmt.Sprintf("%s-%04d", r.Centre.RollPrefix, r.NextRoll)
		r.NextRoll++
	}
	if in.RegisteredOn.Zero() {
		in.RegisteredOn = Today()
	}
	if err := in.Validate(r.Test); err != nil {
		return Candidate{}, err
	}
	for _, c := range r.Candidates {
		if c.ID != in.ID && strings.EqualFold(c.RollNo, in.RollNo) {
			return Candidate{}, fmt.Errorf("roll number %s is already used by another candidate", in.RollNo)
		}
	}
	for i, c := range r.Candidates {
		if c.ID == in.ID {
			r.Candidates[i] = in
			return in, nil
		}
	}
	r.Candidates = append(r.Candidates, in)
	return in, nil
}

// RemoveCandidate drops a candidate who has not been enrolled. A candidate who
// has been is kept: deleting them would leave an agreed fee in the ledger with
// nothing to attach it to.
func (r *Register) RemoveCandidate(id string) error {
	for _, enrollment := range r.Enrollments() {
		if enrollment.CandidateID == id {
			return fmt.Errorf("%s has been enrolled (%s): an enrolled candidate is not removed, because the fee agreed with them is a record. Withdraw the enrolment instead", enrollment.RollNo, enrollment.ID)
		}
	}
	for i, c := range r.Candidates {
		if c.ID == id {
			r.Candidates = append(r.Candidates[:i], r.Candidates[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no candidate with that identifier is on the register")
}

// ---------- the test's rulebook ----------

// SetTest replaces the test configuration after validating it.
//
// The version is bumped whenever anything that decides a fee changes, so an
// enrolment from before the change can be shown next to the rules it was
// priced under. Existing enrolments are not touched and are not recomputed:
// that is the point of the snapshot, and it is the behaviour
// TestAgreedFeeSurvivesBandEdit exists to hold in place.
func (r *Register) SetTest(in TestConfig) error {
	in.Normalise()
	if err := in.Validate(); err != nil {
		return err
	}
	in.Version = r.Test.Version
	if in.Digest() != r.Test.Digest() {
		in.Version = r.Test.Version + 1
	}
	r.Test = in
	return nil
}

// ---------- the merit list ----------

// RankList ranks the candidates under the current configuration.
func (r *Register) RankList() RankList { return Rank(r.Test, r.Candidates) }

// Awards is the merit list with each candidate's waiver decision.
func (r *Register) Awards() []Award { return Awards(r.Test, r.RankList()) }

// AwardFor is one candidate's current waiver decision.
//
// "Current" is the operative word: this is what the candidate would be offered
// today, under today's configuration and today's marks. It is NOT what an
// already-enrolled family agreed to — that is on the ledger entry and is read
// from there.
func (r *Register) AwardFor(candidateID string) (Award, error) {
	candidate, ok := r.Candidate(candidateID)
	if !ok {
		return Award{}, fmt.Errorf("no candidate with that identifier is on the register")
	}
	if err := r.Test.Validate(); err != nil {
		return Award{}, fmt.Errorf("the test configuration is not usable, so no waiver can be decided: %w", err)
	}
	list := r.RankList()
	for _, ranked := range list.Ranked {
		if ranked.CandidateID == candidateID {
			return AwardFor(r.Test, ranked, len(list.Ranked)), nil
		}
	}
	switch candidate.Status(r.Test) {
	case StatusAbsent:
		return Award{}, fmt.Errorf("%s is recorded as absent and is not on the merit list", candidate.RollNo)
	case StatusIncomplete:
		return Award{}, fmt.Errorf("%s has no mark yet for %s, so the paper is not fully marked and is deliberately not ranked — a partial total would rank below where it belongs and cost the candidate a band",
			candidate.RollNo, strings.Join(candidate.MissingSections(r.Test), ", "))
	default:
		return Award{}, fmt.Errorf("%s is not on the merit list", candidate.RollNo)
	}
}

// ---------- the ledger ----------

// EnrollmentView is a derived enrolment plus the checks that only make sense
// against today's register.
type EnrollmentView struct {
	Enrollment
	CandidateOnRegister bool     `json:"candidateOnRegister"`
	Divergence          []string `json:"divergence"`
}

// Enrollments replays the ledger.
func (r *Register) Enrollments() []Enrollment {
	enrollments, _ := Replay(r.Entries)
	return enrollments
}

// EnrollmentViews replays the ledger and adds, for each enrolment, whether the
// facts it was priced on still hold.
//
// A divergence is information, never a correction. The agreed fee stays
// exactly as it was agreed; the divergence tells the centre that if it wants
// the record to match today's merit list it has to append a correction and say
// why — which is the only way an agreed fee ever changes in this tool.
func (r *Register) EnrollmentViews() []EnrollmentView {
	enrollments, _ := Replay(r.Entries)
	currentDigest := r.Test.Digest()
	byCandidate := map[string]Award{}
	if r.Test.Validate() == nil {
		for _, a := range r.Awards() {
			byCandidate[a.CandidateID] = a
		}
	}

	views := make([]EnrollmentView, 0, len(enrollments))
	for _, e := range enrollments {
		view := EnrollmentView{Enrollment: e, Divergence: []string{}}
		_, onRegister := r.Candidate(e.CandidateID)
		view.CandidateOnRegister = onRegister
		if !onRegister {
			view.Divergence = append(view.Divergence,
				fmt.Sprintf("candidate %s is no longer on the candidate register; the agreed fee below is read from the ledger entry and is unaffected", e.RollNo))
		}
		if e.ConfigDigest != "" && e.ConfigDigest != currentDigest {
			view.Divergence = append(view.Divergence, fmt.Sprintf(
				"priced under test configuration version %d (fingerprint %s); the current configuration is version %d (fingerprint %s). The agreed fee below is the one agreed then and has not been recomputed",
				e.ConfigVersion, e.ConfigDigest, r.Test.Version, currentDigest))
		}
		if now, ok := byCandidate[e.CandidateID]; ok {
			if now.Score != e.Award.Score {
				view.Divergence = append(view.Divergence, fmt.Sprintf(
					"priced on %d marks; the candidate's marks now total %d", e.Award.Score, now.Score))
			}
			if now.Rank != e.Award.Rank {
				view.Divergence = append(view.Divergence, fmt.Sprintf(
					"priced at rank %d; the candidate now ranks %d on the current merit list", e.Award.Rank, now.Rank))
			}
			if e.Award.Fee != nil && now.Fee != nil && now.Fee.PayablePaise != e.Award.Fee.PayablePaise {
				view.Divergence = append(view.Divergence, fmt.Sprintf(
					"the same candidate enrolling today would be offered band %q at %s, ₹%s payable",
					now.Fee.BandLabel, now.Fee.WaiverPercent, FormatPaise(now.Fee.PayablePaise)))
			}
			if e.Award.Fee != nil && now.Fee == nil {
				view.Divergence = append(view.Divergence,
					"the same candidate enrolling today would match no rank band at all")
			}
		}
		views = append(views, view)
	}
	return views
}

// LiveEnrollmentFor finds the live, un-withdrawn enrolment of a candidate.
func (r *Register) LiveEnrollmentFor(candidateID string) (Enrollment, bool) {
	for _, e := range r.Enrollments() {
		if e.CandidateID == candidateID && !e.Withdrawn {
			return e, true
		}
	}
	return Enrollment{}, false
}

// Enrollment finds one by identifier.
func (r *Register) Enrollment(id string) (Enrollment, bool) {
	for _, e := range r.Enrollments() {
		if e.ID == id {
			return e, true
		}
	}
	return Enrollment{}, false
}

// append is the single place an entry joins the ledger. Everything above it
// builds an entry and hands it here; nothing anywhere edits or removes one.
func (r *Register) append(e Entry) (Entry, error) {
	if err := ValidateAppend(r.Entries, e); err != nil {
		return Entry{}, err
	}
	e.Seq = 1
	for _, existing := range r.Entries {
		if existing.Seq >= e.Seq {
			e.Seq = existing.Seq + 1
		}
	}
	e.RecordedAt = time.Now().UTC().Truncate(time.Second)
	r.Entries = append(r.Entries, e)
	return e, nil
}

// EnrollRequest is what the interface sends to convert a scorer into a student.
type EnrollRequest struct {
	CandidateID string `json:"candidateId"`
	EnrolledOn  Date   `json:"enrolledOn"`
	Course      string `json:"course"`
	By          string `json:"by"`
	Supersedes  int    `json:"supersedes"`
	Reason      string `json:"reason"`
}

// Enroll converts a ranked candidate into an enrolment and locks the fee.
//
// The award is computed here, once, from the configuration in force at this
// moment, and written onto the entry. From then on it is read, never
// recomputed. A correction (Supersedes set, with a reason) takes a fresh
// snapshot — that is the deliberate, recorded, reasoned way an agreed fee
// changes, and it is the only way.
func (r *Register) Enroll(in EnrollRequest) (Entry, error) {
	if err := r.Test.Validate(); err != nil {
		return Entry{}, fmt.Errorf("no fee can be locked while the test configuration is unusable: %w", err)
	}
	candidate, ok := r.Candidate(in.CandidateID)
	if !ok {
		return Entry{}, fmt.Errorf("no candidate with that identifier is on the register")
	}
	award, err := r.AwardFor(in.CandidateID)
	if err != nil {
		return Entry{}, err
	}
	if award.Fee == nil {
		return Entry{}, fmt.Errorf("%s: %s", candidate.RollNo, award.Problem)
	}

	enrollmentID := ""
	if in.Supersedes != 0 {
		for _, existing := range r.Entries {
			if existing.Seq == in.Supersedes && existing.Enrollment != nil {
				enrollmentID = existing.Enrollment.EnrollmentID
			}
		}
		if enrollmentID == "" {
			return Entry{}, fmt.Errorf("entry %d is not an enrolment entry, so there is no enrolment for this correction to attach to", in.Supersedes)
		}
	} else {
		if live, already := r.LiveEnrollmentFor(in.CandidateID); already {
			return Entry{}, fmt.Errorf("%s is already enrolled as %s with ₹%s agreed. To change that, correct entry %d and say why; to end it, withdraw it",
				candidate.RollNo, live.ID, FormatPaise(live.AgreedPaise), live.LiveSeq)
		}
		enrollmentID = fmt.Sprintf("ENR-%04d", r.NextEnroll)
	}

	enrolledOn := in.EnrolledOn
	if enrolledOn.Zero() {
		enrolledOn = Today()
	}
	course := strings.TrimSpace(in.Course)
	if course == "" {
		course = r.Test.Course
	}
	entry, err := r.append(Entry{
		Kind:       KindEnroll,
		EventOn:    enrolledOn,
		Supersedes: in.Supersedes,
		Reason:     strings.TrimSpace(in.Reason),
		By:         strings.TrimSpace(in.By),
		Enrollment: &EnrollEntry{
			EnrollmentID: enrollmentID,
			CandidateID:  candidate.ID,
			RollNo:       candidate.RollNo,
			Course:       course,
			Award:        award,
		},
	})
	if err != nil {
		return Entry{}, err
	}
	if in.Supersedes == 0 {
		r.NextEnroll++
	}
	return entry, nil
}

// PaymentRequest is a receipt being recorded.
type PaymentRequest struct {
	EnrollmentID string `json:"enrollmentId"`
	AmountPaise  int64  `json:"amountPaise"`
	PaidOn       Date   `json:"paidOn"`
	Method       string `json:"method"`
	ReceiptNo    string `json:"receiptNo"`
	By           string `json:"by"`
	Supersedes   int    `json:"supersedes"`
	Reason       string `json:"reason"`
}

// RecordPayment appends a receipt. Balances are not stored anywhere: what is
// owed is the agreed fee on the enrolment entry less the live receipts, worked
// out again on every read.
func (r *Register) RecordPayment(in PaymentRequest) (Entry, error) {
	if _, ok := r.Enrollment(in.EnrollmentID); !ok {
		return Entry{}, fmt.Errorf("there is no enrolment %s on this register", in.EnrollmentID)
	}
	paidOn := in.PaidOn
	if paidOn.Zero() {
		paidOn = Today()
	}
	return r.append(Entry{
		Kind:       KindPayment,
		EventOn:    paidOn,
		Supersedes: in.Supersedes,
		Reason:     strings.TrimSpace(in.Reason),
		By:         strings.TrimSpace(in.By),
		Payment: &PaymentEntry{
			EnrollmentID: in.EnrollmentID,
			AmountPaise:  in.AmountPaise,
			Method:       strings.TrimSpace(in.Method),
			ReceiptNo:    strings.TrimSpace(in.ReceiptNo),
		},
	})
}

// WithdrawRequest ends an enrolment.
type WithdrawRequest struct {
	EnrollmentID string `json:"enrollmentId"`
	LeftOn       Date   `json:"leftOn"`
	Reason       string `json:"reason"`
	By           string `json:"by"`
}

// Withdraw records that a student has left. The enrolment and its fee stay in
// the ledger; nothing is removed.
func (r *Register) Withdraw(in WithdrawRequest) (Entry, error) {
	enrollment, ok := r.Enrollment(in.EnrollmentID)
	if !ok {
		return Entry{}, fmt.Errorf("there is no enrolment %s on this register", in.EnrollmentID)
	}
	if enrollment.Withdrawn {
		return Entry{}, fmt.Errorf("%s was already withdrawn on %s", enrollment.ID, enrollment.WithdrawnOn)
	}
	leftOn := in.LeftOn
	if leftOn.Zero() {
		leftOn = Today()
	}
	return r.append(Entry{
		Kind:    KindWithdrawal,
		EventOn: leftOn,
		Reason:  strings.TrimSpace(in.Reason),
		By:      strings.TrimSpace(in.By),
		Withdrawal: &WithdrawEntry{
			EnrollmentID: in.EnrollmentID,
		},
	})
}

// ---------- the state of things ----------

// Totals is what the centre wants on one line: how many enrolled, how much fee
// was waived against the full rate, how much has come in, how much is owed.
// Every figure is derived from the ledger on the spot.
type Totals struct {
	Enrollments   int   `json:"enrollments"`
	Withdrawn     int   `json:"withdrawn"`
	AgreedPaise   int64 `json:"agreedPaise"`
	WaivedPaise   int64 `json:"waivedPaise"`
	CollectedPais int64 `json:"collectedPaise"`
	OutstandingP  int64 `json:"outstandingPaise"`
	Overpaid      int   `json:"overpaidCount"`
}

// Totals across the ledger.
func (r *Register) Totals() Totals {
	out := Totals{}
	for _, e := range r.Enrollments() {
		out.Enrollments++
		if e.Withdrawn {
			out.Withdrawn++
		}
		out.AgreedPaise += e.AgreedPaise
		if e.Award.Fee != nil {
			out.WaivedPaise += e.Award.Fee.WaiverPaise
		}
		out.CollectedPais += e.PaidPaise
		if e.BalancePaise > 0 {
			out.OutstandingP += e.BalancePaise
		}
		if e.Overpaid {
			out.Overpaid++
		}
	}
	return out
}

// Problems is everything the operator should be looking at: a configuration
// that cannot decide a fee, candidates the tool refuses to rank, ranks that
// match no band, and anything wrong in the ledger file itself.
//
// Nothing here is silent. An empty list means the tool found nothing wrong,
// and the interface says that in those words rather than showing a blank panel
// that could equally mean it never looked.
func (r *Register) Problems() []string {
	problems := []string{}
	if err := r.Test.Validate(); err != nil {
		problems = append(problems, "Test configuration: "+err.Error())
		// A configuration that cannot be validated cannot rank or price
		// anybody, so there is nothing further to check against it.
		_, ledgerProblems := Replay(r.Entries)
		return append(problems, ledgerProblems...)
	}
	list := r.RankList()
	problems = append(problems, list.Problems...)
	for _, note := range list.Incomplete {
		problems = append(problems, "Not ranked, paper not fully marked: "+note)
	}
	for _, award := range Awards(r.Test, list) {
		if award.Fee == nil {
			problems = append(problems, fmt.Sprintf("%s: %s", award.RollNo, award.Problem))
		}
	}
	_, ledgerProblems := Replay(r.Entries)
	problems = append(problems, ledgerProblems...)
	for _, view := range r.EnrollmentViews() {
		for _, d := range view.Divergence {
			problems = append(problems, fmt.Sprintf("%s (%s): %s", view.RollNo, view.ID, d))
		}
		if view.Overpaid {
			problems = append(problems, fmt.Sprintf("%s (%s): ₹%s has been received against an agreed fee of ₹%s — ₹%s more than was agreed",
				view.RollNo, view.ID, FormatPaise(view.PaidPaise), FormatPaise(view.AgreedPaise), FormatPaise(-view.BalancePaise)))
		}
	}
	return problems
}
