/* Scholarship Test to Fee Waiver & Enrolment Engine — the local interface.
 *
 * Every rule lives in the Go package behind /api: the ranking, the tie rule,
 * the band matching, the rounding and the append-only ledger. This file reads
 * the answers and draws them. It works nothing out for itself, so there is no
 * second copy of the waiver arithmetic here to drift out of step with the one
 * that is tested.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a candidate's name is whatever somebody typed, and it goes into the page as
 * text and never as markup. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  // Paise are whole numbers on the wire and stay whole here: the only thing
  // this does is put the decimal point in for display, with the lakh/crore
  // grouping an Indian receipt is read in.
  var rupeeFormat = new Intl.NumberFormat("en-IN", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  function rupees(paise) {
    var value = Number(paise || 0);
    return "₹" + rupeeFormat.format(value / 100);
  }

  function field(labelText, hintText, control) {
    var wrap = el("div", "field");
    var label = el("label", null, labelText);
    if (hintText) label.appendChild(el("span", "hint", " " + hintText));
    wrap.appendChild(label);
    wrap.appendChild(control);
    return wrap;
  }

  function input(type, value, attrs) {
    var node = document.createElement("input");
    node.type = type;
    if (value !== undefined && value !== null) node.value = String(value);
    Object.keys(attrs || {}).forEach(function (key) { node.setAttribute(key, attrs[key]); });
    return node;
  }

  function select(options, value) {
    var node = document.createElement("select");
    options.forEach(function (option) {
      var item = document.createElement("option");
      item.value = option[0];
      item.textContent = option[1];
      node.appendChild(item);
    });
    if (value !== undefined && value !== null) node.value = String(value);
    return node;
  }

  function button(className, text, onClick) {
    var node = el("button", className, text);
    node.type = "button";
    node.addEventListener("click", onClick);
    return node;
  }

  // inlineForm builds a small form that is hidden until its trigger is
  // pressed. Corrections and withdrawals all need a reason, and a reason typed
  // into a browser prompt is a reason nobody reads back.
  function inlineForm(host, triggerLabel, fields, submitLabel, onSubmit) {
    var form = el("form", "inline-form");
    form.hidden = true;
    var controls = {};
    fields.forEach(function (spec) {
      var control = spec.control;
      controls[spec.name] = control;
      form.appendChild(field(spec.label, spec.hint, control));
    });
    var row = el("div", "btnrow");
    var submit = el("button", "btn primary", submitLabel);
    submit.type = "submit";
    row.appendChild(submit);
    row.appendChild(button("btn ghost", "Cancel", function () { form.hidden = true; }));
    form.appendChild(row);
    form.addEventListener("submit", function (event) {
      event.preventDefault();
      var values = {};
      Object.keys(controls).forEach(function (name) { values[name] = controls[name].value; });
      onSubmit(values);
    });
    host.appendChild(button("btn ghost", triggerLabel, function () { form.hidden = !form.hidden; }));
    return form;
  }

  /* ---------- state the page keeps ---------- */

  var state = null;         // the last /api/state payload
  var showNames = false;    // follows state.centre.publishNames
  var draft = null;         // the rulebook being edited in the setup panel

  function candidateById(id) {
    if (!state) return null;
    for (var i = 0; i < state.candidates.length; i++) {
      if (state.candidates[i].id === id) return state.candidates[i];
    }
    return null;
  }

  function nameOf(id) {
    var candidate = candidateById(id);
    if (!candidate) return "";
    return showNames ? candidate.name : "";
  }

  function awardFor(candidateId) {
    if (!state) return null;
    for (var i = 0; i < state.awards.length; i++) {
      if (state.awards[i].candidateId === candidateId) return state.awards[i];
    }
    return null;
  }

  function liveEnrolmentFor(candidateId) {
    if (!state) return null;
    for (var i = 0; i < state.enrollments.length; i++) {
      var e = state.enrollments[i];
      if (e.candidateId === candidateId && !e.withdrawn) return e;
    }
    return null;
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));

  function showTab(name) {
    tabs.forEach(function (tab) {
      tab.setAttribute("aria-pressed", tab.getAttribute("data-tab") === name ? "true" : "false");
    });
    ["results", "candidates", "setup", "enrol", "explain", "data"].forEach(function (panel) {
      byId("panel-" + panel).hidden = panel !== name;
    });
  }

  tabs.forEach(function (tab) {
    tab.addEventListener("click", function () { showTab(tab.getAttribute("data-tab")); });
  });

  /* ---------- the problems panel ---------- */

  // An empty problem list is shown as "nothing wrong was found", never as a
  // blank panel: a blank panel reads the same whether the tool looked and
  // found nothing or never looked at all.
  function drawProblems() {
    var card = byId("problems-card");
    var list = byId("problem-list");
    clear(list);
    var problems = state.problems || [];
    if (!problems.length) {
      card.hidden = state.candidates.length === 0;
      list.appendChild(el("li", null,
        "Nothing to flag: the rulebook validates, every paper on the register is either fully marked or marked absent, every rank falls in a band, and the ledger reads cleanly."));
      return;
    }
    card.hidden = false;
    problems.forEach(function (problem) { list.appendChild(el("li", null, problem)); });
  }

  /* ---------- merit list and waivers ---------- */

  function drawBandCounts() {
    var host = byId("band-counts");
    clear(host);
    var summary = state.summary || { bands: [], unmatched: [] };
    summary.bands.forEach(function (band) {
      var card = el("div", "c");
      card.appendChild(el("div", "n", band.candidates));
      card.appendChild(el("div", "l", band.label + " · " + band.waiverPercent));
      card.appendChild(el("div", "s", band.rankRange + " · " + rupees(band.waivedPaise) + " waived"));
      host.appendChild(card);
    });
    if (summary.unmatched && summary.unmatched.length) {
      var bad = el("div", "c bad");
      bad.appendChild(el("div", "n", summary.unmatched.length));
      bad.appendChild(el("div", "l", "No band matches"));
      bad.appendChild(el("div", "s", summary.unmatched.join(", ")));
      host.appendChild(bad);
    }
    if (summary.totalDecided) {
      var totals = el("div", "c grey");
      totals.appendChild(el("div", "n", rupees(summary.totalWaivedPaise)));
      totals.appendChild(el("div", "l", "Waived across the list"));
      totals.appendChild(el("div", "s", rupees(summary.totalPayablePaise) + " payable in total"));
      host.appendChild(totals);
    }
  }

  function drawMerit() {
    var rows = byId("merit-rows");
    clear(rows);
    var awards = state.awards || [];
    byId("merit-empty").hidden = awards.length > 0;
    Array.prototype.forEach.call(document.querySelectorAll(".namecol"), function (cell) {
      cell.hidden = !showNames;
    });

    awards.forEach(function (award) {
      var row = el("tr", award.fee ? (award.sharedRank ? "shared" : "") : "nodecision");
      row.appendChild(el("td", "num mono", award.rank));
      row.appendChild(el("td", "mono", award.rollNo));
      if (showNames) row.appendChild(el("td", null, nameOf(award.candidateId)));
      else { var spacer = el("td", "namecol"); spacer.hidden = true; row.appendChild(spacer); }
      row.appendChild(el("td", "num mono", award.score + " / " + award.maxMarks));

      if (award.fee) {
        var bandCell = el("td", null, award.fee.bandLabel);
        bandCell.appendChild(el("span", "sub2", award.fee.bandFromRank === award.fee.bandToRank
          ? "rank " + award.fee.bandFromRank
          : "ranks " + award.fee.bandFromRank + "–" + award.fee.bandToRank));
        row.appendChild(bandCell);
        row.appendChild(el("td", "num mono", award.fee.waiverPercent));
        var payable = el("td", "num mono", rupees(award.fee.payablePaise));
        payable.appendChild(el("span", "sub2", rupees(award.fee.waiverPaise) + " off"));
        row.appendChild(payable);
      } else {
        var problem = el("td");
        problem.colSpan = 3;
        problem.appendChild(el("span", "chip bad", "no band matches"));
        problem.appendChild(el("span", "sub2", award.problem));
        row.appendChild(problem);
      }

      var tie = el("td");
      if (award.sharedRank) tie.appendChild(el("span", "chip tool", "shared rank"));
      else if (award.tieNote) tie.appendChild(el("span", "chip warn", "tie resolved"));
      row.appendChild(tie);

      var acts = el("td", "acts");
      acts.appendChild(button(null, "Why", function () {
        byId("x-candidate").value = award.candidateId;
        showTab("explain");
        loadExplain();
      }));
      var enrolled = liveEnrolmentFor(award.candidateId);
      if (!enrolled && award.fee) {
        acts.appendChild(button(null, "Enrol", function () {
          byId("e-candidate").value = award.candidateId;
          showTab("enrol");
          drawEnrolPreview();
        }));
      } else if (enrolled) {
        acts.appendChild(el("span", "chip ok", enrolled.id));
      }
      row.appendChild(acts);
      rows.appendChild(row);
    });
  }

  function drawTieGroups() {
    var host = byId("tie-groups");
    clear(host);
    var groups = (state.ranking && state.ranking.tieGroups) || [];
    if (!groups.length) {
      host.appendChild(el("p", "empty", "No two candidates finished on the same total, so the tie rule has not been used."));
      return;
    }
    groups.forEach(function (group) {
      var card = el("div", "tiegroup");
      card.appendChild(el("h4", null, group.rollNos.length + " candidates on " + group.score + " marks: " + group.rollNos.join(", ")));
      if (group.steps && group.steps.length) {
        var list = el("ul");
        group.steps.forEach(function (step) { list.appendChild(el("li", null, step)); });
        card.appendChild(list);
      }
      (group.sharedRanks || []).forEach(function (shared) {
        card.appendChild(el("p", "hint",
          shared.rollNos.join(", ") + " could not be separated by any configured tie-breaker, so all of them hold rank " +
          shared.rank + " and are offered the same fee."));
      });
      if (!group.split && !(group.sharedRanks || []).length) {
        card.appendChild(el("p", "hint", "Resolved by the tie rule."));
      }
      host.appendChild(card);
    });
  }

  function drawOffList() {
    var host = byId("off-list");
    clear(host);
    var ranking = state.ranking || { absent: [], incomplete: [] };
    var absent = ranking.absent || [];
    var incomplete = ranking.incomplete || [];
    if (!absent.length && !incomplete.length) {
      host.appendChild(el("p", "empty", "Every candidate on the register is on the merit list."));
      return;
    }
    if (absent.length) {
      host.appendChild(el("p", "hint", "Absent, did not sit the paper: " + absent.join(", ")));
    }
    if (incomplete.length) {
      var card = el("div", "tiegroup");
      card.appendChild(el("h4", null, "Not ranked — the paper is not fully marked"));
      var list = el("ul");
      incomplete.forEach(function (note) { list.appendChild(el("li", null, note)); });
      card.appendChild(list);
      card.appendChild(el("p", "hint", "A partial total would rank below where it belongs and cost the candidate a band, so these papers are kept off the list until every section is keyed in."));
      host.appendChild(card);
    }
  }

  function drawResults() {
    byId("tie-rule-line").textContent = state.tieRule || "";
    byId("toggle-names").setAttribute("aria-pressed", showNames ? "true" : "false");
    byId("toggle-names").textContent = showNames ? "Hide names" : "Show names";
    drawBandCounts();
    drawMerit();
    drawTieGroups();
    drawOffList();
  }

  byId("toggle-names").addEventListener("click", function () {
    showNames = !showNames;
    drawResults();
    drawCandidates();
  });

  byId("download-merit-names").addEventListener("click", function () {
    flash("The sheet you are about to download carries candidates' names against their marks and their family's fee. Keep it in the office.", "bad");
    window.location.href = "api/merit.csv?names=1";
  });

  /* ---------- candidates and marks ---------- */

  function drawMarkInputs(candidate) {
    var host = byId("c-marks");
    clear(host);
    host.appendChild(el("h3", "sub", "Marks, section by section"));
    (state.test.sections || []).forEach(function (section) {
      var existing = null;
      ((candidate && candidate.marks) || []).forEach(function (mark) {
        if (mark.section === section.name) existing = mark;
      });
      var row = el("div", "markrow");
      row.appendChild(field(section.name, "out of " + section.maxMarks,
        input("number", existing ? existing.marks : "", { min: "0", max: String(section.maxMarks), step: "1", "data-section": section.name, "data-kind": "marks" })));
      row.appendChild(field("Wrong answers", "only if the tie rule uses it",
        input("number", existing ? existing.wrong : "", { min: "0", step: "1", "data-section": section.name, "data-kind": "wrong" })));
      host.appendChild(row);
    });
  }

  function readMarks() {
    var marks = [];
    Array.prototype.forEach.call(byId("c-marks").querySelectorAll("input[data-kind='marks']"), function (node) {
      if (node.value === "") return;
      var section = node.getAttribute("data-section");
      var wrongNode = byId("c-marks").querySelector("input[data-kind='wrong'][data-section='" + section + "']");
      marks.push({
        section: section,
        marks: Number(node.value),
        wrong: wrongNode && wrongNode.value !== "" ? Number(wrongNode.value) : 0
      });
    });
    return marks;
  }

  function fillCandidateForm(candidate) {
    byId("c-id").value = candidate ? candidate.id : "";
    byId("c-name").value = candidate ? candidate.name : "";
    byId("c-guardian").value = candidate ? candidate.guardian : "";
    byId("c-contact").value = candidate ? candidate.contact : "";
    byId("c-grade").value = candidate ? candidate.grade : "";
    byId("c-born").value = candidate ? candidate.bornOn : "";
    byId("c-handed").value = candidate && candidate.handedInMinutes ? candidate.handedInMinutes : "";
    byId("c-absent").checked = candidate ? candidate.absent : false;
    byId("c-note").value = candidate ? candidate.note : "";
    byId("c-save").textContent = candidate ? "Save changes to " + candidate.rollNo : "Save candidate";
    drawMarkInputs(candidate);
  }

  byId("c-reset").addEventListener("click", function () { fillCandidateForm(null); });

  byId("candidate-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var absent = byId("c-absent").checked;
    api("PUT", "api/candidate", {
      id: byId("c-id").value,
      rollNo: "",
      name: byId("c-name").value,
      guardian: byId("c-guardian").value,
      contact: byId("c-contact").value,
      grade: byId("c-grade").value,
      bornOn: byId("c-born").value,
      absent: absent,
      handedInMinutes: byId("c-handed").value ? Number(byId("c-handed").value) : 0,
      marks: absent ? [] : readMarks(),
      note: byId("c-note").value,
      registeredOn: ""
    }).then(function (saved) {
      flash("Saved " + saved.rollNo + ".", "ok");
      fillCandidateForm(null);
      return refresh();
    }).catch(fail);
  });

  function drawCandidates() {
    var rows = byId("candidate-rows");
    clear(rows);
    byId("candidates-empty").hidden = state.candidates.length > 0;
    state.candidates.forEach(function (candidate) {
      var row = el("tr");
      row.appendChild(el("td", "mono", candidate.rollNo));
      if (showNames) row.appendChild(el("td", null, candidate.name));
      else { var spacer = el("td", "namecol"); spacer.hidden = true; row.appendChild(spacer); }
      row.appendChild(el("td", null, candidate.grade));

      var marksCell = el("td", "mono");
      (candidate.marks || []).forEach(function (mark) {
        marksCell.appendChild(el("span", "sub2", mark.section + " " + mark.marks));
      });
      row.appendChild(marksCell);

      var total = 0;
      (candidate.marks || []).forEach(function (mark) { total += mark.marks; });
      row.appendChild(el("td", "num mono", candidate.absent ? "—" : total));

      var status = state.statuses[candidate.id] || "";
      var stateCell = el("td");
      stateCell.appendChild(el("span", "chip " + (status === "marked" ? "ok" : status === "absent" ? "" : "warn"), status));
      row.appendChild(stateCell);

      var acts = el("td", "acts");
      acts.appendChild(button(null, "Edit", function () {
        fillCandidateForm(candidate);
        window.scrollTo(0, 0);
      }));
      acts.appendChild(button("danger", "Remove", function () {
        api("DELETE", "api/candidate?id=" + encodeURIComponent(candidate.id))
          .then(function () { flash("Removed " + candidate.rollNo + ".", "ok"); return refresh(); })
          .catch(fail);
      }));
      row.appendChild(acts);
      rows.appendChild(row);
    });
  }

  /* ---------- the test's rulebook ---------- */

  function bpToPercentText(bp) {
    var value = Number(bp || 0) / 100;
    return String(Math.round(value * 100) / 100);
  }

  function drawSectionRows() {
    var host = byId("section-rows");
    clear(host);
    draft.sections.forEach(function (section, index) {
      var row = el("div", "editrow sectionrow");
      var name = input("text", section.name, { placeholder: "Mathematics" });
      name.addEventListener("input", function () { draft.sections[index].name = name.value; });
      var marks = input("number", section.maxMarks, { min: "1", step: "1" });
      marks.addEventListener("input", function () { draft.sections[index].maxMarks = Number(marks.value); });
      row.appendChild(field("Section", null, name));
      row.appendChild(field("Maximum marks", null, marks));
      row.appendChild(button("drop", "Remove", function () {
        draft.sections.splice(index, 1);
        drawSectionRows();
      }));
      host.appendChild(row);
    });
    if (!draft.sections.length) host.appendChild(el("p", "empty", "The paper needs at least one section."));
  }

  function drawBandRows() {
    var host = byId("band-rows");
    clear(host);
    draft.bands.forEach(function (band, index) {
      var row = el("div", "editrow");
      var label = input("text", band.label, { placeholder: "Band A" });
      label.addEventListener("input", function () { draft.bands[index].label = label.value; });
      var from = input("number", band.fromRank, { min: "1", step: "1" });
      from.addEventListener("input", function () { draft.bands[index].fromRank = Number(from.value); });
      var to = input("number", band.toRank, { min: "1", step: "1" });
      to.addEventListener("input", function () { draft.bands[index].toRank = Number(to.value); });
      var waiver = input("text", band.waiverPercent, { inputmode: "decimal", placeholder: "75" });
      waiver.addEventListener("input", function () { draft.bands[index].waiverPercent = waiver.value; });
      row.appendChild(field("Band", "what the family is told they qualified for", label));
      row.appendChild(field("From rank", null, from));
      row.appendChild(field("To rank", null, to));
      row.appendChild(field("Waiver %", "of the course fee", waiver));
      row.appendChild(button("drop", "Remove", function () {
        draft.bands.splice(index, 1);
        drawBandRows();
      }));
      host.appendChild(row);
    });
    if (!draft.bands.length) host.appendChild(el("p", "empty", "Without at least one band, no candidate's waiver can be decided."));
  }

  function drawTieRows() {
    var host = byId("tie-rows");
    clear(host);
    var keyOptions = (state.tieKeys || []).map(function (key) { return [key.key, key.label]; });
    draft.tieBreakers.forEach(function (breaker, index) {
      var row = el("div", "editrow tierow");
      var key = select(keyOptions, breaker.key);
      var sectionOptions = draft.sections.map(function (section) { return [section.name, section.name]; });
      var section = select(sectionOptions.length ? sectionOptions : [["", "— no section —"]], breaker.section);
      key.addEventListener("change", function () {
        draft.tieBreakers[index].key = key.value;
        drawTieRows();
      });
      section.addEventListener("change", function () { draft.tieBreakers[index].section = section.value; });
      row.appendChild(field("Step " + (index + 1), null, key));
      if (breaker.key === "section-score") row.appendChild(field("Section", null, section));
      else row.appendChild(el("div", "field"));
      row.appendChild(button("drop", "Remove", function () {
        draft.tieBreakers.splice(index, 1);
        drawTieRows();
      }));
      host.appendChild(row);
    });
    if (!draft.tieBreakers.length) {
      host.appendChild(el("p", "empty",
        "No tie-breaker configured: candidates on the same total will not be separated at all, and will share a rank under the rule below."));
    }
  }

  function drawSetup() {
    draft = {
      sections: (state.test.sections || []).map(function (s) { return { name: s.name, maxMarks: s.maxMarks }; }),
      bands: (state.test.bands || []).map(function (b) {
        return { label: b.label, fromRank: b.fromRank, toRank: b.toRank, waiverPercent: bpToPercentText(b.waiverBasisPoints) };
      }),
      tieBreakers: (state.test.tieBreakers || []).map(function (t) { return { key: t.key, section: t.section || "" }; })
    };
    byId("centre-name").value = state.centre.name || "";
    byId("centre-branch").value = state.centre.branch || "";
    byId("t-name").value = state.test.name || "";
    byId("t-held").value = state.test.heldOn || "";
    byId("t-course").value = state.test.course || "";
    byId("t-feenote").value = state.test.feeNote || "";
    byId("t-fee").value = state.test.fullFeePaise ? (state.test.fullFeePaise / 100).toFixed(2) : "";
    byId("t-residual").value = state.test.residualTie || "share-best-rank";
    byId("tie-rule-preview").textContent = state.tieRule || "";
    byId("config-version-note").textContent =
      "This rulebook is version " + state.test.version + ", fingerprint " + state.configDigest +
      ". Changing anything that decides a fee bumps the version. Fees already agreed are stamped with the version they were agreed under and are never recomputed.";
    drawSectionRows();
    drawBandRows();
    drawTieRows();
  }

  byId("add-section").addEventListener("click", function () {
    draft.sections.push({ name: "", maxMarks: 100 });
    drawSectionRows();
  });

  byId("add-band").addEventListener("click", function () {
    var lastTo = draft.bands.length ? draft.bands[draft.bands.length - 1].toRank : 0;
    draft.bands.push({ label: "", fromRank: lastTo + 1, toRank: lastTo + 10, waiverPercent: "0" });
    drawBandRows();
  });

  byId("add-tie").addEventListener("click", function () {
    draft.tieBreakers.push({ key: "section-score", section: draft.sections.length ? draft.sections[0].name : "" });
    drawTieRows();
  });

  byId("test-form").addEventListener("submit", function (event) {
    event.preventDefault();
    api("PUT", "api/centre", {
      name: byId("centre-name").value,
      branch: byId("centre-branch").value,
      rollPrefix: state.centre.rollPrefix,
      publishNames: state.centre.publishNames
    }).then(function () {
      return api("PUT", "api/test", {
        name: byId("t-name").value,
        heldOn: byId("t-held").value,
        course: byId("t-course").value,
        feeNote: byId("t-feenote").value,
        fullFeeRupees: byId("t-fee").value,
        sections: draft.sections,
        bands: draft.bands,
        tieBreakers: draft.tieBreakers,
        residualTie: byId("t-residual").value
      });
    }).then(function () {
      flash("Rulebook saved.", "ok");
      return refresh();
    }).catch(fail);
  });

  /* ---------- enrolments and fees ---------- */

  function drawFeeTotals() {
    var host = byId("fee-totals");
    clear(host);
    var totals = state.totals || {};
    [
      ["c", totals.enrollments || 0, "Enrolled", (totals.withdrawn || 0) + " withdrawn"],
      ["c", rupees(totals.agreedPaise), "Agreed in fees", rupees(totals.waivedPaise) + " waived"],
      ["c", rupees(totals.collectedPaise), "Collected", "derived from the receipts"],
      [(totals.outstandingPaise ? "c bad" : "c"), rupees(totals.outstandingPaise), "Still owed", "agreed minus live receipts"]
    ].forEach(function (spec) {
      var card = el("div", spec[0]);
      card.appendChild(el("div", "n", spec[1]));
      card.appendChild(el("div", "l", spec[2]));
      card.appendChild(el("div", "s", spec[3]));
      host.appendChild(card);
    });
  }

  function drawEnrolPreview() {
    var host = byId("enrol-preview");
    clear(host);
    var id = byId("e-candidate").value;
    if (!id) return;
    var award = awardFor(id);
    if (!award) {
      host.appendChild(el("p", "note",
        "This candidate is not on the merit list, so no fee can be locked. Check the candidates panel: the paper is either absent or not fully marked."));
      return;
    }
    if (!award.fee) {
      host.appendChild(el("p", "note", award.problem));
      return;
    }
    var card = el("div", "explain");
    card.appendChild(el("div", "k", "The fee that will be locked"));
    card.appendChild(el("div", "v", rupees(award.fee.payablePaise)));
    card.appendChild(el("div", "sub",
      "rank " + award.rank + " · " + award.fee.bandLabel + " · " + award.fee.waiverPercent +
      " off " + rupees(award.fee.fullFeePaise) + " (" + rupees(award.fee.waiverPaise) + " waived)"));
    card.appendChild(el("div", "sub", "Once locked this figure does not change, whatever the rulebook is changed to afterwards."));
    host.appendChild(card);
  }

  byId("e-candidate").addEventListener("change", drawEnrolPreview);

  byId("enrol-form").addEventListener("submit", function (event) {
    event.preventDefault();
    api("POST", "api/enroll", {
      candidateId: byId("e-candidate").value,
      enrolledOn: byId("e-date").value,
      course: "",
      by: byId("e-by").value,
      supersedes: 0,
      reason: ""
    }).then(function (entry) {
      flash("Enrolled as " + entry.enrollment.enrollmentId + " with " +
        rupees(entry.enrollment.award.fee.payablePaise) + " agreed. That figure is now on the record.", "ok");
      return refresh();
    }).catch(fail);
  });

  function drawTrail(enrolment) {
    var list = el("ul", "trail");
    (enrolment.revisions || []).forEach(function (revision) {
      var item = el("li", revision.live ? "" : "superseded");
      item.appendChild(el("span", "seq", "#" + revision.seq));
      item.appendChild(el("span", null, revision.summary + " · " + revision.eventOn));
      if (revision.reason) item.appendChild(el("span", "why", "Reason: " + revision.reason));
      list.appendChild(item);
    });
    (enrolment.payments || []).forEach(function (receipt) {
      var item = el("li", receipt.superseded ? "superseded" : "");
      item.appendChild(el("span", "seq", "#" + receipt.seq));
      item.appendChild(el("span", null,
        rupees(receipt.amountPaise) + " received " + receipt.eventOn +
        (receipt.method ? " by " + receipt.method : "") + (receipt.receiptNo ? " · receipt " + receipt.receiptNo : "")));
      if (receipt.reason) item.appendChild(el("span", "why", "Reason: " + receipt.reason));
      if (!receipt.superseded) {
        var holder = el("span");
        item.appendChild(holder);
        var form = inlineForm(holder, "Correct", [
          { name: "amount", label: "The amount that was actually received", hint: "rupees; nought voids the receipt", control: input("text", "", { inputmode: "decimal" }) },
          { name: "reason", label: "Why this receipt is being corrected", control: input("text", "", { required: "required" }) }
        ], "Append the correction", function (values) {
          api("POST", "api/payment", {
            enrollmentId: enrolment.id,
            amountRupees: values.amount,
            paidOn: receipt.eventOn,
            method: receipt.method,
            receiptNo: receipt.receiptNo,
            by: "",
            supersedes: receipt.seq,
            reason: values.reason
          }).then(function () {
            flash("Correction appended. The original receipt stays in the register.", "ok");
            return refresh();
          }).catch(fail);
        });
        item.appendChild(form);
      }
      list.appendChild(item);
    });
    return list;
  }

  function drawEnrolments() {
    var host = byId("enrolment-list");
    clear(host);
    var enrolments = state.enrollments || [];
    byId("enrolments-empty").hidden = enrolments.length > 0;

    enrolments.forEach(function (enrolment) {
      var card = el("div", "enrolment" + (enrolment.withdrawn ? " withdrawn" : "") +
        ((enrolment.divergence || []).length || enrolment.overpaid ? " flagged" : ""));
      var head = el("div", "head");
      head.appendChild(el("span", "who", enrolment.rollNo + (showNames ? " · " + nameOf(enrolment.candidateId) : "")));
      head.appendChild(el("span", "chip", enrolment.id));
      if (enrolment.award.fee) {
        head.appendChild(el("span", "chip tool", enrolment.award.fee.bandLabel + " · " + enrolment.award.fee.waiverPercent));
      }
      head.appendChild(el("span", "chip", "enrolled " + enrolment.enrolledOn));
      if (enrolment.withdrawn) head.appendChild(el("span", "chip warn", "withdrawn " + enrolment.withdrawnOn));
      if (enrolment.revisions && enrolment.revisions.length > 1) {
        head.appendChild(el("span", "chip warn", "corrected " + (enrolment.revisions.length - 1) + "×"));
      }
      card.appendChild(head);

      var money = el("div", "money");
      [["Agreed fee", rupees(enrolment.agreedFeePaise), ""],
       ["Received", rupees(enrolment.paidPaise), ""],
       [enrolment.balancePaise < 0 ? "Overpaid" : "Still owed",
        rupees(Math.abs(enrolment.balancePaise)),
        enrolment.balancePaise > 0 ? "owing" : "clear"]
      ].forEach(function (spec) {
        var cell = el("div", spec[2]);
        cell.appendChild(el("b", null, spec[1]));
        cell.appendChild(document.createTextNode(spec[0]));
        money.appendChild(cell);
      });
      card.appendChild(money);

      card.appendChild(el("p", "hint",
        "Priced under rulebook version " + enrolment.configVersion + " (fingerprint " + enrolment.configDigest + ")."));

      if ((enrolment.divergence || []).length) {
        var flags = el("ul", "divergence");
        enrolment.divergence.forEach(function (note) { flags.appendChild(el("li", null, note)); });
        card.appendChild(flags);
      }

      card.appendChild(drawTrail(enrolment));

      var actions = el("div", "btnrow");
      var payment = inlineForm(actions, "Record a payment", [
        { name: "amount", label: "Amount received", hint: "rupees", control: input("text", "", { inputmode: "decimal", required: "required" }) },
        { name: "paidOn", label: "Received on", hint: "the day it happened, not today", control: input("date", state.today) },
        { name: "method", label: "How", control: input("text", "", { placeholder: "cash, UPI, cheque" }) },
        { name: "receiptNo", label: "Receipt number", control: input("text", "") },
        { name: "by", label: "Recorded by", control: input("text", "") }
      ], "Append the receipt", function (values) {
        api("POST", "api/payment", {
          enrollmentId: enrolment.id,
          amountRupees: values.amount,
          paidOn: values.paidOn,
          method: values.method,
          receiptNo: values.receiptNo,
          by: values.by,
          supersedes: 0,
          reason: ""
        }).then(function () { flash("Receipt appended.", "ok"); return refresh(); }).catch(fail);
      });

      var reprice = inlineForm(actions, "Re-price under the current rulebook", [
        { name: "reason", label: "Why the agreed fee is changing", hint: "this is on the record beside the original", control: input("text", "", { required: "required" }) }
      ], "Append the correction", function (values) {
        api("POST", "api/enroll", {
          candidateId: enrolment.candidateId,
          enrolledOn: enrolment.enrolledOn,
          course: enrolment.course,
          by: "",
          supersedes: enrolment.liveSeq,
          reason: values.reason
        }).then(function () {
          flash("Re-priced. The original enrolment entry stays in the register.", "ok");
          return refresh();
        }).catch(fail);
      });

      var withdraw = inlineForm(actions, "Withdraw", [
        { name: "leftOn", label: "Left on", control: input("date", state.today) },
        { name: "reason", label: "Reason", control: input("text", "") }
      ], "Append the withdrawal", function (values) {
        api("POST", "api/withdraw", {
          enrollmentId: enrolment.id,
          leftOn: values.leftOn,
          reason: values.reason,
          by: ""
        }).then(function () { flash("Withdrawal appended.", "ok"); return refresh(); }).catch(fail);
      });

      card.appendChild(actions);
      card.appendChild(payment);
      if (!enrolment.withdrawn) card.appendChild(reprice);
      if (!enrolment.withdrawn) card.appendChild(withdraw);
      host.appendChild(card);
    });
  }

  /* ---------- why this fee ---------- */

  function loadExplain() {
    var host = byId("explain-out");
    clear(host);
    var id = byId("x-candidate").value;
    if (!id) {
      host.appendChild(el("p", "empty", "Pick a candidate."));
      return;
    }
    api("GET", "api/explain?candidateId=" + encodeURIComponent(id)).then(function (payload) {
      clear(host);
      var award = payload.award;
      var card = el("div", "explain" + (award.fee ? "" : " nodecision"));
      card.appendChild(el("div", "k", "Roll number " + award.rollNo + (payload.name ? " · " + payload.name : "")));
      if (award.fee) {
        card.appendChild(el("div", "v", rupees(award.fee.payablePaise)));
        card.appendChild(el("div", "sub", "payable on a full course fee of " + rupees(award.fee.fullFeePaise) +
          " — a waiver of " + award.fee.waiverPercent + ", worth " + rupees(award.fee.waiverPaise)));
      } else {
        card.appendChild(el("div", "v", "No waiver has been decided"));
        card.appendChild(el("div", "sub", award.problem));
      }
      var basis = el("ul", "basis");
      (award.basis || []).forEach(function (line) { basis.appendChild(el("li", null, line)); });
      card.appendChild(basis);
      card.appendChild(el("p", "sub", "Tie rule as published: " + award.tieRule));
      host.appendChild(card);

      if (payload.locked) {
        var locked = el("div", "locked");
        locked.appendChild(el("h4", null, "What was actually agreed"));
        locked.appendChild(el("p", null,
          "Enrolment " + payload.locked.enrollmentId + " on " + payload.locked.enrolledOn + ": " +
          rupees(payload.locked.agreedFeePaise) + " payable, locked at enrolment under rulebook version " +
          payload.locked.award.configVersion + " (fingerprint " + payload.locked.award.configDigest + ")."));
        if ((payload.locked.divergence || []).length) {
          var flags = el("ul", "divergence");
          payload.locked.divergence.forEach(function (note) { flags.appendChild(el("li", null, note)); });
          locked.appendChild(flags);
        }
        locked.appendChild(el("p", null,
          "The figure above is the one the family agreed to. The reasoning at the top of this page is what the same marks would produce under today's rulebook; it does not replace what was agreed."));
        host.appendChild(locked);
      }
    }).catch(function (err) {
      clear(host);
      host.appendChild(el("p", "note", err && err.message ? err.message : String(err)));
    });
  }

  byId("x-candidate").addEventListener("change", loadExplain);

  /* ---------- data and privacy ---------- */

  function drawData() {
    byId("data-path").textContent = state.dataFile;
    byId("data-file").textContent = state.dataFile.split("/").pop();
    byId("publish-names").checked = !!state.centre.publishNames;
    byId("roll-prefix").value = state.centre.rollPrefix || "";
  }

  byId("save-centre").addEventListener("click", function () {
    api("PUT", "api/centre", {
      name: state.centre.name,
      branch: state.centre.branch,
      rollPrefix: byId("roll-prefix").value,
      publishNames: byId("publish-names").checked
    }).then(function () {
      flash("Saved.", "ok");
      return refresh();
    }).catch(fail);
  });

  /* ---------- wiring ---------- */

  function fillSelect(node, options, keep) {
    var previous = keep ? node.value : null;
    clear(node);
    options.forEach(function (option) {
      var item = document.createElement("option");
      item.value = option[0];
      item.textContent = option[1];
      node.appendChild(item);
    });
    if (previous) {
      for (var i = 0; i < node.options.length; i++) {
        if (node.options[i].value === previous) { node.value = previous; return; }
      }
    }
  }

  function candidateOptions(onlyRankable) {
    var options = [["", "— pick a candidate —"]];
    state.candidates.forEach(function (candidate) {
      var award = awardFor(candidate.id);
      if (onlyRankable && !award) return;
      var label = candidate.rollNo;
      if (showNames) label += " · " + candidate.name;
      if (award) label += " · rank " + award.rank + (award.fee ? " · " + award.fee.waiverPercent : " · no band matches");
      else label += " · " + (state.statuses[candidate.id] || "not ranked");
      options.push([candidate.id, label]);
    });
    return options;
  }

  function refresh() {
    return api("GET", "api/state").then(function (fresh) {
      state = fresh;
      showNames = !!state.centre.publishNames;
      if (state.testError) {
        flash("The rulebook cannot decide a fee until this is fixed: " + state.testError, "bad");
      }
      drawProblems();
      drawResults();
      drawCandidates();
      // The mark boxes follow the sections of the paper, so they are redrawn
      // whenever the rulebook is — otherwise a section added to the paper has
      // nowhere to be keyed in.
      drawMarkInputs(candidateById(byId("c-id").value));
      drawSetup();
      drawFeeTotals();
      drawEnrolments();
      drawData();
      fillSelect(byId("e-candidate"), candidateOptions(true), true);
      fillSelect(byId("x-candidate"), candidateOptions(false), true);
      drawEnrolPreview();
      return null;
    });
  }

  api("GET", "api/state")
    .then(function (fresh) {
      state = fresh;
      showNames = !!state.centre.publishNames;
      byId("e-date").value = fresh.today;
      if (!fresh.test.heldOn) byId("t-held").value = fresh.today;
      return refresh();
    })
    .catch(function (err) {
      flash("The tool could not be reached: " + (err.message || err), "bad");
    });
})();
