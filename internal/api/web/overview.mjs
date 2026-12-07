import {bounds, button, labelStatus, metric, table} from "./view.mjs";

function pickControl(pick, inspect) {
  if (pick.signal) {
    return button(pick.signal, () => inspect(pick.signal));
  }
  if (pick.candidates?.length) {
    return `${labelStatus(pick.status)} (${pick.candidates.length})`;
  }
  return labelStatus(pick.status);
}

function measurementRow(split, kind, measurement, inspect) {
  return [
    split.lane,
    split.leg,
    kind,
    labelStatus(measurement.status),
    bounds(measurement.duration),
    pickControl(measurement.from, inspect),
    pickControl(measurement.to, inspect),
  ];
}

function disputeCell(split, showLinks) {
  if (!split.disputed) {
    return "";
  }
  const badge = button(split.dispute?.label || "对时争议", () => showLinks?.());
  badge.className = "dispute-badge dispute-badge-button";
  badge.title = split.dispute?.reason || "Time-sync dispute: open Clock links for the marker groups.";
  badge.setAttribute("aria-label", `Time-sync dispute on ${split.lane} leg ${split.leg}; open clock links`);
  return badge;
}

function tally(row) {
  return `${row.observed} observed · ${row.missing} missing · ${row.ambiguous} ambiguous`;
}

export function writeOverview(nodes, snapshot, inspect, showLinks) {
  const {brief, review} = snapshot;
  const s = brief.capture;
  const laneDisputes = new Map();
  let disputeCount = 0;
  for (const boundary of review.replay.boundaries ?? []) {
    const count = boundary.disputes?.length ?? 0;
    if (count > 0) {
      laneDisputes.set(boundary.lane, (laneDisputes.get(boundary.lane) ?? 0) + count);
      disputeCount += count;
    }
  }
  const disputeMetric = metric("Time-sync disputes", String(disputeCount));
  disputeMetric.classList.toggle("metric-alert", disputeCount > 0);
  nodes.summary.replaceChildren(
    metric("Start status", labelStatus(brief.start.status)),
    metric("Observations mapped", `${s.mapped} / ${s.observations}`),
    metric("Recorded reference span", bounds(s.reference)),
    metric("Open inspection findings", brief.finding_counts.open),
    disputeMetric,
  );
  const lanes = brief.lanes.map(row => [
    row.lane, row.planned, tally(row.touches), row.planned > 1 ? tally(row.leaves) : null,
    `${row.mapped_total} / ${row.signal_total}`,
    laneDisputes.get(row.lane) ?? 0,
  ]);
  nodes.lanes.replaceChildren(table(
    ["Lane", "Planned legs", "Touch picks", "Leave picks", "Mapped signals", "Sync disputes"],
    lanes, "Lane coverage", "This trial has no planned lanes.",
  ));
  const splits = [];
  for (const row of review.splits) {
    splits.push([...measurementRow(row, "Swim", row.swim, inspect), disputeCell(row, showLinks)]);
    if (row.exchange) {
      splits.push([...measurementRow(row, "Exchange", row.exchange, inspect), disputeCell(row, showLinks)]);
    }
  }
  nodes.splits.replaceChildren(table(
    ["Lane", "Leg", "Measure", "Status", "Time range", "From", "To", "Sync"],
    splits, "Native splits", "This trial has no split rows.",
  ));
}
