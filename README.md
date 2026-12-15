# Scholarship Test to Fee Waiver &amp; Enrolment Engine

A free, single-binary tool for a coaching centre that runs a **scholarship-cum-admission test**: configure the paper and the rank bands, key in the marks, rank the candidates under a tie rule written down **before** the test, assign each band's fee waiver, and convert a scorer into an enrolment **with the agreed fee locked onto the record**.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. It makes no outbound network call of any kind.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses.

## What it does

A branded scholarship test is how a test-prep centre fills a batch: sit the test, take a rank, get a slab of the fee waived. The money is real and it is assigned to children, so three things decide whether the exercise is fair or just fast.

**The agreed fee is locked at enrolment, not recomputed from live settings.** When a candidate is enrolled, the whole decision — score, rank, tie note, band, waiver percentage, full fee, waiver, amount payable, and the version and fingerprint of the rulebook that produced them — is snapshotted onto an append-only entry. Nothing ever recomputes it. Change your rank bands in March and April's candidates are offered the new slabs; January's family still owes exactly what it agreed to, to the paisa. The tool shows you, side by side, what the same candidate would be offered today — and does not act on it.

**Ties at a band boundary are resolved by a rule you publish, not by a sort.** With two hundred candidates on a two-hundred-mark paper, ties are certain and some of them will straddle a cut-off. You configure an ordered list of tie-breakers — higher mark in a named section, fewer wrong answers, earlier hand-in, older or younger candidate — and one rule for candidates still exactly level after all of them: they share the **highest** rank the group could take (a boundary tie goes to the better band) or the **lowest** (it goes to the lower band). Either way both candidates get the *same* answer, and the rule is printed in the interface in words you can put on a notice board. There is no third option, and in particular there is no "whatever order the papers were keyed in".

**The band configuration is validated, not trusted.** Overlapping bands, a gap between bands, a band covering rank 0 or a negative rank, a waiver over 100 per cent, two bands under one label — each is refused at the moment you save, with a reason naming the rank where it goes wrong. A candidate whose rank falls in **no** configured band reports `no band matches`, loudly, everywhere — never a nought-per-cent waiver presented as if it were a decision somebody made.

Around those three: a candidate register, per-section mark entry, an append-only fee ledger with receipts and corrections, and a printable explanation of every waiver.

### Every waiver decision shows its basis

The tool has to make a waiver explainable to the student, not only to the centre. Every decision carries its own reasoning:

```
Roll number SCH-0007                                       ₹9,625.00 payable

- Scored 173 out of 200 in Shikhar Scholarship cum Admission Test 2027, held on 2026-11-15.
- Placed at rank 7 of 124 candidates on the merit list.
- Level on 173 marks with SCH-0041 after every configured tie-breaker, so they share
  rank 7 — candidates still level share the highest rank the group could take, so a tie
  across a band boundary puts all of them in the higher band.
- Rank 7 is in band "Band A" (ranks 1–10), which carries a waiver of 75% of the course fee.
- Full course fee ₹38,500.00 − waiver ₹28,875.00 = ₹9,625.00 payable.
- The waiver is rounded half-up to the nearest paisa, and the payable fee is the full fee
  minus that waiver — so waiver plus payable always equals the full fee exactly, to the
  paisa. Half-up rounds in the student's favour.
- Decided under test configuration version 3 (fingerprint a2440bad03f899a7).
```

### The register is append-only

Enrolments and fee receipts are a record, not a spreadsheet. There is no edit path and no delete path. A mistake is corrected by a **new** entry that names the one it supersedes and says why; both stay in the file and both are shown, the superseded one struck through. What is owed is worked out by replaying the entries every time it is read — there is no stored running total to drift away from them. Every entry carries two separate, clearly-labelled dates: when the tool was told (not editable) and the day the operator says it happened.

## Who it's for

Test-prep coaching centres running acquisition tests: the ones who advertise a scholarship test, sit two hundred children on a Sunday, and have to turn marks into ranks, ranks into waiver slabs and slabs into enrolments inside a week. Single-branch centres with no admissions software, where the person running the test is also the person teaching the batch.

## The named rules it implements

There is no statute behind a coaching centre's scholarship slabs. **The rules this tool enforces are the centre's own**, and the tool's job is to hold them to their own rules rather than to assert anybody else's.

| Rule the tool implements | Where it comes from |
| --- | --- |
| The agreed fee is snapshotted at enrolment and never recomputed from current settings | This tool's own guarantee. A fee a family agreed to is a record. |
| Rank bands must be contiguous from rank 1, must not overlap, must not cover rank 0 or below, and must carry a waiver between 0% and 100% | This tool's own validation, refused at configuration time |
| A rank in no configured band reports "no band matches" and cannot be enrolled | This tool's own rule |
| Candidates still level after every configured tie-breaker share one rank, and so share one band and one fee | The centre's choice of `share-best-rank` or `share-worst-rank`, published in the interface |
| A waiver is rounded **half-up** to the nearest paisa; the payable fee is the remainder, so the two always sum to the full fee | This tool's own stated rounding |
| Enrolments and receipts are append-only; corrections are new entries that supersede and give a reason; balances are derived by replay | This tool's own rule |
| A paper with any section un-keyed is not ranked at all | This tool's own rule — a partial total would rank below where it belongs and cost the child a band |

**No fee, slab, percentage, threshold or deadline is shipped with this tool.** The course fee is yours. The bands are yours. The waiver percentages are yours. The tie rule is yours. The starting configuration carries placeholder band labels and a nought fee precisely so that nothing can be mistaken for a recommendation.

**This tool is not a regulated instrument and makes nobody eligible for anything.** It records what a centre decided and shows the reasoning behind it. Coaching centres in some states are subject to registration and fee-disclosure rules that vary by state and change; check your own state's requirements, and the Central Consumer Protection Authority's guidelines on advertising by coaching centres before you publish rank or result claims. This tool makes no claim about any of that and files nothing with anybody.

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o scholarship-test-fee-waiver-enrollment .
./scholarship-test-fee-waiver-enrollment

# or run it straight from the source directory
go run .

# choose a different port or data file
./scholarship-test-fee-waiver-enrollment -addr 127.0.0.1:8137 -data ~/scholarship-2027.json
```

Then open <http://127.0.0.1:8080/>.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only, so the tool is not reachable from your network. |
| `-data` | `./scholarship-test-fee-waiver-enrollment-data.json` | Path to the local data file. |

Run the tests with `go test ./...`.

Start under **Test setup**: your centre's name, the paper's sections and their marks, the full course fee, the rank bands and their waivers, and the tie rule. Save it — the tool will refuse the band set and tell you why if it has a gap, an overlap or a waiver over 100 per cent. Then key in candidates and marks, look at **Merit list &amp; waivers**, and enrol from there.

## Where your data is stored, and who can read it

In the single JSON file named by `-data`, printed when the tool starts and shown in the interface. It holds candidates' names, classes, dates of birth, guardians' contact numbers and marks, and the fees agreed with their families.

**These are children.** The file is written with **owner-only permissions (0600)**: it can be read by the user account that runs the tool, and by anybody with administrator access to that machine or to its backups — nobody else. There is no account, no login and no second user inside the tool, so access control *is* the file's permissions and the machine's. Put it on a machine the office controls, and treat a backup copy of it as the same data.

It is written atomically — to a temporary file in the same directory, then renamed into place — so an interrupted write cannot corrupt what you already had. Back it up by copying that one file.

- **Names are off by default.** Every list, merit sheet and explanation shows roll numbers until somebody deliberately turns names on under **Data &amp; privacy**. A merit list is the sheet in a coaching centre most likely to be photographed and forwarded.
- **No candidate identifier appears in a file name.** Exports are `merit-list.csv`, `merit-list-with-names.csv` and `fee-ledger.csv`, always.
- **Nothing about a candidate is ever logged.** The tool's entire output is four startup lines: the address, the data file path, and that it is offline.
- **No outbound network call of any kind.** No account, no telemetry, no analytics, no update check, no third-party script or font. The interface is embedded in the binary and the tool binds to the loopback address.

## Scope and accuracy — what it does *not* do

- **It does not set, print or mark a paper**, and holds no question bank. Marks are keyed in from your own marked papers or OMR sheets. There is no answer-key scorer: key in the net mark per section.
- **It does not send anything to anybody.** No SMS, no WhatsApp, no email, no call-list export.
- **It does not decide what a waiver should be.** It holds the bands you set, checks them for contradictions, and applies them the same way every time.
- **It does not claim to be tamper-evident.** The rulebook fingerprint is a plain SHA-256 of the rules that decide a fee, there so you can tell two rulebooks apart at a glance. It says nothing about whether the data file has been edited by hand, and this tool does not pretend otherwise. If somebody with write access to the file edits it, the tool will tell you about contradictions it can see — a payment against an enrolment that is not there, a correction pointing at nothing — and nothing more.
- **It is a single-machine tool.** Two people cannot use it at once from two computers, and two copies of the file cannot be merged. Run it on one machine.
- **It knows only what you typed in.** A candidate you did not add cannot appear, and a mark typed wrongly stays wrong until it is re-keyed — at which point the tool flags every enrolment that was priced on the old figure and leaves the agreed fee alone until you correct it deliberately.
- **It is not legal, financial or regulatory advice**, it files nothing, and it makes nobody eligible, certified or compliant.

## Licence

MIT. See [LICENSE](LICENSE).
