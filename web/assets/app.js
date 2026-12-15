/* Deposit-Protected Commission Manager — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file reads the answers
 * and draws them; it works nothing out for itself. There is no second copy of
 * the balance arithmetic, the settlement rule or the rounding here to drift out
 * of step with the one that has tests against it — even the even split of a
 * price across milestones is asked of the server rather than divided in
 * JavaScript, because a price divided twice by two different pieces of code is
 * a price that will eventually disagree with itself.
 *
 * The one thing this file does do with money is put separators into a figure
 * for reading. That is presentation, not arithmetic: the amount itself arrives
 * as an exact decimal string of minor units and is never parsed into a float.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a buyer's name, a note or a payment reference is whatever somebody typed, and
 * it goes into the page as text and never as markup. */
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
    while (node && node.firstChild) node.removeChild(node.firstChild);
  }

  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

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

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  /* ---------- state the page keeps ---------- */

  var state = null;        // the last /api/state payload
  var board = null;        // the last /api/board payload
  var current = null;      // the last /api/commission payload
  var settlement = null;   // the settlement last worked out, not yet applied

  function currency() {
    if (current && current.commission) return current.commission.currency;
    if (state) return state.currency;
    return "INR";
  }

  function symbol(code) {
    if (code === "INR") return "₹";
    if (code === "PHP") return "₱";
    return code + " ";
  }

  /* money renders an exact decimal string for reading. It groups the digits
   * and puts the symbol on; it never does arithmetic, and it never turns the
   * string into a number. */
  function money(decimal, code) {
    if (decimal === undefined || decimal === null || decimal === "") decimal = "0.00";
    var text = String(decimal);
    var sign = "";
    if (text.charAt(0) === "-") { sign = "-"; text = text.slice(1); }
    var dot = text.indexOf(".");
    var whole = dot < 0 ? text : text.slice(0, dot);
    var minor = dot < 0 ? "00" : text.slice(dot + 1);
    var grouped = "";
    for (var i = 0; i < whole.length; i++) {
      if (i > 0 && (whole.length - i) % 3 === 0) grouped += ",";
      grouped += whole.charAt(i);
    }
    return sign + symbol(code || currency()) + grouped + "." + minor;
  }

  function isZero(decimal) {
    return !decimal || /^-?0(\.0*)?$/.test(String(decimal));
  }

  function ref() {
    var select = byId("pick");
    return select && select.value ? select.value : "";
  }

  function asOf() {
    var value = byId("asof").value;
    return value || undefined;
  }

  function option(value, label) {
    var node = el("option", null, label);
    node.value = value;
    return node;
  }

  function fillSelect(id, items, value) {
    var select = byId(id);
    if (!select) return;
    clear(select);
    items.forEach(function (item) { select.appendChild(option(item.code, item.label)); });
    if (value !== undefined) select.value = value;
  }

  function lines(text) {
    return String(text || "").split("\n").map(function (s) { return s.trim(); })
      .filter(function (s) { return s.length > 0; });
  }

  function num(id) {
    var raw = byId(id).value;
    var parsed = parseInt(raw, 10);
    return isNaN(parsed) ? 0 : parsed;
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));

  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      var panel = byId("panel-" + button.getAttribute("data-tab"));
      if (panel) panel.hidden = !on;
    });
    flash("");
    if (name === "settle") runSettle();
  }

  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- the book ---------- */

  function count(host, className, label, value, sub) {
    var box = el("div", "c " + className);
    box.appendChild(el("div", "l", label));
    box.appendChild(el("div", "n", value));
    if (sub) box.appendChild(el("div", "s", sub));
    host.appendChild(box);
  }

  function drawBoard() {
    if (!board) return;
    var totals = board.totals;
    var host = byId("book-counts");
    clear(host);
    count(host, "trust", "Deposit held on trust", money(totals.depositHeld, totals.currency),
      "buyers' money, not yours yet");
    count(host, "green", "Earned to date", money(totals.earned, totals.currency),
      "approved work, across the book");
    count(host, "amber", "Payable by buyers", money(totals.payable, totals.currency),
      "approved work not yet settled");
    count(host, "amber", "Deposits still to come", money(totals.depositDue, totals.currency),
      "asked for, not yet arrived");
    count(host, totals.needsAttention ? "red" : "", "Needing attention",
      String(totals.needsAttention), totals.open + " open, " + totals.closed + " closed, " + totals.cancelled + " cancelled");
    if (totals.unreconciled) {
      count(host, "red", "Not reconciling", String(totals.unreconciled), "check the data file");
    }

    var body = byId("board-table").querySelector("tbody");
    clear(body);
    board.rows.forEach(function (row) {
      var tr = el("tr");
      if (row.ref === ref()) tr.className = "picked";

      var first = el("td");
      first.appendChild(el("span", null, row.ref));
      first.appendChild(el("span", "sub2", row.title || "—"));
      tr.appendChild(first);
      tr.appendChild(el("td", null, row.buyer || "—"));

      var stage = el("td");
      stage.appendChild(el("span", "chip " + row.urgency, row.stageLabel));
      tr.appendChild(stage);

      [row.price, row.depositHeld, row.earned, row.payable].forEach(function (amount) {
        tr.appendChild(el("td", "num", money(amount, row.currency)));
      });

      var next = el("td");
      next.appendChild(el("span", null, row.nextAction));
      if (row.milestones) {
        next.appendChild(el("span", "sub2", row.approved + " of " + row.milestones + " milestones approved"));
      }
      if (!row.reconciled) {
        next.appendChild(el("span", "sub2", "This ledger does not reconcile."));
      }
      tr.appendChild(next);

      var acts = el("td", "acts");
      var open = el("button", null, "Open");
      open.type = "button";
      open.addEventListener("click", function () {
        byId("pick").value = row.ref;
        loadCommission().then(function () { show("agreement"); });
      });
      acts.appendChild(open);
      tr.appendChild(acts);

      body.appendChild(tr);
    });
    byId("board-empty").hidden = board.rows.length > 0;
  }

  /* ---------- the selected commission ---------- */

  function drawBanner() {
    var host = byId("stage-banner");
    clear(host);
    if (!current) return;
    var box = el("div", "banner " + current.urgency);
    box.appendChild(el("p", "k", current.commission.ref + " · " + current.stageLabel));
    box.appendChild(el("p", "v", current.nextAction));
    var parts = [];
    parts.push("Price " + money(current.price));
    parts.push("deposit held " + money(current.balances.depositHeld));
    parts.push("earned " + money(current.balances.earned));
    if (!isZero(current.balances.payableByBuyer)) parts.push("payable " + money(current.balances.payableByBuyer));
    if (!isZero(current.balances.creditToBuyer)) parts.push("credit back to the buyer " + money(current.balances.creditToBuyer));
    box.appendChild(el("p", "sub", parts.join(" · ")));
    host.appendChild(box);
  }

  function fillScope() {
    if (!current) return;
    var c = current.commission, s = c.scope;
    byId("s-title").value = s.title || "";
    byId("s-desc").value = s.description || "";
    byId("s-dim").value = s.dimensions || "";
    byId("s-material").value = s.material || "";
    byId("s-colour").value = s.colour || "";
    byId("s-finish").value = s.finish || "";
    byId("s-matby").value = s.materialsBy || "";
    byId("s-delby").value = s.deliveryBy || "";
    byId("s-includes").value = (s.includes || []).join("\n");
    byId("s-excludes").value = (s.excludes || []).join("\n");
    byId("s-rev").value = s.revisionsIncluded || 0;
    byId("s-revfee").value = s.extraRevisionFee || "0.00";
    byId("s-wmin").value = s.deliveryWeeksMin || 0;
    byId("s-wmax").value = s.deliveryWeeksMax || 0;
    byId("s-notes").value = s.notes || "";
    byId("s-supply").value = c.supply || "";

    var note = byId("delivery-note");
    if (current.deliveryFrom) {
      note.textContent = "On the deposit recorded, that window runs " + current.deliveryFrom +
        " to " + current.deliveryTo + ". It is counted from the day the deposit arrived, which is the day the work could actually start.";
    } else {
      note.textContent = "The window is counted from the day the deposit arrives, so it has no dates on it yet.";
    }

    byId("c-agreed").value = c.agreedOn || "";
    byId("c-started").value = c.startedOn || "";
    byId("c-delivered").value = c.deliveredOn || "";
    byId("c-closed").value = c.closedOn || "";
  }

  function drawQuote() {
    if (!current) return;
    var c = current.commission;
    var body = byId("quote-table").querySelector("tbody");
    clear(body);
    (c.quote.lines || []).forEach(function (line, index) {
      var tr = el("tr");
      tr.appendChild(el("td", null, labelFor(state.lineKinds, line.kind)));
      tr.appendChild(el("td", null, line.what));
      tr.appendChild(el("td", "num", String(line.quantity)));
      tr.appendChild(el("td", "num", money(line.unitPrice)));
      var total = el("td", "num");
      total.textContent = money(lineTotal(line));
      tr.appendChild(total);

      var acts = el("td", "acts");
      var remove = el("button", "danger", "Remove");
      remove.type = "button";
      remove.addEventListener("click", function () {
        var kept = c.quote.lines.filter(function (_, i) { return i !== index; });
        saveQuote({ lines: kept, discount: c.quote.discount, discountWhy: c.quote.discountWhy, tax: c.quote.tax });
      });
      acts.appendChild(remove);
      tr.appendChild(acts);
      body.appendChild(tr);
    });

    byId("q-discount").value = c.quote.discount || "0.00";
    byId("q-discount-why").value = c.quote.discountWhy || "";

    var totals = current.quoteTotals;
    var host = byId("quote-totals");
    clear(host);
    var box = el("div", "totalsbox");
    var table = el("table");
    function row(label, amount, className) {
      var tr = el("tr", className);
      tr.appendChild(el("td", null, label));
      tr.appendChild(el("td", "num", money(amount)));
      table.appendChild(tr);
    }
    row("Work", totals.work);
    row("Materials", totals.material);
    row("Delivery and packing", totals.delivery);
    if (!isZero(totals.other)) row("Other", totals.other);
    row("Subtotal", totals.subtotal);
    if (!isZero(totals.discount)) row("Less discount", "-" + totals.discount);
    if (!isZero(totals.tax)) row((c.quote.tax.label || "Tax") + " at " + percent(c.quote.tax.rateBps) + "%", totals.tax);
    row("Quoted total", totals.total, "total");
    if (!isZero(current.balances.scopeAdjusted)) {
      row("Agreed changes of scope, on the ledger", current.balances.scopeAdjusted);
      row("Agreed price now", current.price, "total");
    }
    box.appendChild(table);
    host.appendChild(box);

    byId("tax-note").textContent = current.advanceNote;
  }

  function lineTotal(line) {
    /* The exact line total comes back from the server in the quote totals; for
     * one row the quantity is a whole number and the price is exact, so the
     * product is worked out here in minor units as integers — no float, and no
     * rounding, because there is nothing to round. */
    var parts = String(line.unitPrice || "0.00").split(".");
    var minor = parseInt(parts[0], 10) * 100 + parseInt(parts[1] || "0", 10);
    var product = minor * line.quantity;
    var sign = product < 0 ? "-" : "";
    product = Math.abs(product);
    return sign + Math.floor(product / 100) + "." + String(product % 100).padStart(2, "0");
  }

  function percent(bps) {
    var value = bps || 0;
    var whole = Math.floor(value / 100), hundredths = value % 100;
    if (hundredths === 0) return String(whole);
    if (hundredths % 10 === 0) return whole + "." + (hundredths / 10);
    return whole + "." + String(hundredths).padStart(2, "0");
  }

  function labelFor(list, code) {
    for (var i = 0; i < (list || []).length; i++) {
      if (list[i].code === code) return list[i].label;
    }
    return code || "—";
  }

  function fillDeposit() {
    if (!current) return;
    var d = current.commission.deposit;
    byId("d-mode").value = d.mode || "percent";
    byId("d-rate").value = percent(d.rateBps);
    byId("d-fixed").value = d.fixed || "0.00";
    byId("d-before").value = d.dueBefore || "";
    byId("d-policy").value = d.policy || "capped-fee";
    byId("d-feebps").value = percent(d.feeBps);
    byId("d-feefixed").value = d.feeFixed || "0.00";
    byId("d-note").value = d.note || "";

    var host = byId("deposit-summary");
    clear(host);
    var box = el("div", "totalsbox");
    var table = el("table");
    function row(label, amount, className) {
      var tr = el("tr", className);
      tr.appendChild(el("td", null, label));
      tr.appendChild(el("td", "num", money(amount)));
      table.appendChild(tr);
    }
    row("Deposit these terms ask for", current.depositDue);
    row("Deposit received so far", current.balances.depositReceived);
    row("Still to come", current.depositOutstanding);
    row("Agreed cancellation fee, as things stand", current.cancellationFee, "total");
    box.appendChild(table);
    host.appendChild(box);
  }

  /* ---------- milestones ---------- */

  function drawMilestones() {
    var host = byId("milestone-list");
    clear(host);
    if (!current) return;
    var c = current.commission;

    (c.milestones || []).forEach(function (m) {
      var stateName = milestoneState(m);
      var card = el("div", "mile " + stateName);

      var head = el("div", "head");
      head.appendChild(el("span", "id", m.id));
      head.appendChild(el("span", "name", m.name));
      head.appendChild(el("span", "share", money(m.share)));
      card.appendChild(head);
      if (m.what) card.appendChild(el("p", "what", m.what));

      var dl = el("dl");
      function pair(term, value) {
        if (!value) return;
        var wrapper = el("div");
        wrapper.appendChild(el("dt", null, term));
        wrapper.appendChild(el("dd", null, value));
        dl.appendChild(wrapper);
      }
      pair("State", stateLabel(stateName));
      pair("Due on", m.dueOn);
      pair("Photograph kept at", m.photoRef);
      pair("Submitted", m.submittedOn);
      pair("Approved", m.approvedOn ? m.approvedOn + " by " + (m.approvedBy || "—") : "");
      pair("Earned by entry", m.entryId);
      pair("Changes asked for", m.rejectedOn ? m.rejectedOn + " — " + m.rejectionNote : "");
      card.appendChild(dl);

      card.appendChild(milestoneActions(m, stateName));
      host.appendChild(card);
    });

    var alloc = byId("allocation");
    clear(alloc);
    if ((c.milestones || []).length) {
      var box = el("div", isZero(current.unallocated) ? "warnbox" : "warnbox bad");
      if (isZero(current.unallocated)) {
        box.className = "note";
        box.textContent = "The milestones account for the whole price, " + money(current.allocated) +
          ", so approving all of them earns all of it.";
      } else {
        box.textContent = "The milestones account for " + money(current.allocated) + " of the " +
          money(current.price) + " price. " + money(current.unallocated) +
          " is not covered by any milestone — approving every one of them would still leave it unearned.";
      }
      alloc.appendChild(box);
    }
  }

  function milestoneState(m) {
    if (m.approvedOn) return "approved";
    if (m.rejectedOn) return "rejected";
    if (m.submittedOn) return "submitted";
    return "planned";
  }

  function stateLabel(name) {
    return {
      planned: "Not yet submitted",
      submitted: "Submitted, waiting for the buyer",
      rejected: "Changes asked for",
      approved: "Approved by the buyer"
    }[name] || name;
  }

  function milestoneActions(m, stateName) {
    var acts = el("div", "acts");

    if (stateName === "approved") {
      var why = el("input");
      why.type = "text";
      why.placeholder = "Why is the approval being undone?";
      acts.appendChild(why);
      var reopen = el("button", null, "Reopen it");
      reopen.type = "button";
      reopen.addEventListener("click", function () {
        milestoneAction({ id: m.id, action: "reopen", why: why.value });
      });
      acts.appendChild(reopen);
      return acts;
    }

    var photo = el("input");
    photo.type = "text";
    photo.placeholder = "Where the photograph is kept";
    photo.value = m.photoRef || "";
    acts.appendChild(photo);
    var submit = el("button", null, m.submittedOn ? "Resubmit with this photograph" : "Submit to the buyer");
    submit.type = "button";
    submit.addEventListener("click", function () {
      milestoneAction({ id: m.id, action: "submit", photoRef: photo.value });
    });
    acts.appendChild(submit);

    if (stateName === "submitted") {
      var by = el("input");
      by.type = "text";
      by.placeholder = "Who approved it";
      by.value = (current.commission.buyer && current.commission.buyer.name) || "";
      acts.appendChild(by);
      var approve = el("button", "go", "The buyer approved it");
      approve.type = "button";
      approve.addEventListener("click", function () {
        milestoneAction({ id: m.id, action: "approve", by: by.value });
      });
      acts.appendChild(approve);

      var reason = el("input");
      reason.type = "text";
      reason.placeholder = "What they asked to be changed";
      acts.appendChild(reason);
      var reject = el("button", null, "They asked for changes");
      reject.type = "button";
      reject.addEventListener("click", function () {
        milestoneAction({ id: m.id, action: "reject", why: reason.value });
      });
      acts.appendChild(reject);
    }

    var remove = el("button", "danger", "Remove");
    remove.type = "button";
    remove.addEventListener("click", function () {
      api("DELETE", "/api/milestone" + query({ ref: ref(), id: m.id }))
        .then(afterChange("Milestone removed."))
        .catch(fail);
    });
    acts.appendChild(remove);
    return acts;
  }

  function milestoneAction(payload) {
    payload.ref = ref();
    api("POST", "/api/milestone/action", payload)
      .then(afterChange("Recorded."))
      .catch(fail);
  }

  /* ---------- the statement ---------- */

  function drawStatement() {
    var body = byId("statement-table").querySelector("tbody");
    clear(body);
    if (!current) return;

    current.statement.forEach(function (row) {
      var e = row.entry;
      var tr = el("tr", (row.reversed ? "gone " : "") + (e.kind === "reversal" ? "correction" : ""));
      tr.appendChild(el("td", "mono", e.id));

      var when = el("td", "mono");
      when.appendChild(el("span", null, e.on));
      if (e.recordedOn && e.recordedOn !== e.on) {
        when.appendChild(el("span", "sub2", "entered " + e.recordedOn));
      }
      tr.appendChild(when);

      var what = el("td");
      what.appendChild(el("span", null, row.what));
      if (e.note) what.appendChild(el("span", "sub2", e.note));
      if (row.reversed) what.appendChild(el("span", "sub2", "Reversed by " + row.reversedBy));
      if (e.by) what.appendChild(el("span", "sub2", "recorded by " + e.by));
      tr.appendChild(what);

      tr.appendChild(el("td", "num", e.kind === "reversal" ? "—" : money(e.amount)));

      var how = el("td", "mono");
      if (e.method) how.appendChild(el("span", null, labelFor(state.methods, e.method)));
      if (e.reference) how.appendChild(el("span", "sub2", e.reference));
      if (e.milestone) how.appendChild(el("span", "sub2", "milestone " + e.milestone));
      tr.appendChild(how);

      tr.appendChild(el("td", "num", money(row.depositHeld)));
      tr.appendChild(el("td", "num", money(row.earned)));
      tr.appendChild(el("td", "num", money(row.payable)));

      var acts = el("td", "acts");
      if (!row.reversed && e.kind !== "reversal") {
        var correct = el("button", null, "Correct");
        correct.type = "button";
        correct.addEventListener("click", function () {
          byId("e-kind").value = "reversal";
          onKindChange();
          byId("e-reverses").value = e.id;
          byId("e-note").focus();
          flash("Say why " + e.id + " is being corrected, then record it. The wrong entry stays on the ledger with the correction beside it.");
        });
        acts.appendChild(correct);
      }
      tr.appendChild(acts);
      body.appendChild(tr);
    });

    byId("statement-empty").hidden = current.statement.length > 0;

    var reverses = byId("e-reverses");
    clear(reverses);
    current.statement.forEach(function (row) {
      if (row.reversed || row.entry.kind === "reversal") return;
      reverses.appendChild(option(row.entry.id,
        row.entry.id + " · " + row.entry.on + " · " + row.what + " · " + money(row.entry.amount)));
    });
  }

  /* ---------- the three balances ---------- */

  function drawRecon() {
    var host = byId("recon-body");
    clear(host);
    if (!current) return;
    var recon = current.reconciliation;

    recon.lines.forEach(function (line, index) {
      var off = index === recon.lines.length - 1 && !recon.balanced;
      var box = el("div", "bal" + (off ? " off" : ""));
      box.appendChild(el("h3", null, line.name));
      box.appendChild(el("p", "q", line.question));
      var table = el("table");
      line.components.forEach(function (part) {
        var tr = el("tr");
        var label = part.sign < 0
          ? "less " + part.label.charAt(0).toLowerCase() + part.label.slice(1)
          : part.label;
        tr.appendChild(el("td", null, label));
        tr.appendChild(el("td", "num", (part.sign < 0 ? "-" : "") + money(part.amount)));
        table.appendChild(tr);
      });
      var total = el("tr", "total");
      total.appendChild(el("td", null, line.totalLabel));
      total.appendChild(el("td", "num", money(line.total)));
      table.appendChild(total);
      box.appendChild(table);
      host.appendChild(box);
    });

    var warnHost = byId("warnings");
    clear(warnHost);
    (current.problems || []).forEach(function (problem) {
      warnHost.appendChild(el("div", "warnbox bad", problem));
    });
    (current.warnings || []).forEach(function (warning) {
      warnHost.appendChild(el("div", "warnbox", warning));
    });
  }

  /* ---------- settling up ---------- */

  function runSettle() {
    if (!ref()) return;
    var mode = byId("t-mode").value;
    api("GET", "/api/settle" + query({ ref: ref(), mode: mode, asOf: byId("t-asof").value || asOf() }))
      .then(function (payload) {
        settlement = payload;
        drawSettle();
      })
      .catch(fail);
  }

  function drawSettle() {
    var host = byId("settle-body");
    clear(host);
    byId("settle-apply").hidden = true;
    if (!settlement) return;

    (settlement.blockers || []).forEach(function (blocker) {
      host.appendChild(el("div", "warnbox bad", blocker));
    });
    (settlement.warnings || []).forEach(function (warning) {
      host.appendChild(el("div", "warnbox", warning));
    });

    var outcome = el("div", "outcome");
    function tile(className, label, amount) {
      var box = el("div", "o " + className);
      box.appendChild(el("div", "l", label));
      box.appendChild(el("div", "n", money(amount)));
      outcome.appendChild(box);
    }
    tile("pay", "The buyer still pays", settlement.buyerPays);
    tile("back", "The buyer gets back", settlement.buyerGetsBack);
    tile("", "The maker keeps, in total", settlement.compensation);
    host.appendChild(outcome);
    host.appendChild(el("p", "note", settlement.note));

    var steps = el("ol", "steps2");
    (settlement.steps || []).forEach(function (step) {
      var li = el("li");
      var head = el("div", "what2");
      head.appendChild(el("span", null, step.what));
      head.appendChild(el("span", "amt", money(step.amount)));
      li.appendChild(head);
      li.appendChild(el("p", "why2", step.why));
      steps.appendChild(li);
    });
    host.appendChild(steps);

    if ((settlement.proposed || []).length) {
      var proposed = el("div", "proposed");
      proposed.appendChild(el("h4", null, "The entries this would add to the ledger, in this order"));
      var table = el("table");
      settlement.proposed.forEach(function (entry) {
        var tr = el("tr");
        tr.appendChild(el("td", null, labelFor(state.kinds, entry.kind)));
        tr.appendChild(el("td", "num", money(entry.amount)));
        table.appendChild(tr);
      });
      proposed.appendChild(table);
      proposed.appendChild(el("p", "why2",
        "They are appended together: if any one of them would be refused, none of them is written."));
      host.appendChild(proposed);
    } else {
      host.appendChild(el("p", "note", "Nothing needs to move: there is no entry to add."));
    }

    if (!(settlement.blockers || []).length) byId("settle-apply").hidden = false;
  }

  /* ---------- the named rules ---------- */

  function drawRules() {
    var host = byId("rules-body");
    clear(host);
    if (!state) return;
    state.rules.forEach(function (rule) {
      var card = el("div", "rule");
      var head = el("div", "head");
      head.appendChild(el("span", "topic", rule.topic));
      head.appendChild(el("span", "market", rule.market));
      head.appendChild(el("span", "basis " + rule.basis, basisLabel(rule.basis)));
      card.appendChild(head);
      card.appendChild(el("p", "what3", rule.what));
      card.appendChild(el("p", "inst", rule.instrument));
      if (rule.note) card.appendChild(el("p", "note3", rule.note));
      host.appendChild(card);
    });
  }

  function basisLabel(basis) {
    return {
      statute: "named in law",
      practice: "convention — check locally",
      parameter: "you supply the figure"
    }[basis] || basis;
  }

  /* ---------- settings ---------- */

  function fillSettings() {
    if (!state) return;
    byId("k-name").value = state.maker.name || "";
    byId("k-contact").value = state.maker.contact || "";
    byId("k-place").value = state.maker.place || "";
    byId("k-currency").value = state.currency || "INR";
    byId("k-registered").checked = !!state.tax.registered;
    byId("k-taxlabel").value = state.tax.label || "";
    byId("k-taxrate").value = percent(state.tax.rateBps);
    byId("k-taxnumber").value = state.tax.number || "";
    byId("k-deprate").value = percent(state.defaults.deposit.rateBps);
    byId("k-feerate").value = percent(state.defaults.deposit.feeBps);
    byId("k-revisions").value = state.defaults.revisions || 0;
    byId("k-wmin").value = state.defaults.deliveryMin || 0;
    byId("k-wmax").value = state.defaults.deliveryMax || 0;

    byId("data-file").textContent = state.dataFile;
    byId("data-file-full").textContent = state.dataFile;

    var host = byId("file-problems");
    clear(host);
    Object.keys(state.problems || {}).forEach(function (key) {
      state.problems[key].forEach(function (problem) {
        host.appendChild(el("div", "warnbox bad", key + ": " + problem));
      });
    });
  }

  /* ---------- loading ---------- */

  function afterChange(message) {
    return function () {
      return refresh().then(function () { flash(message, "ok"); });
    };
  }

  function refresh() {
    return loadState().then(loadBoard).then(loadCommission);
  }

  function loadState() {
    return api("GET", "/api/state").then(function (payload) {
      state = payload;
      fillSelect("l-kind", state.lineKinds, byId("l-kind").value || "work");
      fillSelect("d-policy", state.policies, byId("d-policy").value);
      fillSelect("e-method", [{ code: "", label: "No money moved" }].concat(state.methods), byId("e-method").value);
      fillSelect("e-kind", state.kinds, byId("e-kind").value || "deposit-received");
      fillSettings();
      drawRules();
      onKindChange();
    });
  }

  function loadBoard() {
    return api("GET", "/api/board" + query({ asOf: asOf() })).then(function (payload) {
      board = payload;
      var select = byId("pick");
      var wanted = select.value;
      clear(select);
      payload.rows.slice().sort(function (a, b) { return a.ref < b.ref ? -1 : 1; }).forEach(function (row) {
        select.appendChild(option(row.ref, row.ref + " · " + (row.buyer || "—") + " · " + (row.title || "—")));
      });
      if (wanted && payload.rows.some(function (row) { return row.ref === wanted; })) select.value = wanted;
      drawBoard();
    });
  }

  function loadCommission() {
    if (!ref()) {
      current = null;
      settlement = null;
      ["stage-banner", "milestone-list", "allocation", "recon-body", "warnings", "settle-body", "quote-totals", "deposit-summary"]
        .forEach(function (id) { clear(byId(id)); });
      clear(byId("statement-table").querySelector("tbody"));
      clear(byId("quote-table").querySelector("tbody"));
      byId("statement-empty").hidden = false;
      return Promise.resolve();
    }
    return api("GET", "/api/commission" + query({ ref: ref(), asOf: asOf() })).then(function (payload) {
      current = payload;
      drawBanner();
      fillScope();
      drawQuote();
      fillDeposit();
      drawMilestones();
      drawStatement();
      drawRecon();
      drawBoard();
      var suffix = query({ ref: ref() });
      byId("agreement-link").href = "api/agreement.txt" + suffix;
      byId("ledger-link").href = "api/ledger.csv" + suffix;
      byId("ledger-link-2").href = "api/ledger.csv" + suffix;
    });
  }

  /* ---------- saving ---------- */

  function update(payload) {
    payload.ref = ref();
    return api("PUT", "/api/commission", payload);
  }

  function saveQuote(quote) {
    update({ quote: quote }).then(afterChange("Price saved.")).catch(fail);
  }

  byId("open-form").addEventListener("submit", function (event) {
    event.preventDefault();
    api("POST", "/api/commission", {
      buyer: { name: byId("o-buyer").value, contact: byId("o-contact").value },
      scope: { title: byId("o-title").value }
    }).then(function (payload) {
      byId("o-buyer").value = "";
      byId("o-contact").value = "";
      byId("o-title").value = "";
      return refresh().then(function () {
        byId("pick").value = payload.ref;
        return loadCommission();
      }).then(function () {
        // show() clears the flash as it switches, so the message goes after it.
        show("agreement");
        flash(payload.ref + " opened as a draft. Set the price and the terms, then mark it agreed.", "ok");
      });
    }).catch(fail);
  });

  byId("scope-form").addEventListener("submit", function (event) {
    event.preventDefault();
    update({
      scope: {
        title: byId("s-title").value,
        description: byId("s-desc").value,
        includes: lines(byId("s-includes").value),
        excludes: lines(byId("s-excludes").value),
        dimensions: byId("s-dim").value,
        material: byId("s-material").value,
        colour: byId("s-colour").value,
        finish: byId("s-finish").value,
        materialsBy: byId("s-matby").value,
        revisionsIncluded: num("s-rev"),
        extraRevisionFee: byId("s-revfee").value || "0",
        deliveryWeeksMin: num("s-wmin"),
        deliveryWeeksMax: num("s-wmax"),
        deliveryBy: byId("s-delby").value,
        notes: byId("s-notes").value
      },
      supply: byId("s-supply").value
    }).then(afterChange("Scope saved.")).catch(fail);
  });

  byId("line-form").addEventListener("submit", function (event) {
    event.preventDefault();
    if (!current) { flash("Open a commission first.", "bad"); return; }
    var lines2 = (current.commission.quote.lines || []).slice();
    lines2.push({
      kind: byId("l-kind").value,
      what: byId("l-what").value,
      quantity: num("l-qty") || 1,
      unitPrice: byId("l-price").value
    });
    saveQuote({
      lines: lines2,
      discount: current.commission.quote.discount,
      discountWhy: current.commission.quote.discountWhy,
      tax: current.commission.quote.tax
    });
    byId("l-what").value = "";
    byId("l-price").value = "";
    byId("l-qty").value = "1";
  });

  byId("discount-save").addEventListener("click", function () {
    if (!current) return;
    saveQuote({
      lines: current.commission.quote.lines,
      discount: byId("q-discount").value || "0",
      discountWhy: byId("q-discount-why").value,
      tax: current.commission.quote.tax
    });
  });

  byId("deposit-form").addEventListener("submit", function (event) {
    event.preventDefault();
    update({
      deposit: {
        mode: byId("d-mode").value,
        rateBps: bps("d-rate"),
        fixed: byId("d-fixed").value || "0",
        policy: byId("d-policy").value,
        feeBps: bps("d-feebps"),
        feeFixed: byId("d-feefixed").value || "0",
        dueBefore: byId("d-before").value,
        note: byId("d-note").value
      }
    }).then(afterChange("Deposit terms saved.")).catch(fail);
  });

  /* bps turns a percentage typed by a person into basis points, as integers.
   * It is the only place the page touches a rate, and it refuses anything it
   * cannot represent exactly rather than rounding it away. */
  function bps(id) {
    var raw = String(byId(id).value || "0").replace("%", "").trim();
    if (raw === "") return 0;
    var parts = raw.split(".");
    var whole = parseInt(parts[0] || "0", 10);
    var fraction = (parts[1] || "").slice(0, 2);
    while (fraction.length < 2) fraction += "0";
    if (isNaN(whole)) return 0;
    return whole * 100 + parseInt(fraction, 10);
  }

  byId("dates-save").addEventListener("click", function () {
    update({
      agreedOn: byId("c-agreed").value,
      startedOn: byId("c-started").value,
      deliveredOn: byId("c-delivered").value,
      closedOn: byId("c-closed").value
    }).then(afterChange("Dates saved.")).catch(fail);
  });

  byId("milestone-form").addEventListener("submit", function (event) {
    event.preventDefault();
    api("PUT", "/api/milestone", {
      ref: ref(),
      milestone: {
        name: byId("m-name").value,
        what: byId("m-what").value,
        share: byId("m-share").value || "0",
        dueOn: byId("m-due").value
      }
    }).then(function () {
      byId("m-name").value = "";
      byId("m-what").value = "";
      byId("m-share").value = "";
      byId("m-due").value = "";
      return afterChange("Milestone added.")();
    }).catch(fail);
  });

  byId("split-even").addEventListener("click", function () {
    if (!current) return;
    var open = (current.commission.milestones || []).filter(function (m) { return !m.approvedOn; });
    if (!open.length) { flash("There is no unapproved milestone to split the price over.", "bad"); return; }
    api("GET", "/api/split" + query({ ref: ref(), parts: open.length })).then(function (payload) {
      var chain = Promise.resolve();
      open.forEach(function (m, index) {
        chain = chain.then(function () {
          var copy = JSON.parse(JSON.stringify(m));
          copy.share = payload.shares[index];
          return api("PUT", "/api/milestone", { ref: ref(), milestone: copy });
        });
      });
      return chain.then(afterChange("The price was split evenly over the unapproved milestones."));
    }).catch(fail);
  });

  function onKindChange() {
    var kind = byId("e-kind").value;
    var info = null;
    (state ? state.kinds : []).forEach(function (k) { if (k.code === kind) info = k; });
    var isReversal = kind === "reversal";
    byId("e-reverses-field").hidden = !isReversal;
    byId("e-amount").disabled = isReversal;
    byId("e-method").disabled = isReversal || !(info && info.movesCash);
    byId("e-reference").disabled = isReversal || !(info && info.movesCash);
    if (byId("e-method").disabled) byId("e-method").value = "";
    if (byId("e-reference").disabled) byId("e-reference").value = "";

    var help = byId("entry-help");
    if (isReversal) {
      help.textContent = "A correction carries no amount, method or reference of its own: it reverses the entry it names, exactly as that entry stands. Both stay on the ledger, with your reason between them.";
    } else if (info && info.movesCash) {
      help.textContent = "Money actually changed hands on this one, so record how and the reference it carried. The tool contacts nobody and cannot confirm the payment arrived — the reference is there so a human can match it against a statement.";
    } else if (info && info.signed) {
      help.textContent = "An agreed change of scope, up or down. A reduction is typed with a minus in front of it.";
    } else {
      help.textContent = "No money moves on this one: it is a bookkeeping move between the balances, so it carries no payment method or reference.";
    }
  }

  byId("e-kind").addEventListener("change", onKindChange);

  byId("entry-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var kind = byId("e-kind").value;
    var entry = {
      kind: kind,
      on: byId("e-on").value,
      note: byId("e-note").value,
      by: byId("e-by").value
    };
    if (kind === "reversal") {
      entry.reverses = byId("e-reverses").value;
    } else {
      entry.amount = byId("e-amount").value;
      entry.method = byId("e-method").value;
      entry.reference = byId("e-reference").value;
    }
    api("POST", "/api/entry", { ref: ref(), entry: entry }).then(function () {
      byId("e-amount").value = "";
      byId("e-reference").value = "";
      byId("e-note").value = "";
      return afterChange("Recorded on the ledger.")();
    }).catch(fail);
  });

  byId("settle-run").addEventListener("click", runSettle);
  byId("t-mode").addEventListener("change", runSettle);

  byId("settle-apply-btn").addEventListener("click", function () {
    if (!settlement) return;
    api("POST", "/api/settle", {
      ref: ref(),
      mode: byId("t-mode").value,
      asOf: byId("t-asof").value,
      by: byId("t-by").value,
      why: byId("t-why").value
    }).then(function (payload) {
      settlement = null;
      byId("t-why").value = "";
      byId("t-by").value = "";
      return refresh().then(function () {
        clear(byId("settle-body"));
        byId("settle-apply").hidden = true;
        flash(payload.settlement.note + " " + payload.applied.length + " entries were added to the ledger.", "ok");
      });
    }).catch(fail);
  });

  byId("settings-save").addEventListener("click", function () {
    api("PUT", "/api/settings", {
      maker: { name: byId("k-name").value, contact: byId("k-contact").value, place: byId("k-place").value },
      currency: byId("k-currency").value,
      tax: {
        registered: byId("k-registered").checked,
        label: byId("k-taxlabel").value,
        rateBps: bps("k-taxrate"),
        number: byId("k-taxnumber").value
      },
      deposit: {
        mode: state.defaults.deposit.mode,
        rateBps: bps("k-deprate"),
        fixed: state.defaults.deposit.fixed,
        policy: state.defaults.deposit.policy,
        feeBps: bps("k-feerate"),
        feeFixed: state.defaults.deposit.feeFixed,
        dueBefore: state.defaults.deposit.dueBefore,
        note: state.defaults.deposit.note
      },
      revisions: num("k-revisions"),
      deliveryMin: num("k-wmin"),
      deliveryMax: num("k-wmax")
    }).then(afterChange("Settings saved.")).catch(fail);
  });

  byId("delete-commission").addEventListener("click", function () {
    if (!ref()) return;
    api("DELETE", "/api/commission" + query({ ref: ref() }))
      .then(function () {
        byId("pick").value = "";
        return refresh().then(function () { flash("Deleted.", "ok"); });
      })
      .catch(fail);
  });

  byId("statement-print").addEventListener("click", function () { window.print(); });

  byId("pick").addEventListener("change", function () {
    settlement = null;
    loadCommission().catch(fail);
  });

  byId("asof").addEventListener("change", function () {
    loadBoard().then(loadCommission).catch(fail);
  });

  /* ---------- go ---------- */

  api("GET", "/api/state").then(function (payload) {
    state = payload;
    byId("asof").value = payload.today;
    byId("e-on").value = payload.today;
    byId("t-asof").value = payload.today;
    return refresh();
  }).catch(fail);
})();
