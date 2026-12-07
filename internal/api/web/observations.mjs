import {bounds, button, definitions, element, fillSelect, labelStatus, queryPath, table, trialPath} from "./view.mjs";

const PAGE_SIZE = 25;

export class ObservationsView {
  constructor(form, result, total, pager, details, download) {
    Object.assign(this, {form, result, total, pager, details, download});
    this.observations = [];
    this.page = 0;
    this.selected = "";
    form.addEventListener("submit", event => event.preventDefault());
    form.addEventListener("input", () => {
      this.page = 0;
      this.render();
    });
  }

  load(snapshot, changed) {
    const {brief, review} = snapshot;
    if (changed) {
      this.form.reset();
      this.selected = "";
      this.page = 0;
    }
    const fields = this.form.elements;
    fillSelect(fields.lane, [
      ["-start", "Reference start"],
      ...brief.lanes.map(row => [row.lane, row.lane]),
    ], "All lanes");
    fillSelect(fields.source, brief.sources.map(row => [row.source.id, row.source.id]), "All sources");
    this.brief = brief;
    this.observations = review.replay.observations || [];
    this.render();
  }

  choose(id) {
    const index = this.observations.findIndex(item => item.signal.id === id);
    if (index < 0) {
      return false;
    }
    this.form.reset();
    const fields = this.form.elements;
    fields.lane.value = "";
    fields.source.value = "";
    this.page = Math.floor(index / PAGE_SIZE);
    this.selected = id;
    this.render();
    this.details.focus();
    return true;
  }

  filtered() {
    const {lane, source, status, search} = Object.fromEntries(new FormData(this.form));
    const term = search.trim().toLowerCase();
    return this.observations.filter(item => {
      return (!lane || (item.signal.lane ?? "-start") === lane)
        && (!source || item.signal.source === source)
        && (!status || item.status === status)
        && (!term || item.signal.id.toLowerCase().includes(term));
    });
  }

  render() {
    const query = Object.fromEntries(new FormData(this.form));
    this.download.href = queryPath(trialPath(this.brief.trial, "/workshop/readings.csv"), {
      ...query, revision: this.brief.revision,
    });
    const filtered = this.filtered();
    const pages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
    this.page = Math.min(this.page, pages - 1);
    const low = this.page * PAGE_SIZE;
    const listing = filtered.slice(low, low + PAGE_SIZE);
    const rows = listing.map(item => {
      const signal = item.signal;
      const inspect = button(signal.id, () => {
        this.selected = signal.id;
        this.render();
        this.details.focus();
      });
      inspect.setAttribute("aria-pressed", String(this.selected === signal.id));
      const signalCell = element("span", undefined, "signal-cell");
      signalCell.append(inspect);
      if (item.dispute) {
        const flag = element("span", item.dispute.label || "对时争议", "dispute-badge dispute-badge-static");
        flag.title = item.dispute.reason || "Time-sync dispute";
        signalCell.append(flag);
      }
      return [signalCell, signal.lane, signal.source, signal.kind, signal.raw, bounds(item.time), labelStatus(item.status)];
    });
    this.result.replaceChildren(table(
      ["Signal", "Lane", "Source", "Event", "Original reading", "Reference", "Mapping"],
      rows, "Original observations", "No observations match these filters.",
    ));
    this.total.textContent = filtered.length
      ? `Showing ${low + 1}–${low + listing.length} of ${filtered.length} matching signals.`
      : "No matching signals.";
    this.renderPager(pages);
    this.renderDetails(listing.find(item => item.signal.id === this.selected));
  }

  renderPager(pages) {
    const prior = button("Previous", () => {
      this.page -= 1;
      this.render();
      this.pager.firstElementChild?.focus();
    });
    prior.disabled = this.page === 0;
    const next = button("Next", () => {
      this.page += 1;
      this.render();
      this.pager.lastElementChild?.focus();
    });
    next.disabled = this.page + 1 === pages;
    this.pager.hidden = pages < 2;
    this.pager.replaceChildren(prior, element("span", `Page ${this.page + 1} of ${pages}`), next);
  }

  renderDetails(item) {
    this.details.hidden = !item;
    if (!item) {
      this.details.replaceChildren();
      return;
    }
    const {signal, time} = item;
    this.details.tabIndex = -1;
    const children = [
      element("h3", `Signal ${signal.id}`),
      definitions([
        ["Original reading", signal.raw],
        ["Source", signal.source],
        ["Lane", signal.lane ?? "Reference start"],
        ["Reference interval", bounds(time)],
        ["Clock status", labelStatus(item.status)],
        ["Calibration marks", item.marks?.join(", ") || "—"],
      ]),
    ];
    if (item.conversion) {
      const conv = item.conversion;
      children.push(element("h4", "Two-segment clock conversion"));
      const hopRows = (conv.hops ?? []).map(hop => [
        hop.leg,
        `${hop.from_source} → ${hop.to_source}`,
        hop.mark_ids?.join(", ") || "—",
        bounds(hop.input_native),
        bounds(hop.output_native),
        hop.covered ? "Covered" : `Not covered · ${labelStatus(hop.status)}`,
      ]);
      children.push(table(
        ["Segment", "Route", "Marker IDs", "Input interval", "Output interval", "Coverage"],
        hopRows, "Conversion segments", "No conversion segments.",
      ));
      if (conv.direct) {
        const direct = conv.direct;
        children.push(definitions([
          ["Far direct check", labelStatus(direct.status)],
          ["Far direct interval", bounds(direct.time)],
          ["Far direct marks", direct.mark_ids?.join(", ") || "—"],
          ["Intervals compatible", direct.status !== "mapped"
            ? "Direct check unavailable"
            : (direct.compatible ? "Yes" : "No · 对时争议")],
        ]));
      }
    }
    if (item.dispute) {
      const d = item.dispute;
      const box = element("div", undefined, "dispute-card detail-dispute");
      const head = element("div", undefined, "dispute-head");
      head.append(
        element("span", d.label || "对时争议", "dispute-badge dispute-badge-static"),
        element("strong", `${d.code} · ${d.signal}`),
      );
      box.append(head);
      box.append(element("p", d.reason || "The two clock conversions yield incompatible times.", "dispute-reason"));
      box.append(definitions([
        ["Via-near chain interval", bounds(d.chain_time_ms)],
        ["Far direct interval", bounds(d.direct_time_ms)],
        ["Overlap flash marks (segment 1)", d.chain_mark_ids?.join(", ") || "—"],
        ["Near reference marks (segment 2)", d.near_mark_ids?.join(", ") || "—"],
        ["Far direct marks", d.direct_mark_ids?.join(", ") || "—"],
      ]));
      children.push(box);
    }
    this.details.replaceChildren(...children);
  }
}

