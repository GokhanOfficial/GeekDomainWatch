import { useQueryClient } from "@tanstack/react-query";
import { useMemo, useState, type ComponentProps, type KeyboardEvent, type MouseEvent } from "react";
import { Link } from "@/components/Link";
import { Badge, Dot } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/feedback";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "@/components/ui/menu";
import { Segmented } from "@/components/ui/segmented";
import { Tooltip } from "@/components/ui/tooltip";
import { prefetchDomainDetail } from "@/hooks/use-api";
import { useWidth } from "@/hooks/use-width";
import { useI18n } from "@/i18n";
import { isUrgent, type Severity } from "@/lib/domain-status";
import {
  RADAR_TICKS,
  STAGE,
  layoutRadar,
  radarItems,
  type RadarFilter,
  type RadarItem,
  type RadarMark,
} from "@/lib/radar";
import { navigate } from "@/lib/router";
import { cn } from "@/lib/utils";
import type { Domain } from "@/types/api";

const FILL: Record<Severity, string> = { crit: "fill-crit", warn: "fill-warn", ok: "fill-brand", idle: "fill-idle" };
const STROKE: Record<Severity, string> = {
  crit: "stroke-crit",
  warn: "stroke-warn",
  ok: "stroke-brand",
  idle: "stroke-idle",
};

const openDomain = (id: number) => navigate(`/domains/${id}`);

function Shape({ mark }: { mark: RadarMark }) {
  const fill = FILL[mark.severity];
  if (mark.items.length > 1) {
    return (
      <>
        <rect x="-13" y="-11" width="26" height="22" rx="11" className={cn("shape", fill)} />
        <text textAnchor="middle" y="4" className="pointer-events-none fill-white text-2xs font-semibold dark:fill-background">
          {mark.items.length}
        </text>
      </>
    );
  }
  if (mark.kind === "domain") return <circle r="7.5" className={cn("shape", fill)} />;
  return (
    <g transform="rotate(45)">
      <rect x="-6.5" y="-6.5" width="13" height="13" rx="2.5" className={cn("shape", fill)} />
    </g>
  );
}

/** Focusable SVG button. The transparent circle gives small marks a 28px target. */
function MarkButton({ mark, onActivate, ...props }: { mark: RadarMark; onActivate?: () => void } & ComponentProps<"g">) {
  // Tooltip and menu triggers pass their own handlers, which must run as well.
  function handleClick(event: MouseEvent<SVGGElement>) {
    props.onClick?.(event);
    onActivate?.();
  }
  function handleKey(event: KeyboardEvent<SVGGElement>) {
    props.onKeyDown?.(event);
    if (!onActivate) return;
    if (event.key !== "Enter" && event.key !== " ") return;
    event.preventDefault();
    onActivate();
  }
  return (
    <g
      role="button"
      tabIndex={0}
      className="horizon-mark"
      {...props}
      onClick={handleClick}
      onKeyDown={handleKey}
    >
      <circle r="14" className="halo" />
      <Shape mark={mark} />
    </g>
  );
}

function useDescribe() {
  const { t } = useI18n();
  return (item: RadarItem) =>
    [
      t.radar.lanes[item.kind],
      item.days === 0 ? t.common.expired : t.common.days(item.days),
      item.issue && item.issue !== "expired" && item.issue !== "soon" ? t.radar.issue[item.issue] : null,
    ]
      .filter(Boolean)
      .join(" · ");
}

function Mark({ mark }: { mark: RadarMark }) {
  const { t } = useI18n();
  const client = useQueryClient();
  const describe = useDescribe();
  const [item] = mark.items;
  if (!item) return null;
  if (mark.items.length === 1) {
    const warm = () => prefetchDomainDetail(client, item.domainId);
    return (
      <Tooltip
        content={
          <>
            <strong className="block font-semibold">{item.label}</strong>
            {describe(item)}
          </>
        }
      >
        <MarkButton
          mark={mark}
          aria-label={`${item.label}, ${describe(item)}`}
          onMouseEnter={warm}
          onFocus={warm}
          onActivate={() => openDomain(item.domainId)}
        />
      </Tooltip>
    );
  }
  return (
    <Menu>
      <MenuTrigger asChild>
        <MarkButton mark={mark} aria-label={`${t.radar.lanes[mark.kind]}: ${t.radar.cluster(mark.items.length)}`} />
      </MenuTrigger>
      <MenuContent align="center" className="w-72">
        {mark.items.map((entry) => (
          <MenuItem key={entry.key} onSelect={() => openDomain(entry.domainId)}>
            <Dot tone={entry.severity} />
            <span className="min-w-0 flex-1 truncate">{entry.label}</span>
            <span className="text-xs text-muted-foreground tabular-nums">{t.common.dayShort(entry.days)}</span>
          </MenuItem>
        ))}
      </MenuContent>
    </Menu>
  );
}

function Stage({ marks, narrow }: { marks: RadarMark[]; narrow: boolean }) {
  const { t } = useI18n();
  const { height, bandTop, bandBottom } = STAGE;
  const zones = [
    { x: "0", width: "21%", fill: "fill-crit", edge: "stroke-crit" },
    { x: "21%", width: "33%", fill: "fill-warn", edge: "stroke-warn" },
    { x: "54%", width: "46%", fill: "fill-brand", edge: "stroke-brand" },
  ];
  return (
    <svg width="100%" height={height} role="group" aria-label={t.radar.title} className="block overflow-visible select-none">
      {zones.map((zone, index) => (
        <g key={zone.x} aria-hidden>
          {index < 2 && <rect x={zone.x} width={zone.width} height={height} className={zone.fill} opacity="0.05" />}
          <rect x={zone.x} y={bandTop} width={zone.width} height="2" className={zone.fill} />
          <rect x={zone.x} y={bandBottom - 2} width={zone.width} height="2" className={zone.fill} />
        </g>
      ))}
      <g aria-hidden className="fill-muted-foreground text-2xs font-medium">
        {RADAR_TICKS.map(({ days, x }, index) => {
          const last = index === RADAR_TICKS.length - 1;
          return (
            <g key={days}>
              <line x1={`${x}%`} x2={`${x}%`} y1="8" y2={bandTop} strokeDasharray="2 4" className="stroke-(--grid-line)" />
              <line
                x1={`${x}%`}
                x2={`${x}%`}
                y1={bandBottom}
                y2={height - 8}
                strokeDasharray="2 4"
                className="stroke-(--grid-line)"
              />
              <text
                x={narrow && days === 0 ? "1%" : `${x}%`}
                y={(bandTop + bandBottom) / 2 + 4}
                textAnchor={narrow && days === 0 ? "start" : "middle"}
              >
                {days === 0 ? t.radar.today : `${t.common.dayShort(days)}${last ? "+" : ""}`}
              </text>
            </g>
          );
        })}
        <text x="99%" y="16" textAnchor="end">
          {t.radar.lanes.domain}
        </text>
        <text x="99%" y={height - 8} textAnchor="end">
          {t.radar.lanes.ssl}
        </text>
      </g>
      <g aria-hidden>
        {marks.map((mark) => (
          <line
            key={mark.key}
            x1={`${mark.x}%`}
            x2={`${mark.x}%`}
            y1={mark.kind === "domain" ? bandTop : bandBottom}
            y2={mark.y}
            strokeWidth="1.5"
            opacity="0.55"
            className={STROKE[mark.severity]}
          />
        ))}
      </g>
      {marks.map((mark) => (
        <svg key={mark.key} x={`${mark.x}%`} y={mark.y} overflow="visible">
          <Mark mark={mark} />
          {mark.labelled && (
            <text x="13" y="4" aria-hidden className="pointer-events-none fill-foreground-2 text-2xs font-medium">
              {mark.items[0]!.label.replace(/:443$/, "")}
            </text>
          )}
        </svg>
      ))}
    </svg>
  );
}

export function HorizonPane({ domains }: { domains: Domain[] | undefined }) {
  const { t } = useI18n();
  const client = useQueryClient();
  const [filter, setFilter] = useState<RadarFilter>("all");
  const [ref, width] = useWidth(720);
  const items = useMemo(() => radarItems(domains ?? [], filter), [domains, filter]);
  const marks = useMemo(() => layoutRadar(items, width), [items, width]);
  const nearest = items.find((item) => item.severity !== "idle");
  const urgent = (domains ?? []).filter(isUrgent).length;

  return (
    <div className="flex h-full min-w-0 flex-col">
      <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-3 px-5 pt-4.5">
        <div className="min-w-0">
          <h2 className="text-[0.9375rem] leading-5 font-semibold tracking-[-0.01em]">{t.radar.title}</h2>
          <p className="mt-0.5 text-xs text-muted-foreground">{t.radar.subtitle}</p>
        </div>
        <Segmented
          label={t.radar.filter}
          value={filter}
          onChange={setFilter}
          options={[
            { value: "all", label: t.common.all },
            { value: "domain", label: t.common.domain },
            { value: "ssl", label: t.common.ssl },
          ]}
        />
      </div>
      {nearest && (
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 px-5 pt-3.5">
          <p className="text-xl leading-7 font-semibold tracking-[-0.025em]">
            <Link
              href={`/domains/${nearest.domainId}`}
              onMouseEnter={() => prefetchDomainDetail(client, nearest.domainId)}
              onFocus={() => prefetchDomainDetail(client, nearest.domainId)}
              className="rounded-sm break-all underline decoration-border-strong decoration-1 underline-offset-4 outline-none hover:decoration-current focus-visible:ring-3 focus-visible:ring-ring"
            >
              {nearest.label.replace(/:443$/, "")}
            </Link>{" "}
            <span className={cn({ crit: "text-crit-ink", warn: "text-warn-ink", ok: "text-brand-ink", idle: "" }[nearest.severity])}>
              {t.radar.left(nearest.days)}
            </span>
          </p>
          {urgent > 0 && <Badge tone="crit">{t.radar.urgent(urgent)}</Badge>}
        </div>
      )}
      <div ref={ref} className="mt-auto pt-3">
        {!domains ? (
          <Skeleton className="mx-5 mb-4 h-62" />
        ) : items.length === 0 ? (
          <p className="grid h-62 place-items-center px-5 text-center text-sm text-muted-foreground">{t.radar.empty}</p>
        ) : (
          <Stage marks={marks} narrow={width < 480} />
        )}
      </div>
    </div>
  );
}
