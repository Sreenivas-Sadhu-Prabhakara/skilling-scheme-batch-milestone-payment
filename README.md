# Skilling-Scheme Batch Milestone &amp; Payment Reconciler

A free, single-binary tool for skilling providers and Project Implementing Agencies running government-funded batches in India. It keeps the provider's own record of the evidence each batch has generated and every rupee that has arrived against it, and answers the question nobody can answer from a folder of PDFs: **which tranche is stuck, and on which missing document.**

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file.

> **This tool is not SDMS, and it is not connected to anything.**
> It does not talk to the Skill India Digital Hub / SDMS, to any state skill-mission MIS, or to any other portal. It holds no portal credentials and makes **no outbound network call of any kind**. It maintains your **own parallel record**. **The portal remains the system of record** for what has actually been uploaded, approved and released — and nothing here is ever shown as uploaded or approved on a portal, only as what you recorded.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, offline-first tools for micro and small businesses.
Explainer: <https://sreenivas-sadhu-prabhakara.github.io/skilling-scheme-batch-milestone-payment/>

## What it does

It reconciles two things that live in different places and are never compared line by line: the **evidence a batch has generated** and the **money that has actually arrived**.

- **It names the blocking document.** For every tranche it checks the evidence you hold against the trainees on the roster who have not dropped out, and produces a sentence you can act on — not "evidence incomplete" but *"Placement proof is missing for 3 of 11 trainees (t04, t07, t09)"*.
- **It computes expected against received, per tranche.** Expected = your sanctioned cost per trainee × the tranche's share × the population that tranche is paid on. Received is derived by replaying your payment register. The difference is the outstanding figure.
- **It surfaces anomalies instead of absorbing them** — money received against a tranche whose evidence is incomplete; certification or placement evidence recorded against a trainee who dropped out; receipts nobody attributed to a tranche; recoveries that take a tranche below nought.
- **It refuses to let a gap look like a clean bill of health.** A batch with no scheme profile reports *"no scheme profile — nothing can be computed"*, never *"nothing due"*. A tranche whose share you have not entered reports *"share not entered"*, never nought. An expected total that includes tranches paid on still-empty populations is labelled a **floor**, not the batch's worth. An empty portfolio says, in those words, that an empty file is not a clean bill of health.

## Who it's for

Project Implementing Agencies, training partners and skilling providers in **India** running government-funded batches — under **PMKVY / Skill India** or under a **state skill mission**. The operators where the person chasing the tranche is also the person running the centre.

## The named rules it implements

**None, and that is the point.** PMKVY, Skill India and SDMS are real names and they are used as such. Every *figure* is yours to enter and to attribute, because tranche splits and milestone definitions are scheme parameters, not constants: they differ by PMKVY edition, by component, by qualification type and by state mission, and they have been revised across editions.

| Parameter | What this tool ships | Where it comes from |
|---|---|---|
| Tranche share (% of sanctioned cost released at a milestone) | **Nothing.** Unset and unconfirmed. | Your sanction order, PIA agreement, or the scheme guidelines applicable to your batch. |
| Milestone names and ordering | A **structure** only — training, assessment and certification, placement — editable, renameable, deletable. | Yours, to match your scheme. |
| Which evidence a tranche needs | A starting checklist of ordinary training-centre paperwork, all editable. | Your funder's own requirement list. |
| The population a tranche is paid on | Five choices — sanctioned, enrolled, active, certified, placed. Never applied silently. | Your scheme document. |
| Sanctioned cost per trainee | **Nothing.** You type it in and name the document. | Your sanction order. |
| Minimum attendance, what counts as placement, how long a placement must hold | **Nothing, deliberately.** | Your scheme. |

Every share and the sanctioned cost carry a *"I have checked this against the document named above"* tick. **While any figure a batch rests on is unticked, the reconciliation is stamped DRAFT** on screen and in the first lines of every sheet it writes, naming which figures are unconfirmed. All scheme parameters live in exactly one file: [`internal/batches/scheme.go`](internal/batches/scheme.go). **Check current guidelines.**

## Install and run

One binary, nothing outside the Go standard library. Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o skilling-scheme-batch-milestone-payment .
./skilling-scheme-batch-milestone-payment

# or run it straight from the source directory
go run .

# choose a different port or data file
./skilling-scheme-batch-milestone-payment -addr 127.0.0.1:8137 -data ~/batches.json

# run the tests
go test ./...
```

Then open <http://127.0.0.1:8080/>. It binds to the loopback address, so it is not reachable from your network unless you deliberately change `-addr`.

Start under **Scheme profiles**: pick a template, type in the tranche shares from your own sanction order, name the document each came from, and tick the confirmations. Then add a batch, its roster, and the evidence you already hold.

## The two registers are append-only

Evidence and payments are a record, not a spreadsheet. There is **no edit path and no delete path** — the API routes are POST only, by design.

- A **correction is a new line** naming the line it supersedes and saying why; a **withdrawal** is the same with *withdraw* ticked. Both stay visible, the superseded line struck through.
- A line can be superseded **once**. Two corrections to the same line are refused.
- **No balance is stored anywhere.** Every total is derived by replaying the register, every time it is shown.
- **Recording time and the date on the document are separate fields.** The date on the sheet is yours to type; the moment the line was written is stamped by the tool and cannot be set by a caller, so a line cannot be back-dated.

## Money

Every amount is an `int64` count of **paise** — never a float. A tranche share is held in **basis points** (hundredths of a per cent, so 16.67% is 1667). Rounding is **half away from zero**, stated and tested. The share is applied to the per-trainee cost *before* it is multiplied by the population, so the per-trainee tranche figure is the one that rounds. A third decimal place on an amount is refused rather than rounded away.

## What it stores, and who can read it

One JSON file at the path given by `-data`, printed at startup and shown in the interface. It is written with **owner-only permissions (0600)** and replaced atomically, so an interrupted write cannot corrupt what you already had. Back it up by copying that one file; delete it by deleting that one file.

**Trainee identifiers are personal data.** Use your own roll numbers — the tool asks for an id, not an Aadhaar number. Whatever you type stays in that one file on that one machine, readable by the account that owns it and nobody else, and **never appears in a log line or in the name of a file the tool writes**. **No document is ever copied into the tool**: each evidence line holds a *reference* to where the paper is kept, in your own words.

A data file that will not parse is a **hard failure**, not an empty register — a tool that started again from nothing, having been handed a register it could not read, would fail in a way that looks exactly like a clean start.

## Sheets it writes

Four CSV exports: a batch reconciliation, the evidence register, the payment register, and a portfolio line per batch. **Every layout is this tool's own working layout, not a prescribed form.** No claim format, utilisation certificate layout or MIS upload template from any scheme is reproduced here and none is implied — the column order is one this tool invented because something had to come first. The layouts live in exactly one file, [`internal/batches/csv.go`](internal/batches/csv.go), and every sheet carries that statement in its own first lines. Check whatever your funder actually prescribes before you submit anything.

## Scope and accuracy — what it does NOT do

- It is **not connected to SDMS, the Skill India Digital Hub or any state skill-mission MIS**, and never will be from here. It uploads nothing, downloads nothing and checks nothing against a portal.
- It **never shows a milestone as uploaded or approved on a portal.** The evidence kind *"your own note that you uploaded this to the portal"* is exactly that — a note you wrote, which this tool cannot verify.
- It asserts **no tranche percentage, no minimum attendance, no placement definition, no timeline and no guideline number.**
- It does **not** decide whether evidence is *acceptable* to your funder. It records whether you hold a document of that kind, nothing more.
- Per-trainee requirements are checked against the trainees on the roster **who have not dropped out** — this tool's convention, stated so you can judge it. The tranche *amount* is computed on whichever population you chose.
- Sanctioned cost is **per trainee**. If your order states a project total, divide it by the sanctioned seat count and check the result against the order.
- It knows only what you typed into it. A document you hold but did not record cannot appear; a receipt you did not enter is not missing money, it is a missing line.
- It makes nobody compliant, certified or eligible, it submits nothing on your behalf, and **it is not advice.** Confirm every share, cost, milestone and evidence requirement against the sanction order, PIA agreement, scheme guidelines and state mission instructions that govern your own batch.

## Licence

MIT — see [LICENSE](LICENSE).
