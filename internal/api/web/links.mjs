import {bounds, element, queryPath, table, trialPath} from "./view.mjs";

const GROUP_TITLES = {
  overlap_flash_pair: "Segment 1 · Two shared overlap flashes (far frame → near frame)",
  near_reference_calibration: "Segment 2 · Near camera reference marks (near frame → reference ms)",
};

function definitionList(entries) {
  const list = element("dl", undefined, "data-list");
  for (const [key, value] of entries) {
    list.append(element("dt", key));
    const dd = element("dd");
    if (value instanceof Node) {
      dd.append(value);
    } else {
      dd.textContent = value ?? "—";
    }
    list.append(dd);
  }
  return list;
}

function idChips(ids) {
  const wrap = element("span", undefined, "id-chips");
  for (const id of ids ?? []) {
    wrap.append(element("code", id, "id-chip"));
  }
  if (!ids?.length) {
    wrap.textContent = "—";
  }
  return wrap;
}

function markerGroupTable(group) {
  if (group.role === "overlap_flash_pair") {
    const rows = (group.marks ?? []).map(mark => [mark.id, mark.raw, mark.paired_raw ?? "—"]);
    return table(
      ["Overlap flash mark", "Far camera frame", "Near camera frame"],
      rows,
      `Marker group ${group.role}`,
      "No overlap flash marks recorded.",
    );
  }
  const rows = (group.marks ?? []).map(mark => [mark.id, mark.raw, bounds(mark.reference)]);
  return table(
    ["Reference mark", "Near native frame", "Reference interval"],
    rows,
    `Marker group ${group.role}`,
    "No reference marks recorded.",
  );
}

function chainCard(chain) {
  const card = element("article", undefined, "subpanel chain-card");
  const head = element("div", undefined, "chain-head");
  head.append(
    element("h3", `Chain ${chain.id}`),
    element("span", `${chain.far_source} → ${chain.near_source} → reference clock`, "chain-route"),
  );
  card.append(head);
  for (const group of chain.mark_groups ?? []) {
    card.append(element("h4", GROUP_TITLES[group.role] || group.role));
    card.append(markerGroupTable(group));
  }
  if (chain.far_direct_marks?.length) {
    card.append(element("h4", "Far camera direct marks · independent dispute cross-check"));
    const rows = chain.far_direct_marks.map(mark => [mark.id, mark.raw, bounds(mark.reference)]);
    card.append(table(
      ["Direct mark", "Far native frame", "Reference interval"],
      rows,
      "Far direct calibration marks",
      "",
    ));
  }
  return card;
}

function disputeCard(dispute) {
  const card = element("article", undefined, "subpanel dispute-card");
  const head = element("div", undefined, "dispute-head");
  const badge = element("span", dispute.label || "对时争议", "dispute-badge dispute-badge-static");
  head.append(
    badge,
    element("h3", `${dispute.lane} · leg ${dispute.leg} · ${dispute.where} signal`, "dispute-title"),
  );
  card.append(head);
  card.append(element("p", dispute.reason || "The two clock conversions give incompatible times.", "dispute-reason"));
  card.append(definitionList([
    ["Affected signal", dispute.signal],
    ["Conversion chain", `${dispute.chain_id} (${dispute.far_source} via ${dispute.near_source})`],
    ["Via-near chain interval", bounds(dispute.chain_time_ms)],
    ["Far direct interval", bounds(dispute.direct_time_ms)],
    ["Overlap flash marks (segment 1)", idChips(dispute.chain_mark_ids)],
    ["Near reference marks (segment 2)", idChips(dispute.near_mark_ids)],
    ["Far direct marks", idChips(dispute.direct_mark_ids)],
    ["Dispute code", dispute.code],
  ]));
  return card;
}

export class LinksView {
  constructor(chainsOutput, disputesOutput, chainsExport, disputesExport) {
    Object.assign(this, {chainsOutput, disputesOutput, chainsExport, disputesExport});
  }

  load(snapshot) {
    const {brief, review} = snapshot;
    const revision = {revision: brief.revision};
    this.chainsExport.href = queryPath(trialPath(brief.trial, "/workshop/chains.csv"), revision);
    this.disputesExport.href = queryPath(trialPath(brief.trial, "/workshop/disputes.csv"), revision);

    const chains = brief.chains?.length ? brief.chains : (review.replay.chains ?? []);
    this.chainsOutput.replaceChildren(
      ...(chains.length
        ? chains.map(chainCard)
        : [element("p", "This trial has no camera conversion chains; every video source calibrates directly.", "empty")]),
    );

    const disputes = (review.replay.boundaries ?? []).flatMap(boundary => boundary.disputes ?? []);
    this.disputesOutput.replaceChildren(
      ...(disputes.length
        ? disputes.map(disputeCard)
        : [element(
            "p",
            "No time-sync disputes in this trial: chained intervals agree with the far cameras’ own direct marks, or no direct marks exist.",
            "empty",
          )]),
    );
  }
}
