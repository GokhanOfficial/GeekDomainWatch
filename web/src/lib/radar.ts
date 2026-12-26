import type { CheckKind, Domain } from "@/types/api";
import { severityForDays, targetIssue, targetSeverity, type Severity, type TargetIssue } from "@/lib/domain-status";

export type RadarFilter = "all" | CheckKind;

export interface RadarItem {
  key: string;
  kind: CheckKind;
  domainId: number;
  label: string;
  days: number;
  severity: Severity;
  issue: TargetIssue | null;
}

export interface RadarMark {
  key: string;
  kind: CheckKind;
  /** Horizontal position as a percentage of the stage width. */
  x: number;
  y: number;
  severity: Severity;
  /** More than one item means the mark is a cluster. */
  items: RadarItem[];
  /** Whether the name fits beside the mark without touching a neighbour. */
  labelled: boolean;
}

const STOPS: ReadonlyArray<readonly [days: number, percent: number]> = [
  [0, 5],
  [7, 21],
  [14, 37],
  [30, 54],
  [90, 76],
  [180, 93],
];
export const RADAR_TICKS = STOPS.map(([days, x]) => ({ days, x }));

/** The time axis runs through the middle: domains stand above it, certificates hang below. */
export const STAGE = { height: 248, bandTop: 111, bandBottom: 137 };

/** Piecewise-linear scale: near expiries get more room than distant ones. */
export function daysToPercent(days: number): number {
  const day = Math.max(0, days);
  for (let i = 1; i < STOPS.length; i += 1) {
    const [fromDay, fromPercent] = STOPS[i - 1]!;
    const [toDay, toPercent] = STOPS[i]!;
    if (day <= toDay) return fromPercent + ((day - fromDay) / (toDay - fromDay)) * (toPercent - fromPercent);
  }
  return Math.min(96.5, 93 + (day - 180) / 80);
}

export function radarItems(domains: Domain[], filter: RadarFilter): RadarItem[] {
  const items: RadarItem[] = [];
  for (const domain of domains) {
    if (filter !== "ssl" && domain.remaining_days !== null) {
      items.push({
        key: `d${domain.id}`,
        kind: "domain",
        domainId: domain.id,
        label: domain.name,
        days: domain.remaining_days,
        severity: domain.notify_paused ? "idle" : severityForDays(domain.remaining_days),
        issue: null,
      });
    }
    if (filter === "domain") continue;
    for (const target of domain.ssl_targets) {
      if (target.remaining_days === null) continue;
      items.push({
        key: `t${target.id}`,
        kind: "ssl",
        domainId: domain.id,
        label: `${target.host}:${target.port}`,
        days: target.remaining_days,
        severity: domain.notify_paused ? "idle" : targetSeverity(target),
        issue: targetIssue(target),
      });
    }
  }
  return items.sort((a, b) => a.days - b.days || a.label.localeCompare(b.label));
}

const LEVELS = [50, 24, 78];
const CLEARANCE = 17;
const LABEL_CHAR = 6.7;
const LABEL_MAX_DAYS = 90;
const RANK: Record<Severity, number> = { crit: 3, warn: 2, ok: 1, idle: 0 };

const levelY = (kind: CheckKind, level: number) =>
  kind === "domain" ? STAGE.bandTop - level : STAGE.bandBottom + level;

/**
 * Places each item at its date and staggers neighbours by height. When a spot
 * has no free height left, the item joins the closest mark, which becomes a cluster.
 */
export function layoutRadar(items: RadarItem[], stageWidth: number): RadarMark[] {
  const px = (percent: number) => (percent / 100) * stageWidth;
  const marks: RadarMark[] = [];
  for (const item of items) {
    const x = daysToPercent(item.days);
    const near = marks.filter((mark) => mark.kind === item.kind && px(Math.abs(mark.x - x)) < CLEARANCE);
    const level = LEVELS.find((height) =>
      near.every((mark) => Math.abs(mark.y - levelY(item.kind, height)) >= CLEARANCE),
    );
    if (level !== undefined) {
      const { kind, key, severity } = item;
      marks.push({ key, kind, x, y: levelY(kind, level), severity, items: [item], labelled: false });
      continue;
    }
    // Prefer an existing cluster so one spot does not grow several of them.
    const host = near.reduce((best, mark) => {
      if (mark.items.length !== best.items.length) return mark.items.length > best.items.length ? mark : best;
      return Math.abs(mark.x - x) < Math.abs(best.x - x) ? mark : best;
    });
    host.items.push(item);
    if (RANK[item.severity] > RANK[host.severity]) host.severity = item.severity;
  }

  for (const mark of marks) {
    const [item] = mark.items;
    if (!item || mark.items.length > 1 || item.days > LABEL_MAX_DAYS) continue;
    const start = px(mark.x) + 10;
    const end = start + item.label.length * LABEL_CHAR;
    // Stems of higher marks cross this row too, so any mark at least this tall blocks the text.
    const height = (other: RadarMark) => Math.abs(other.y - STAGE.height / 2);
    mark.labelled =
      end < stageWidth - 8 &&
      marks.every(
        (other) =>
          other === mark ||
          other.kind !== mark.kind ||
          height(other) < height(mark) - CLEARANCE ||
          px(other.x) + 9 < start ||
          px(other.x) - 9 > end,
      );
  }
  return marks;
}
