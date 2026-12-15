package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/scholarship-test-fee-waiver-enrollment/internal/scholarship"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large; a paper with forty sections and a band set with fifty bands is well
// inside this.
const maxBodyBytes = 2 << 20 // 2 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading children's names and marks.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/explain", s.handleExplain)
	s.mux.HandleFunc("GET /api/merit.csv", s.handleMeritCSV)
	s.mux.HandleFunc("GET /api/ledger.csv", s.handleLedgerCSV)

	s.mux.HandleFunc("PUT /api/centre", s.handlePutCentre)
	s.mux.HandleFunc("PUT /api/test", s.handlePutTest)
	s.mux.HandleFunc("PUT /api/candidate", s.handlePutCandidate)
	s.mux.HandleFunc("DELETE /api/candidate", s.handleDeleteCandidate)
	s.mux.HandleFunc("POST /api/enroll", s.handleEnroll)
	s.mux.HandleFunc("POST /api/payment", s.handlePayment)
	s.mux.HandleFunc("POST /api/withdraw", s.handleWithdraw)
}

// ---------- reads ----------

type stateResponse struct {
	Today       scholarship.Date             `json:"today"`
	DataFile    string                       `json:"dataFile"`
	Centre      scholarship.Centre           `json:"centre"`
	Test        scholarship.TestConfig       `json:"test"`
	TestValid   bool                         `json:"testValid"`
	TestError   string                       `json:"testError,omitempty"`
	MaxMarks    int                          `json:"maxMarks"`
	TieRule     string                       `json:"tieRule"`
	Digest      string                       `json:"configDigest"`
	Candidates  []scholarship.Candidate      `json:"candidates"`
	Statuses    map[string]string            `json:"statuses"`
	Ranking     scholarship.RankList         `json:"ranking"`
	Awards      []scholarship.Award          `json:"awards"`
	Summary     scholarship.AwardSummary     `json:"summary"`
	Enrollments []scholarship.EnrollmentView `json:"enrollments"`
	Entries     []scholarship.Entry          `json:"entries"`
	Totals      scholarship.Totals           `json:"totals"`
	Problems    []string                     `json:"problems"`
	Rounding    string                       `json:"rounding"`
	TieKeys     []tieKeyInfo                 `json:"tieKeys"`
}

type tieKeyInfo struct {
	Key          string `json:"key"`
	Label        string `json:"label"`
	NeedsSection bool   `json:"needsSection"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:    scholarship.Today(),
		DataFile: s.store.Path(),
		Rounding: scholarship.RoundingNote,
		Statuses: map[string]string{},
		TieKeys: []tieKeyInfo{
			{Key: string(scholarship.TieSectionScore), Label: "higher mark in a named section", NeedsSection: true},
			{Key: string(scholarship.TieFewerWrong), Label: "fewer wrong answers"},
			{Key: string(scholarship.TieEarlierSubmitted), Label: "paper handed in earlier"},
			{Key: string(scholarship.TieOlderCandidate), Label: "older candidate"},
			{Key: string(scholarship.TieYoungerCandidate), Label: "younger candidate"},
		},
	}
	s.store.Read(func(register *scholarship.Register) {
		out.Centre = register.Centre
		out.Test = register.Test
		out.MaxMarks = register.Test.MaxMarks()
		out.TieRule = register.Test.TieRuleText()
		out.Digest = register.Test.Digest()
		out.Candidates = append([]scholarship.Candidate{}, register.Candidates...)
		for _, c := range register.Candidates {
			out.Statuses[c.ID] = string(c.Status(register.Test))
		}
		if err := register.Test.Validate(); err != nil {
			out.TestError = err.Error()
		} else {
			out.TestValid = true
			out.Ranking = register.RankList()
			out.Awards = scholarship.Awards(register.Test, out.Ranking)
			out.Summary = scholarship.Summarise(register.Test, out.Awards)
		}
		out.Enrollments = register.EnrollmentViews()
		out.Entries = append([]scholarship.Entry{}, register.Entries...)
		out.Totals = register.Totals()
		out.Problems = register.Problems()
	})
	if out.Awards == nil {
		out.Awards = []scholarship.Award{}
	}
	if out.Ranking.Ranked == nil {
		out.Ranking.Ranked = []scholarship.Ranked{}
		out.Ranking.TieGroups = []scholarship.TieGroup{}
		out.Ranking.Absent = []string{}
		out.Ranking.Incomplete = []string{}
		out.Ranking.Problems = []string{}
	}
	if out.Summary.Bands == nil {
		out.Summary.Bands = []scholarship.BandCount{}
		out.Summary.Unmatched = []string{}
	}
	writeJSON(w, http.StatusOK, out)
}

type explainResponse struct {
	Award  scholarship.Award `json:"award"`
	Text   string            `json:"text"`
	Name   string            `json:"name,omitempty"`
	Locked *lockedFee        `json:"locked,omitempty"`
}

type lockedFee struct {
	EnrollmentID string            `json:"enrollmentId"`
	EnrolledOn   scholarship.Date  `json:"enrolledOn"`
	Award        scholarship.Award `json:"award"`
	AgreedPaise  int64             `json:"agreedFeePaise"`
	Divergence   []string          `json:"divergence"`
}

// handleExplain answers "why is this child's fee what it is?".
//
// It returns two things where they differ: the award the candidate would get
// under today's configuration, and the award that was LOCKED when they
// enrolled. The locked one is the fee that was agreed. The current one is
// shown beside it so a centre can see what its own rule changes have done,
// never so that the agreed figure can be quietly replaced.
func (s *Server) handleExplain(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("candidateId"))
	if id == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("which candidate? pass candidateId"))
		return
	}
	var out explainResponse
	var failure error
	s.store.Read(func(register *scholarship.Register) {
		candidate, ok := register.Candidate(id)
		if !ok {
			failure = fmt.Errorf("no candidate with that identifier is on the register")
			return
		}
		if register.Centre.PublishNames {
			out.Name = candidate.Name
		}
		award, err := register.AwardFor(id)
		if err != nil {
			failure = err
			return
		}
		out.Award = award
		out.Text = award.ExplainText()
		for _, view := range register.EnrollmentViews() {
			if view.CandidateID == id && !view.Withdrawn {
				out.Locked = &lockedFee{
					EnrollmentID: view.ID,
					EnrolledOn:   view.EnrolledOn,
					Award:        view.Award,
					AgreedPaise:  view.AgreedPaise,
					Divergence:   view.Divergence,
				}
			}
		}
	})
	if failure != nil {
		writeError(w, http.StatusBadRequest, failure)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMeritCSV(w http.ResponseWriter, r *http.Request) {
	withNames := r.URL.Query().Get("names") == "1"
	name := "merit-list.csv"
	if withNames {
		name = "merit-list-with-names.csv"
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the operator downloads it again.
	s.store.Read(func(register *scholarship.Register) {
		_ = scholarship.WriteMeritCSV(w, register, withNames)
	})
}

func (s *Server) handleLedgerCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="fee-ledger.csv"`)
	s.store.Read(func(register *scholarship.Register) {
		_ = scholarship.WriteLedgerCSV(w, register)
	})
}

// ---------- writes ----------

func (s *Server) handlePutCentre(w http.ResponseWriter, r *http.Request) {
	var in scholarship.Centre
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *scholarship.Register) error {
		register.Centre = in
		register.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// testRequest takes the fee and the waivers as the strings a person typed, so
// they are parsed into integers once, here, with a clear error — rather than
// arriving as a JSON number that has already been through a float.
type testRequest struct {
	Name          string                   `json:"name"`
	HeldOn        scholarship.Date         `json:"heldOn"`
	Course        string                   `json:"course"`
	FeeNote       string                   `json:"feeNote"`
	FullFeeRupees string                   `json:"fullFeeRupees"`
	Sections      []scholarship.Section    `json:"sections"`
	Bands         []bandRequest            `json:"bands"`
	TieBreakers   []scholarship.TieBreaker `json:"tieBreakers"`
	ResidualTie   scholarship.ResidualTie  `json:"residualTie"`
}

type bandRequest struct {
	Label         string `json:"label"`
	FromRank      int    `json:"fromRank"`
	ToRank        int    `json:"toRank"`
	WaiverPercent string `json:"waiverPercent"`
}

func (s *Server) handlePutTest(w http.ResponseWriter, r *http.Request) {
	var in testRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	fee, err := scholarship.ParseRupees(in.FullFeeRupees)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("full course fee: %w", err))
		return
	}
	config := scholarship.TestConfig{
		Name:        in.Name,
		HeldOn:      in.HeldOn,
		Course:      in.Course,
		FeeNote:     in.FeeNote,
		FeePaise:    fee,
		Sections:    in.Sections,
		TieBreakers: in.TieBreakers,
		ResidualTie: in.ResidualTie,
	}
	for _, b := range in.Bands {
		bp, err := scholarship.ParsePercentToBasisPoints(b.WaiverPercent)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("band %q: %w", strings.TrimSpace(b.Label), err))
			return
		}
		config.Bands = append(config.Bands, scholarship.Band{
			Label: b.Label, FromRank: b.FromRank, ToRank: b.ToRank, WaiverBP: bp,
		})
	}
	if err := s.store.Write(func(register *scholarship.Register) error {
		return register.SetTest(config)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handlePutCandidate(w http.ResponseWriter, r *http.Request) {
	var in scholarship.Candidate
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved scholarship.Candidate
	if err := s.store.Write(func(register *scholarship.Register) error {
		var err error
		saved, err = register.PutCandidate(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteCandidate(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(register *scholarship.Register) error {
		return register.RemoveCandidate(id)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	var in scholarship.EnrollRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved scholarship.Entry
	if err := s.store.Write(func(register *scholarship.Register) error {
		var err error
		saved, err = register.Enroll(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// paymentRequest takes the amount as the string a person typed, for the same
// reason the fee does.
type paymentRequest struct {
	EnrollmentID string           `json:"enrollmentId"`
	AmountRupees string           `json:"amountRupees"`
	PaidOn       scholarship.Date `json:"paidOn"`
	Method       string           `json:"method"`
	ReceiptNo    string           `json:"receiptNo"`
	By           string           `json:"by"`
	Supersedes   int              `json:"supersedes"`
	Reason       string           `json:"reason"`
}

func (s *Server) handlePayment(w http.ResponseWriter, r *http.Request) {
	var in paymentRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	amount, err := scholarship.ParseRupees(in.AmountRupees)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("amount received: %w", err))
		return
	}
	var saved scholarship.Entry
	if err := s.store.Write(func(register *scholarship.Register) error {
		var err error
		saved, err = register.RecordPayment(scholarship.PaymentRequest{
			EnrollmentID: in.EnrollmentID,
			AmountPaise:  amount,
			PaidOn:       in.PaidOn,
			Method:       in.Method,
			ReceiptNo:    in.ReceiptNo,
			By:           in.By,
			Supersedes:   in.Supersedes,
			Reason:       in.Reason,
		})
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleWithdraw(w http.ResponseWriter, r *http.Request) {
	var in scholarship.WithdrawRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved scholarship.Entry
	if err := s.store.Write(func(register *scholarship.Register) error {
		var err error
		saved, err = register.Withdraw(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
