/* Skilling-scheme batch milestone & payment reconciler — local interface.
   No dependencies, no build step, no outbound request. Everything talks to the
   binary that served this page, on the same loopback address.

   Amounts arrive from the API as whole paise (integers) and are formatted here
   for display only. Nothing in this file does arithmetic on money: the engine
   in Go owns every figure, so there is one authority on what a number is and a
   second one only on how it looks. */
(function () {
  "use strict";

  var $ = function (id) { return document.getElementById(id); };
  var state = null;          // GET /api/state
  var view = null;           // GET /api/batch
  var portfolio = null;      // GET /api/portfolio
  var currentBatch = "";
  var editingProfile = null; // the profile object being edited
  var flashTimer = null;

  /* ---------- plumbing ---------- */

  function api(method, path, body) {
    var opts = { method: method, headers: { "Accept": "application/json" } };
    if (body !== undefined) {
      opts.headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(body);
    }
    return fetch(path, opts).then(function (res) {
      return res.text().then(function (text) {
        var payload = null;
        if (text) { try { payload = JSON.parse(text); } catch (e) { payload = null; } }
        if (!res.ok) {
          throw new Error((payload && payload.error) || ("the tool returned " + res.status));
        }
        return payload;
      });
    });
  }

  function flash(message, bad) {
    var el = $("flash");
    el.textContent = message;
    el.classList.toggle("bad", !!bad);
    el.hidden = false;
    if (flashTimer) { clearTimeout(flashTimer); }
    flashTimer = setTimeout(function () { el.hidden = true; }, bad ? 12000 : 6000);
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), true); }

  function text(tag, value, className) {
    var el = document.createElement(tag);
    el.textContent = value == null ? "" : String(value);
    if (className) { el.className = className; }
    return el;
  }

  function clear(el) { while (el.firstChild) { el.removeChild(el.firstChild); } }

  /* Indian grouping: the first separator after three digits, every two after
     that. Paise in, rupees out. */
  function rupees(paise) {
    if (paise == null) { return ""; }
    var sign = paise < 0 ? "-" : "";
    var v = Math.abs(paise);
    var whole = String(Math.floor(v / 100));
    var frac = String(v % 100).padStart(2, "0");
    var grouped = whole;
    if (whole.length > 3) {
      var head = whole.slice(0, whole.length - 3), tail = whole.slice(whole.length - 3), parts = [];
      while (head.length > 2) { parts.unshift(head.slice(head.length - 2)); head = head.slice(0, head.length - 2); }
      if (head) { parts.unshift(head); }
      grouped = parts.join(",") + "," + tail;
    }
    return sign + "₹" + grouped + "." + frac;
  }

  function option(value, label, selected) {
    var o = document.createElement("option");
    o.value = value;
    o.textContent = label;
    if (selected) { o.selected = true; }
    return o;
  }

  function fillSelect(el, items, selected, blankLabel) {
    clear(el);
    if (blankLabel !== undefined) { el.appendChild(option("", blankLabel, !selected)); }
    items.forEach(function (item) { el.appendChild(option(item.value, item.label, item.value === selected)); });
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll(".tabs button"));
  tabs.forEach(function (button) {
    button.addEventListener("click", function () {
      tabs.forEach(function (other) {
        var on = other === button;
        other.setAttribute("aria-pressed", on ? "true" : "false");
        $("panel-" + other.dataset.tab).hidden = !on;
      });
    });
  });

  /* ---------- loading ---------- */

  function asOf() { return $("asof").value || ""; }
  function query(extra) {
    var parts = [];
    if (asOf()) { parts.push("asOf=" + encodeURIComponent(asOf())); }
    if (extra) { parts.push(extra); }
    return parts.length ? "?" + parts.join("&") : "";
  }

  function loadState() {
    return api("GET", "/api/state").then(function (payload) {
      state = payload;
      // The topbar shows the file name only — a full path wraps the sticky
      // bar onto two lines and pushes the page down. The whole path is in the
      // tooltip and spelled out under Data & provider.
      var fileTag = $("data-file");
      fileTag.textContent = payload.dataFile.split("/").pop();
      fileTag.title = payload.dataFile;
      $("data-note").textContent = "This register lives in one plain JSON file at " + payload.dataFile +
        ". It is written with owner-only permissions and replaced atomically, so an interrupted write cannot corrupt what you already had. " +
        payload.notice;
      if (!$("asof").value) { $("asof").value = payload.today; }
      renderProfileNotices();
      renderBatchPicker();
      renderProfilePicker();
      renderCatalogue();
      renderProviderForm();
      renderBatchForm();
      renderPaymentTrancheSelect();
      renderEvidenceSelects();
    });
  }

  /* A saved profile that came from a since-corrected default. The tool never
     changes it; it names it, the date the rule changed and the batches on it,
     and offers the corrected profile as one action. */
  function renderProfileNotices() {
    var host = $("profile-notices");
    clear(host);
    (state.profileNotices || []).forEach(function (n) {
      var box = text("div", "", "hardnotice");
      box.setAttribute("role", "status");
      box.appendChild(text("strong", "Saved scheme profile out of date since " + n.since + ": " + n.profileName));
      box.appendChild(text("p", n.message));
      if (n.batches.length) {
        box.appendChild(text("p", "Batches still on it: " + n.batches.join(", ") + "."));
      }
      if (n.canAdopt) {
        var btn = text("button", n.adoptLabel, "btn");
        btn.type = "button";
        btn.addEventListener("click", function () {
          api("POST", "/api/profile/default?id=" + encodeURIComponent(n.canAdopt)).then(function (saved) {
            flash("Scheme profile “" + saved.name + "” added. Its shares are pre-filled from the guidelines and still need your tick. Move each PMKVY 4.0 batch to it under Batch.");
            return reload();
          }).catch(fail);
        });
        box.appendChild(btn);
      }
      host.appendChild(box);
    });
  }

  function loadPortfolio() {
    return api("GET", "/api/portfolio" + query()).then(function (payload) {
      portfolio = payload;
      renderPortfolio();
    });
  }

  function loadBatch() {
    if (!currentBatch) {
      view = null;
      renderReconciliation();
      renderEvidenceTable();
      renderPaymentTable();
      renderRoster();
      return Promise.resolve();
    }
    return api("GET", "/api/batch" + query("id=" + encodeURIComponent(currentBatch))).then(function (payload) {
      view = payload;
      renderReconciliation();
      renderEvidenceTable();
      renderPaymentTable();
      renderRoster();
      renderBatchForm();
      renderEvidenceSelects();
      renderPaymentTrancheSelect();
      renderExportLinks();
    });
  }

  function reload() {
    return loadState().then(loadPortfolio).then(loadBatch).catch(fail);
  }

  /* ---------- batch picker ---------- */

  function renderBatchPicker() {
    var items = state.batches.map(function (b) { return { value: b.id, label: b.name + " (" + b.id + ")" }; });
    if (!currentBatch && items.length) { currentBatch = items[0].value; }
    if (currentBatch && !items.some(function (i) { return i.value === currentBatch; })) {
      currentBatch = items.length ? items[0].value : "";
    }
    fillSelect($("batch"), items, currentBatch, items.length ? undefined : "— no batches yet —");
    renderExportLinks();
  }

  $("batch").addEventListener("change", function () {
    currentBatch = $("batch").value;
    loadBatch().catch(fail);
  });
  $("asof").addEventListener("change", function () {
    loadPortfolio().then(loadBatch).catch(fail);
  });

  function renderExportLinks() {
    var batchQuery = query("id=" + encodeURIComponent(currentBatch));
    var links = {
      "pf-export": "/api/portfolio.csv" + query(),
      "dx-portfolio": "/api/portfolio.csv" + query(),
      "rc-export": "/api/reconciliation.csv" + batchQuery,
      "dx-recon": "/api/reconciliation.csv" + batchQuery,
      "ev-export": "/api/evidence.csv?id=" + encodeURIComponent(currentBatch),
      "dx-evidence": "/api/evidence.csv?id=" + encodeURIComponent(currentBatch),
      "pay-export": "/api/payments.csv?id=" + encodeURIComponent(currentBatch),
      "dx-payments": "/api/payments.csv?id=" + encodeURIComponent(currentBatch)
    };
    Object.keys(links).forEach(function (id) {
      var el = $(id);
      if (!el) { return; }
      el.href = links[id];
      var needsBatch = id !== "pf-export" && id !== "dx-portfolio";
      el.setAttribute("aria-disabled", needsBatch && !currentBatch ? "true" : "false");
    });
  }

  /* ---------- portfolio ---------- */

  function renderPortfolio() {
    var counts = portfolio.counts;
    var strip = $("pf-counts");
    clear(strip);
    [
      { label: "batches", value: counts.batches },
      { label: "blockers", value: counts.blockers, cls: counts.blockers ? "bad" : "" },
      { label: "anomalies", value: counts.anomalies, cls: counts.anomalies ? "bad" : "" },
      { label: "batches with a stuck tranche", value: counts.stuck, cls: counts.stuck ? "warn" : "" },
      { label: "draft (unconfirmed figures)", value: counts.draft, cls: counts.draft ? "warn" : "" }
    ].forEach(function (c) {
      var box = text("div", "", "c" + (c.cls ? " " + c.cls : ""));
      box.appendChild(text("b", c.value));
      box.appendChild(document.createTextNode(c.label));
      strip.appendChild(box);
    });

    var notes = $("pf-notes");
    clear(notes);
    (counts.notes || []).forEach(function (note) {
      var box = text("div", "", "problem warning");
      box.appendChild(text("span", "read this", "sev"));
      box.appendChild(document.createTextNode(note));
      notes.appendChild(box);
    });

    var body = $("pf-table").tBodies[0];
    clear(body);
    portfolio.batches.forEach(function (rec) {
      var row = document.createElement("tr");
      var nameCell = document.createElement("td");
      var link = text("button", rec.batchName || rec.batchId, "linkish");
      link.type = "button";
      link.addEventListener("click", function () {
        currentBatch = rec.batchId;
        $("batch").value = rec.batchId;
        tabs.forEach(function (b) {
          var on = b.dataset.tab === "reconcile";
          b.setAttribute("aria-pressed", on ? "true" : "false");
          $("panel-" + b.dataset.tab).hidden = !on;
        });
        loadBatch().catch(fail);
      });
      nameCell.appendChild(link);
      if (rec.draft) { nameCell.appendChild(document.createTextNode(" ")); nameCell.appendChild(text("span", "DRAFT", "chip no")); }
      row.appendChild(nameCell);
      row.appendChild(text("td", rec.hasProfile ? rec.profileName : "— none —"));
      row.appendChild(text("td", rec.expectedComputable ? rupees(rec.expectedTotal) : "not computable", "num"));
      row.appendChild(text("td", rupees(rec.receivedTotal), "num"));
      row.appendChild(text("td", rec.expectedComputable ? rupees(rec.outstandingTotal) : "not computable", "num"));
      row.appendChild(text("td", rec.stuckOn || "nothing flagged by this tool's checks", "wrapcell"));
      body.appendChild(row);
    });
    $("pf-table").hidden = portfolio.batches.length === 0;
    $("pf-empty").hidden = portfolio.batches.length !== 0;
  }

  /* ---------- reconciliation ---------- */

  function renderReconciliation() {
    ["rc-stamp", "rc-problems", "rc-headline", "rc-population", "rc-detail", "rc-totals"].forEach(function (id) { clear($(id)); });
    var body = $("rc-table").tBodies[0];
    clear(body);
    if (!view) {
      $("rc-table").hidden = true;
      $("rc-stamp").appendChild(text("p", "Pick a batch, or add one under Batches & trainees.", "empty"));
      return;
    }
    var rec = view.reconciliation;

    var stamp = text("div", "", "stamp " + (rec.draft ? "draft" : "final"));
    stamp.appendChild(text("span", rec.draft ? "DRAFT" : "FINAL ON THIS TOOL'S FIGURES", "big"));
    if (rec.draft) {
      stamp.appendChild(document.createTextNode("At least one figure this sheet rests on has not been confirmed against a scheme document. Do not submit anything from here until it has."));
      var list = document.createElement("ul");
      (rec.draftReasons || []).forEach(function (reason) { list.appendChild(text("li", reason)); });
      stamp.appendChild(list);
    } else {
      stamp.appendChild(document.createTextNode("Every figure has been confirmed against a document you named. This still says nothing about what any portal holds — the portal remains the system of record."));
    }
    $("rc-stamp").appendChild(stamp);

    var problems = $("rc-problems");
    if (!rec.problems || rec.problems.length === 0) {
      var clean = text("div", "", "problem clear");
      clean.appendChild(text("span", "no problems found", "sev"));
      clean.appendChild(document.createTextNode("None by the checks this tool runs — which are only the checks this tool runs, against only what you have recorded in it."));
      problems.appendChild(clean);
    } else {
      rec.problems.forEach(function (p) {
        var box = text("div", "", "problem " + p.severity);
        box.appendChild(text("span", p.severity, "sev"));
        box.appendChild(document.createTextNode(p.message));
        problems.appendChild(box);
      });
    }

    var headline = text("div", "", "headline" + (rec.stuckOn ? "" : " ok"));
    headline.appendChild(text("div", "Which tranche is stuck", "k"));
    headline.appendChild(text("div", rec.stuckOn || "Nothing is stuck on this tool's figures.", "v"));
    $("rc-headline").appendChild(headline);

    var pop = text("div", "", "pop");
    var p = rec.population;
    [["sanctioned", p.sanctioned], ["enrolled", p.enrolled], ["dropped out", p.droppedOut],
     ["active", p.active], ["certified", p.certified], ["placed", p.placed]].forEach(function (pair) {
      pop.appendChild(text("span", pair[1] + " " + pair[0]));
    });
    $("rc-population").appendChild(pop);

    if (!rec.hasProfile) {
      $("rc-table").hidden = true;
      return;
    }
    $("rc-table").hidden = false;

    rec.milestones.forEach(function (line) {
      var row = document.createElement("tr");
      row.appendChild(text("td", line.name));
      var shareCell = text("td", line.shareBasisPoints ? line.sharePercent : "not entered", "num");
      if (!line.shareConfirmed) { shareCell.appendChild(document.createTextNode(" ")); shareCell.appendChild(text("span", "unconfirmed", "chip no")); }
      row.appendChild(shareCell);
      row.appendChild(text("td", line.basisCount + " · " + line.basisLabel, "wrapcell"));
      row.appendChild(text("td", line.expectedKnown ? rupees(line.expected) : "not computable", "num"));
      row.appendChild(text("td", rupees(line.received), "num"));
      row.appendChild(text("td", line.expectedKnown ? rupees(line.outstanding) : "not computable", "num"));
      var statusCell = document.createElement("td");
      statusCell.appendChild(text("span", statusLabel(line.status), "chip s-" + line.status));
      row.appendChild(statusCell);
      body.appendChild(row);

      var card = text("div", "", "tranche");
      var head = document.createElement("h4");
      head.appendChild(document.createTextNode(line.name));
      head.appendChild(text("span", statusLabel(line.status), "chip s-" + line.status));
      card.appendChild(head);
      card.appendChild(text("p", line.diagnosis, "diag"));
      if (line.missing && line.missing.length) {
        card.appendChild(text("div", "Still missing", "src"));
        var missing = document.createElement("ul");
        missing.className = "missing";
        line.missing.forEach(function (m) {
          var label = m.perTrainee
            ? m.label + " — missing for " + (m.missingFor || []).length + " of " + m.of + " trainees: " + ((m.missingFor || []).join(", ") || "—")
            : m.label + " — no batch-level record";
          var li = text("li", label);
          if (m.note) { li.appendChild(text("div", m.note, "src")); }
          missing.appendChild(li);
        });
        card.appendChild(missing);
      }
      if (line.held && line.held.length) {
        card.appendChild(text("div", "Held", "src"));
        var held = document.createElement("ul");
        line.held.forEach(function (h) { held.appendChild(text("li", h)); });
        card.appendChild(held);
      }
      card.appendChild(text("div",
        "Share " + (line.shareBasisPoints ? line.sharePercent : "not entered") +
        (line.shareSource ? " · from: " + line.shareSource : " · no source named") +
        (line.shareConfirmed ? " · confirmed" : " · NOT CONFIRMED"), "src"));
      $("rc-detail").appendChild(card);
    });

    var totals = text("div", "", "totals");
    [["Expected", rec.expectedComputable ? rupees(rec.expectedTotal) : "not computable — a share or a cost has not been entered"],
     ["Received", rupees(rec.receivedTotal)],
     ["Of which not attributed to a tranche", rupees(rec.unattributed)],
     ["Outstanding", rec.expectedComputable ? rupees(rec.outstandingTotal) : "not computable"]].forEach(function (pair) {
      var row = text("div", "", "row");
      row.appendChild(text("span", pair[0]));
      var cls = "n";
      if (!rec.expectedComputable && /not computable/.test(pair[1])) { cls = "n na"; }
      else if (/^-/.test(pair[1])) { cls = "n neg"; }
      row.appendChild(text("span", pair[1], cls));
      totals.appendChild(row);
    });
    $("rc-totals").appendChild(totals);
  }

  function statusLabel(status) {
    var labels = {
      "share-not-set": "Share not entered",
      "blocked": "Stuck: evidence missing",
      "paid-without-evidence": "ANOMALY: received, evidence incomplete",
      "due": "Evidence complete, nothing received",
      "part-received": "Part received",
      "settled": "Settled",
      "over-received": "ANOMALY: received more than expected",
      "net-recovered": "ANOMALY: net recovered",
      "not-due-yet": "Nobody in the paying population yet"
    };
    return labels[status] || status;
  }

  /* ---------- evidence ---------- */

  function renderEvidenceSelects() {
    if (!state) { return; }
    fillSelect($("ev-kind"), state.evidenceCatalogue.map(function (d) {
      return { value: d.kind, label: d.label };
    }), $("ev-kind").value, "— pick a document kind —");
    var trainees = view && view.batch && view.batch.trainees ? view.batch.trainees : [];
    fillSelect($("ev-trainee"), trainees.map(function (t) {
      return { value: t.id, label: t.id + (t.name ? " — " + t.name : "") + (t.droppedOut ? " (dropped out)" : "") };
    }), "", "— batch level, no trainee —");
  }

  function renderEvidenceTable() {
    var body = $("ev-table").tBodies[0];
    clear(body);
    var rows = view ? view.evidence : [];
    rows.forEach(function (e) {
      var standing = view.standing[e.seq] === true;
      var row = document.createElement("tr");
      if (!standing) { row.className = "struck"; }
      row.appendChild(text("td", e.seq, "num"));
      var kindCell = text("td", (view.kindLabels[e.kind] || e.kind));
      if (e.supersedes) { kindCell.appendChild(text("div", "supersedes line " + e.supersedes + (e.reason ? " — " + e.reason : ""), "src")); }
      if (e.void) { kindCell.appendChild(text("div", "withdrawn", "src")); }
      row.appendChild(kindCell);
      row.appendChild(text("td", e.traineeId || "— batch —"));
      row.appendChild(text("td", e.assertedOn || "— no date on it —"));
      row.appendChild(text("td", (e.recordedAt || "").replace("T", " ").replace("Z", "")));
      row.appendChild(text("td", e.reference, "wrapcell"));
      var standingCell = document.createElement("td");
      standingCell.appendChild(text("span", standing ? "stands" : "superseded", "chip " + (standing ? "yes" : "no")));
      row.appendChild(standingCell);
      body.appendChild(row);
    });
    $("ev-table").hidden = rows.length === 0;
    $("ev-empty").hidden = rows.length !== 0;
  }

  $("ev-form").addEventListener("submit", function (event) {
    event.preventDefault();
    if (!currentBatch) { return fail(new Error("pick a batch first")); }
    var supersedes = parseInt($("ev-supersedes").value, 10);
    api("POST", "/api/evidence", {
      batchId: currentBatch,
      traineeId: $("ev-trainee").value,
      kind: $("ev-kind").value,
      reference: $("ev-ref").value,
      assertedOn: $("ev-date").value,
      recordedBy: $("ev-by").value,
      supersedes: isNaN(supersedes) ? 0 : supersedes,
      void: $("ev-void").checked,
      reason: $("ev-reason").value
    }).then(function (saved) {
      flash("Evidence line " + saved.seq + " appended. It cannot be edited or deleted; a correction is another line.");
      $("ev-supersedes").value = ""; $("ev-reason").value = ""; $("ev-void").checked = false;
      $("ev-correction").open = false;
      return loadBatch().then(loadPortfolio);
    }).catch(fail);
  });

  /* ---------- payments ---------- */

  function renderPaymentTrancheSelect() {
    if (!view || !view.reconciliation || !view.reconciliation.hasProfile) {
      fillSelect($("pay-milestone"), [], "", "— no scheme profile: this receipt can only be unattributed —");
      return;
    }
    fillSelect($("pay-milestone"), view.reconciliation.milestones.map(function (m) {
      return { value: m.id, label: m.name };
    }), $("pay-milestone").value, "— cannot attribute it yet —");
  }

  function renderPaymentTable() {
    var body = $("pay-table").tBodies[0];
    clear(body);
    var rows = view ? view.payments : [];
    rows.forEach(function (p) {
      var standing = view.standing[p.seq] === true;
      var row = document.createElement("tr");
      if (!standing) { row.className = "struck"; }
      row.appendChild(text("td", p.seq, "num"));
      var trancheCell = text("td", p.milestoneId || "— not attributed —");
      if (p.supersedes) { trancheCell.appendChild(text("div", "supersedes line " + p.supersedes + (p.reason ? " — " + p.reason : ""), "src")); }
      if (p.void) { trancheCell.appendChild(text("div", "withdrawn", "src")); }
      row.appendChild(trancheCell);
      row.appendChild(text("td", rupees(p.amount), "num" + (p.amount < 0 ? " neg" : "")));
      row.appendChild(text("td", p.assertedOn || "— no value date —"));
      row.appendChild(text("td", (p.recordedAt || "").replace("T", " ").replace("Z", "")));
      row.appendChild(text("td", p.reference, "wrapcell"));
      var standingCell = document.createElement("td");
      standingCell.appendChild(text("span", standing ? "stands" : "superseded", "chip " + (standing ? "yes" : "no")));
      row.appendChild(standingCell);
      body.appendChild(row);
    });
    $("pay-table").hidden = rows.length === 0;
    $("pay-empty").hidden = rows.length !== 0;
  }

  $("pay-form").addEventListener("submit", function (event) {
    event.preventDefault();
    if (!currentBatch) { return fail(new Error("pick a batch first")); }
    var supersedes = parseInt($("pay-supersedes").value, 10);
    api("POST", "/api/payment", {
      batchId: currentBatch,
      milestoneId: $("pay-milestone").value,
      amount: $("pay-amount").value,
      reference: $("pay-ref").value,
      assertedOn: $("pay-date").value,
      recordedBy: $("pay-by").value,
      supersedes: isNaN(supersedes) ? 0 : supersedes,
      void: $("pay-void").checked,
      reason: $("pay-reason").value
    }).then(function (saved) {
      flash("Payment line " + saved.seq + " appended. Balances are derived by replaying the register, so every total has moved.");
      $("pay-amount").value = ""; $("pay-ref").value = "";
      $("pay-supersedes").value = ""; $("pay-reason").value = ""; $("pay-void").checked = false;
      $("pay-correction").open = false;
      return loadBatch().then(loadPortfolio);
    }).catch(fail);
  });

  /* ---------- batches & roster ---------- */

  function renderBatchForm() {
    if (!state) { return; }
    fillSelect($("b-profile"), state.profiles.map(function (p) {
      return { value: p.id, label: p.name };
    }), view && view.batch ? view.batch.profileId : "", "— none (cannot be reconciled) —");
    var b = view && view.batch && view.batch.id ? view.batch : null;
    $("b-id").value = b ? b.id : "";
    $("b-name").value = b ? b.name : "";
    $("b-role").value = b ? b.jobRole : "";
    $("b-qp").value = b ? b.qpCode : "";
    $("b-sanctioned").value = b ? b.sanctionedTrainees : 0;
    $("b-cost").value = b && b.costPerTrainee ? (b.costPerTrainee / 100).toFixed(2) : "";
    $("b-costsrc").value = b ? b.costSource : "";
    $("b-costconf").checked = b ? !!b.costConfirmed : false;
    $("b-start").value = b ? b.startedOn : "";
    $("b-end").value = b ? b.endedOn : "";
    $("b-sanction").value = b ? b.sanctionRef : "";
    if (b) { $("b-profile").value = b.profileId || ""; }
  }

  $("batch-form").addEventListener("submit", function (event) {
    event.preventDefault();
    api("PUT", "/api/batch", {
      id: $("b-id").value,
      name: $("b-name").value,
      profileId: $("b-profile").value,
      jobRole: $("b-role").value,
      qpCode: $("b-qp").value,
      sanctionedTrainees: parseInt($("b-sanctioned").value, 10) || 0,
      costPerTrainee: $("b-cost").value || "0",
      costSource: $("b-costsrc").value,
      costConfirmed: $("b-costconf").checked,
      sanctionRef: $("b-sanction").value,
      startedOn: $("b-start").value,
      endedOn: $("b-end").value,
      note: "",
      trainees: []
    }).then(function (saved) {
      currentBatch = saved.id;
      flash("Batch " + saved.id + " saved.");
      return reload();
    }).catch(fail);
  });

  $("b-new").addEventListener("click", function () {
    view = null;
    renderBatchForm();
    $("b-id").focus();
  });

  $("b-delete").addEventListener("click", function () {
    if (!currentBatch) { return; }
    api("DELETE", "/api/batch?id=" + encodeURIComponent(currentBatch)).then(function () {
      flash("Batch removed. Evidence and payments are append-only, so a batch with either against it cannot be removed.");
      currentBatch = "";
      return reload();
    }).catch(fail);
  });

  function renderRoster() {
    var body = $("t-table").tBodies[0];
    clear(body);
    var trainees = view && view.batch && view.batch.trainees ? view.batch.trainees : [];
    trainees.forEach(function (t) {
      var row = document.createElement("tr");
      row.appendChild(text("td", t.id));
      row.appendChild(text("td", t.name));
      row.appendChild(text("td", t.enrolledOn));
      var statusCell = document.createElement("td");
      statusCell.appendChild(text("span", t.droppedOut ? "dropped out " + t.droppedOutOn : "on the batch",
        "chip " + (t.droppedOut ? "no" : "yes")));
      row.appendChild(statusCell);
      var actions = document.createElement("td");
      var edit = text("button", "edit", "linkish");
      edit.type = "button";
      edit.addEventListener("click", function () {
        $("t-id").value = t.id; $("t-name").value = t.name;
        $("t-enrolled").value = t.enrolledOn; $("t-dropped").value = t.droppedOutOn;
        $("t-id").focus();
      });
      actions.appendChild(edit);
      row.appendChild(actions);
      body.appendChild(row);
    });
    $("t-table").hidden = trainees.length === 0;
    $("t-empty").hidden = trainees.length !== 0;
  }

  $("trainee-form").addEventListener("submit", function (event) {
    event.preventDefault();
    if (!currentBatch) { return fail(new Error("pick or save a batch first")); }
    var dropped = $("t-dropped").value;
    api("PUT", "/api/trainee", {
      batchId: currentBatch,
      trainee: {
        id: $("t-id").value,
        name: $("t-name").value,
        enrolledOn: $("t-enrolled").value,
        droppedOut: !!dropped,
        droppedOutOn: dropped,
        note: ""
      }
    }).then(function (saved) {
      flash("Trainee " + saved.id + " saved.");
      $("t-id").value = ""; $("t-name").value = ""; $("t-dropped").value = "";
      return loadBatch().then(loadPortfolio);
    }).catch(fail);
  });

  /* ---------- scheme profiles ---------- */

  function renderProfilePicker() {
    fillSelect($("sp-pick"), state.profiles.map(function (p) {
      return { value: p.id, label: p.name + (p.version ? " · " + p.version : "") };
    }), editingProfile ? editingProfile.id : "", "— pick a profile —");
    if (!editingProfile && state.profiles.length) {
      editingProfile = JSON.parse(JSON.stringify(state.profiles[0]));
      $("sp-pick").value = editingProfile.id;
    }
    renderProfileForm();
  }

  $("sp-pick").addEventListener("change", function () {
    var picked = state.profiles.filter(function (p) { return p.id === $("sp-pick").value; })[0];
    editingProfile = picked ? JSON.parse(JSON.stringify(picked)) : blankProfile();
    renderProfileForm();
  });

  function blankProfile() {
    return { id: "", name: "", version: "", source: "", sourceDate: "", note: "", milestones: [] };
  }

  // The header fields write straight into the profile being edited, so that
  // re-rendering the tranche list (which happens whenever a requirement is
  // ticked) cannot discard what somebody has just typed above it.
  var profileHeaderFields = {
    "sp-id": "id", "sp-name": "name", "sp-version": "version",
    "sp-source": "source", "sp-sourcedate": "sourceDate", "sp-note": "note"
  };
  Object.keys(profileHeaderFields).forEach(function (id) {
    $(id).addEventListener("input", function () {
      editingProfile = editingProfile || blankProfile();
      editingProfile[profileHeaderFields[id]] = $(id).value;
    });
  });

  function renderProfileForm() {
    var p = editingProfile || blankProfile();
    Object.keys(profileHeaderFields).forEach(function (id) {
      $(id).value = p[profileHeaderFields[id]] || "";
    });

    var container = $("sp-milestones");
    clear(container);
    (p.milestones || []).forEach(function (m, index) {
      container.appendChild(milestoneEditor(m, index));
    });
    updateShareSum();
  }

  function updateShareSum() {
    var sum = 0;
    ((editingProfile && editingProfile.milestones) || []).forEach(function (m) { sum += m.shareBasisPoints || 0; });
    var chip = $("sp-sum");
    chip.textContent = "shares add up to " + (sum / 100).toFixed(2).replace(/\.00$/, "") + "%";
    chip.className = "chip " + (sum === 10000 ? "yes" : "no");
  }

  function milestoneEditor(m, index) {
    var box = text("div", "", "msrow");
    box.appendChild(field("Tranche name", input("text", m.name, function (v) { m.name = v; })));
    box.appendChild(field("Tranche id", input("text", m.id, function (v) { m.id = v; })));

    var shareInput = input("text", m.shareBasisPoints ? (m.shareBasisPoints / 100).toString() : "", function (v) {
      var parsed = parseFloat(v);
      m.shareBasisPoints = isNaN(parsed) ? 0 : Math.round(parsed * 100);
      updateShareSum(); // not a full re-render: that would fight the cursor
    });
    shareInput.placeholder = "not entered";
    box.appendChild(field("Share of the per-trainee sanctioned cost, in per cent", shareInput,
      "Leave blank until you have the figure from your own document. A blank share is reported as “not entered”, never as nothing due."));

    box.appendChild(field("Which document that share comes from",
      input("text", m.shareSource, function (v) { m.shareSource = v; })));

    var confirmLabel = document.createElement("label");
    confirmLabel.className = "check confirm";
    var confirmBox = document.createElement("input");
    confirmBox.type = "checkbox";
    confirmBox.checked = !!m.shareConfirmed;
    confirmBox.addEventListener("change", function () { m.shareConfirmed = confirmBox.checked; });
    confirmLabel.appendChild(confirmBox);
    confirmLabel.appendChild(document.createTextNode("I have checked this share against the document named above. Until this is ticked, every reconciliation on this profile is stamped DRAFT."));
    box.appendChild(confirmLabel);

    var basis = document.createElement("select");
    state.bases.forEach(function (b) { basis.appendChild(option(b.code, b.label, b.code === m.basis)); });
    basis.addEventListener("change", function () { m.basis = basis.value; });
    box.appendChild(field("Paid on", basis,
      "A placement tranche computed over every sanctioned seat rather than over the trainees actually placed overstates what is owed."));

    var reqs = text("div", "", "reqs");
    state.evidenceCatalogue.forEach(function (def) {
      var existing = (m.requires || []).filter(function (r) { return r.kind === def.kind; })[0];
      var label = document.createElement("label");
      if (existing) { label.className = "on"; }
      var box2 = document.createElement("input");
      box2.type = "checkbox";
      box2.checked = !!existing;
      box2.addEventListener("change", function () {
        m.requires = m.requires || [];
        if (box2.checked) {
          m.requires.push({ kind: def.kind, perTrainee: false, note: "" });
        } else {
          m.requires = m.requires.filter(function (r) { return r.kind !== def.kind; });
        }
        renderProfileForm();
      });
      label.appendChild(box2);
      label.appendChild(document.createTextNode(def.label));
      if (existing) {
        var per = document.createElement("input");
        per.type = "checkbox";
        per.checked = !!existing.perTrainee;
        per.title = "required of every trainee who has not dropped out";
        per.addEventListener("change", function () { existing.perTrainee = per.checked; });
        label.appendChild(per);
        label.appendChild(text("span", "per trainee"));
      }
      reqs.appendChild(label);
    });
    box.appendChild(field("Evidence this tranche cannot be released without", reqs));

    var drop = text("button", "Remove this tranche", "btn ghost drop");
    drop.type = "button";
    drop.addEventListener("click", function () {
      editingProfile.milestones.splice(index, 1);
      renderProfileForm();
    });
    box.appendChild(drop);
    return box;
  }

  var fieldSeq = 0;
  function field(labelText, control, hint) {
    var wrap = text("div", "", "field");
    var label = text("label", labelText);
    if (control.tagName === "INPUT" || control.tagName === "SELECT") {
      if (!control.id) { control.id = "msf-" + (++fieldSeq); }
      label.htmlFor = control.id;
    }
    if (hint) { label.appendChild(document.createTextNode(" ")); label.appendChild(text("span", hint, "hint")); }
    wrap.appendChild(label);
    if (control.tagName === "SELECT" || control.classList.contains("reqs")) {
      wrap.appendChild(control);
    } else {
      var inp = text("div", "", "inp");
      inp.appendChild(control);
      wrap.appendChild(inp);
    }
    return wrap;
  }

  function input(type, value, onChange) {
    var el = document.createElement("input");
    el.type = type;
    el.value = value == null ? "" : value;
    el.addEventListener("input", function () { onChange(el.value); });
    return el;
  }

  $("sp-add").addEventListener("click", function () {
    editingProfile = editingProfile || blankProfile();
    editingProfile.milestones = editingProfile.milestones || [];
    editingProfile.milestones.push({
      id: "tranche-" + (editingProfile.milestones.length + 1),
      name: "", order: editingProfile.milestones.length + 1,
      shareBasisPoints: 0, shareConfirmed: false, shareSource: "",
      basis: "sanctioned", requires: [], note: ""
    });
    renderProfileForm();
  });

  $("sp-new").addEventListener("click", function () {
    editingProfile = blankProfile();
    $("sp-pick").value = "";
    renderProfileForm();
    $("sp-id").focus();
  });

  $("sp-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var p = editingProfile || blankProfile();
    Object.keys(profileHeaderFields).forEach(function (id) { p[profileHeaderFields[id]] = $(id).value; });
    (p.milestones || []).forEach(function (m, index) { m.order = index + 1; });
    api("PUT", "/api/profile", p).then(function (saved) {
      editingProfile = saved;
      flash("Scheme profile " + saved.id + " saved.");
      return reload();
    }).catch(fail);
  });

  $("sp-delete").addEventListener("click", function () {
    if (!editingProfile || !editingProfile.id) { return; }
    api("DELETE", "/api/profile?id=" + encodeURIComponent(editingProfile.id)).then(function () {
      editingProfile = null;
      flash("Scheme profile removed.");
      return reload();
    }).catch(fail);
  });

  function renderCatalogue() {
    var body = $("ek-table").tBodies[0];
    clear(body);
    state.evidenceCatalogue.forEach(function (def) {
      var row = document.createElement("tr");
      row.appendChild(text("td", def.kind));
      row.appendChild(text("td", def.label));
      row.appendChild(text("td", def.note, "wrapcell"));
      body.appendChild(row);
    });
  }

  $("ek-form").addEventListener("submit", function (event) {
    event.preventDefault();
    api("PUT", "/api/evidence-kind", {
      kind: $("ek-kind").value, label: $("ek-label").value, note: ""
    }).then(function () {
      flash("Evidence catalogue updated.");
      $("ek-kind").value = ""; $("ek-label").value = "";
      return reload();
    }).catch(fail);
  });

  /* ---------- provider ---------- */

  function renderProviderForm() {
    $("pv-name").value = state.provider.name || "";
    $("pv-centre").value = state.provider.centre || "";
    $("pv-spoc").value = state.provider.spocName || "";
    $("pv-ref").value = state.provider.schemeBodyRef || "";
  }

  $("prov-form").addEventListener("submit", function (event) {
    event.preventDefault();
    api("PUT", "/api/provider", {
      name: $("pv-name").value, centre: $("pv-centre").value,
      spocName: $("pv-spoc").value, schemeBodyRef: $("pv-ref").value
    }).then(function () {
      flash("Saved.");
      return loadState();
    }).catch(fail);
  });

  /* ---------- go ---------- */

  reload();
})();
