import { tr } from "../../i18n/index.ts";
import { useEffect, useState, type ReactNode } from "react";
import { fetchTopologyEvents, type TopologyEvent } from "../../components/observe/api";
import {
  IconCloud as Cloud,
  IconCode as Code2,
  IconGamepad as Gamepad2,
  IconGlobe as Globe,
  IconHome as Home,
  IconLayers as Layers,
  IconMessages as MessagesSquare,
  IconPlay as Play,
  IconServer as Server,
  IconZap as Zap,
} from "../../components/v5/KubaiIcons";
import type { NetworkSnapshot, SnapshotFreshness } from "../../types/network";
import type { PingProbeItem } from "../../engine/policy6Api";
import { fetchLiveTrafficAnalytics, type LiveAppCategorySummary } from "../../engine/api/telemetryApi";
import { fmtBytes } from "../../engine/regionTraffic";
import { IspCarrierLogo } from "../../components/IspCarrierLogo";
import { OfflineTag } from "../../components/v5/OfflineTag";
import { N150Chassis } from "../../components/N150Chassis";
import { CapsuleSeg, DualAreaChart, VendorLatencyGrid, fmtGb, fmtMbps, fmtUptimeZh } from "../../components/v5/UniFiPrimitives";

export interface OverviewChartSeries {
  down: number[];
  up: number[];
  labels: string[];
  span: string;
}

export interface LiveAppItem {
  id: string;
  label: string;
  color: string;
  conns: number;
}

export function WanAddrToggle({ value, mask, className }: { value: string; mask: ReactNode; className?: string }) {
  const [shown, setShown] = useState(false);
  if (!value) return <span className={className}>-</span>;
  return (
    <button
      type="button"
      onClick={() => setShown((v) => !v)}
      title={shown ? tr("点击隐藏") : tr("点击显示")}
      aria-pressed={shown}
      className={`${className ?? ""} cursor-pointer select-none`}
    >
      {shown ? value : mask}
    </button>
  );
}

// IPv4/IPv6 只保留最后一段，隐藏部分用 8 个紧密相连的居中小圆点「·」，点串与尾段之间留一个空格：27.10.6.89 → ········ 89
export function maskWanAddr(value: string): ReactNode {
  const dots = <span className="tracking-[-0.45em]">{"·".repeat(8)}</span>;
  const v = value.trim();
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(v)) {
    return <>{dots}{" "}{v.split(".")[3]}</>;
  }
  const slash = v.indexOf("/");
  const addr = slash >= 0 ? v.slice(0, slash) : v;
  const suffix = slash >= 0 ? v.slice(slash) : "";
  if (addr.includes(":")) {
    const groups = addr.split(":");
    let lastIdx = -1;
    for (let i = groups.length - 1; i >= 0; i--) {
      if (groups[i]) {
        lastIdx = i;
        break;
      }
    }
    if (lastIdx >= 0) {
      return <>{dots}{" "}{groups[lastIdx]}{suffix}</>;
    }
    return <>{dots}{" "}{suffix}</>;
  }
  return <>{dots}{" "}{suffix}</>;
}

export function FreshnessBadge({ freshness }: { freshness: SnapshotFreshness }) {
  if (freshness !== "paused" && freshness !== "stale") return null;
  const isStale = freshness === "stale";
  return (
    <span
      role="status"
      aria-live="polite"
      className={`u5-badge ${
        isStale
          ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
          : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
      }`}
    >
      <span
        className={`h-1.5 w-1.5 rounded-full ${
          isStale ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ink-3)]"
        }`}
      />
      <span>{isStale ? tr("数据已过期") : tr("已暂停")}</span>
    </span>
  );
}

export function SmartCategoryIcon({ id, label, color }: { id: string; label: string; color?: string }) {
  const cls = "shrink-0";
  const style = color ? { color } : undefined;
  const hay = `${id} ${label}`.toLowerCase();
  const kind =
    id === "ai" || /ai|llm|gpt|claude|gemini/.test(hay) ? "ai"
    : id === "social" || /社交|通讯|telegram|wechat|discord/.test(hay) ? "social"
    : id === "apple" || /apple|icloud|苹果/.test(hay) ? "apple"
    : id === "cloud" || /云|办公|cloud|microsoft/.test(hay) ? "cloud"
    : id === "dev" || /开发|代码|github|dev/.test(hay) ? "dev"
    : id === "smart" || /家居|iot|home|米家/.test(hay) ? "smart"
    : id === "streaming" || /视频|流媒体|media|video|youtube|netflix/.test(hay) ? "streaming"
    : id === "gaming" || /游戏|下载|game|steam/.test(hay) ? "gaming"
    : id === "homelab" || /自建|内网|nas|server|lan/.test(hay) ? "homelab"
    : "other";
  switch (kind) {
    case "ai": return <Zap size={13} className={cls} style={style} />;
    case "social": return <MessagesSquare size={13} className={cls} style={style} />;
    case "apple": return <Layers size={13} className={cls} style={style} />;
    case "cloud": return <Cloud size={13} className={cls} style={style} />;
    case "dev": return <Code2 size={13} className={cls} style={style} />;
    case "smart": return <Home size={13} className={cls} style={style} />;
    case "streaming": return <Play size={13} className={cls} style={style} />;
    case "gaming": return <Gamepad2 size={13} className={cls} style={style} />;
    case "homelab": return <Server size={13} className={cls} style={style} />;
    default: return <Globe size={13} className={cls} style={style} />;
  }
}

export function IspHealthBar({
  timeline,
  emptyTone = "subtle",
}: {
  timeline: NetworkSnapshot["ispTimeline"];
  emptyTone?: "subtle" | "ok";
}) {
  if (timeline.length === 0) {
    return (
      <div
        className={`h-[6px] w-full rounded-full ${
          emptyTone === "ok" ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-subtle)]"
        }`}
      />
    );
  }
  return (
    <div className="flex h-[6px] gap-[1.5px] overflow-hidden rounded-full">
      {timeline.map((slot, idx) => {
        const color =
          slot.status === "outage"
            ? "var(--u5-bad)"
            : slot.status === "degraded"
              ? "var(--u5-warn)"
              : slot.status === "minor"
                ? "var(--u5-ok-soft)"
                : slot.status === "unknown"
                  ? "var(--u5-border)"
                  : "var(--u5-ok)";
        const tip =
          slot.status === "unknown"
            ? tr("{0} 无采样", slot.hourLabel)
            : slot.status === "outage"
              ? slot.offlineSamples != null && slot.samples != null
                ? tr("{0} 线路故障 (离线 {1}/{2})", slot.hourLabel, slot.offlineSamples, slot.samples)
                : tr("{0} 线路故障", slot.hourLabel)
              : slot.status === "degraded"
                ? slot.offlineSamples
                  ? tr("{0} 线路波动 (离线 {1}/{2})", slot.hourLabel, slot.offlineSamples, slot.samples ?? "—")
                  : tr("{0} 延迟偏高 (峰值 {1}ms)", slot.hourLabel, slot.latencyMs)
                : slot.status === "minor"
                  ? tr("{0} 瞬断 {1} 次 (峰值 {2}ms)", slot.hourLabel, slot.offlineSamples ?? 1, slot.latencyMs)
                  : tr("{0} 正常 (峰值 {1}ms)", slot.hourLabel, slot.latencyMs);
        return <div key={idx} className="flex-1" title={tip} style={{ background: color }} />;
      })}
    </div>
  );
}

function formatPeakMbps(val: number): string {
  if (!Number.isFinite(val) || val < 0) return "—";
  if (val === 0) return "0 Mbps";
  if (val >= 1000) return `${(val / 1000).toFixed(2)} Gbps`;
  if (val >= 100) return `${val.toFixed(0)} Mbps`;
  if (val >= 1) return `${val.toFixed(1)} Mbps`;
  return `${Math.round(val * 1000)} Kbps`;
}

export function OverviewThroughputPanel({
  snap,
  chartSeries,
  total24hGb,
}: {
  snap: NetworkSnapshot;
  chartSeries: OverviewChartSeries;
  total24hGb: number;
}) {
  let maxUp = -1;
  for (const v of chartSeries.up) {
    if (Number.isFinite(v) && v >= 0 && v > maxUp) maxUp = v;
  }
  let maxDown = -1;
  for (const v of chartSeries.down) {
    if (Number.isFinite(v) && v >= 0 && v > maxDown) maxDown = v;
  }
  const hasPeak = maxUp >= 0 || maxDown >= 0;

  return (
    <section className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("互联网实时吞吐")}</span>
          <FreshnessBadge freshness={snap.freshness} />
          <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            {tr("24 小时总计")}{" "}<strong className="font-medium text-[var(--u5-ink)]">{fmtGb(total24hGb)}</strong>
          </span>
          <span className="u5-mono inline-flex items-center gap-3 text-[length:var(--u5-fs-sm)] font-medium">
            <span className="text-[var(--rate-up)]">↑ {fmtMbps(snap.router.wan1UpMbps)}</span>
            <span className="text-[var(--rate-down)]">↓ {fmtMbps(snap.router.wan1DownMbps)}</span>
          </span>
        </div>
        <div className="u5-mono flex flex-wrap items-center gap-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {hasPeak && (
            <span className="whitespace-nowrap">
              {tr("峰值 ↑ {0} / ↓ {1}", formatPeakMbps(maxUp), formatPeakMbps(maxDown))}
            </span>
          )}
          {chartSeries.span && <span className="whitespace-nowrap">{chartSeries.span}</span>}
        </div>
      </div>
      <div className="[&_.u5-mono>span:last-child>span:not(:last-child)]:!hidden">
        <DualAreaChart
          downSeries={chartSeries.down}
          upSeries={chartSeries.up}
          xLabels={chartSeries.labels}
          height={244}
        />
      </div>
    </section>
  );
}

export interface OverviewWanSidebarProps {
  snap: NetworkSnapshot;
  sidebarTab: "wan1" | "tailscale";
  onSidebarTabChange: (tab: "wan1" | "tailscale") => void;
  pings: PingProbeItem[] | null;
  upPorts: number;
  onlineCount: number;
  runningDocker: number;
  total24hGb: number;
  proxySharePct: number;
  usLatency: number | undefined;
  liveApps: LiveAppItem[];
  nvmeDrive: NetworkSnapshot["storage"][number] | undefined;
  sataDrive: NetworkSnapshot["storage"][number] | undefined;
  onOpenHardware: () => void;
  onOpenRadio: () => void;
  onOpenClients: () => void;
  onOpenDocker: () => void;
  onOpenProxy: () => void;
  onOpenSpeed: () => void;
  onOpenDrive: () => void;
  onOpenEvents: () => void;
}

export function OverviewWanSection({
  snap,
  sidebarTab,
  onSidebarTabChange,
  pings,
  upPorts,
  onlineCount,
  runningDocker,
  total24hGb,
  proxySharePct,
  usLatency,
  liveApps,
  nvmeDrive,
  sataDrive,
  onOpenHardware,
  onOpenRadio,
  onOpenClients,
  onOpenDocker,
  onOpenProxy,
  onOpenSpeed,
  onOpenDrive,
  onOpenEvents,
}: OverviewWanSidebarProps) {
  const [recentEvents, setRecentEvents] = useState<TopologyEvent[]>([]);
  // 24h app categories: stable list (live 2s connection poll drops categories the
  // moment their active conns hit 0), and the source for the inline detail panel.
  const [analyticsCats, setAnalyticsCats] = useState<LiveAppCategorySummary[]>([]);
  const [analyticsLoaded, setAnalyticsLoaded] = useState(false);
  const [openApp, setOpenApp] = useState<string | null>(null);
  useEffect(() => {
    let stopped = false;
    let timer: number | undefined;
    const tick = async (signal?: AbortSignal) => {
      const res = await fetchLiveTrafficAnalytics("24h", "", "", signal);
      if (stopped) return;
      setAnalyticsCats(res?.appInsights?.categories ?? []);
      setAnalyticsLoaded(true);
    };
    void tick();
    timer = window.setInterval(() => {
      if (!document.hidden) void tick();
    }, 60_000);
    return () => {
      stopped = true;
      if (timer !== undefined) window.clearInterval(timer);
    };
  }, []);
  const appDetail: LiveAppCategorySummary | null = openApp
    ? (analyticsCats.find((c) => c.id === openApp) ?? null)
    : null;
  useEffect(() => {
    let stopped = false;
    let timer: number | undefined;
    const tick = async () => {
      if (document.hidden) return;
      const res = await fetchTopologyEvents(24);
      if (!stopped && res && Array.isArray(res.events)) setRecentEvents(res.events);
    };
    void tick();
    timer = window.setInterval(() => void tick(), 15_000);
    const onVisible = () => {
      if (!document.hidden) void tick();
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      stopped = true;
      if (timer !== undefined) window.clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, []);
  const eventRows =
    recentEvents.length > 0
      ? recentEvents.slice(0, 3).map((ev, idx) => ({
          id: `${ev.ts}-${ev.mac}-${idx}`,
          time: ev.time.slice(11, 16),
          message: `${ev.name} · ${ev.detail}`,
          warn: ev.kind === "offline" || ev.kind === "ip_change",
        }))
      : (snap.systemEvents ?? []).slice(0, 3).map((ev) => ({
          id: ev.id,
          time: ev.time,
          message: ev.message,
          warn: ev.severity === "warning" || ev.severity === "critical",
        }));
  const routingItems =
    analyticsCats.length > 0
      ? analyticsCats.slice(0, 8).map((c) => ({
          id: c.id,
          label: c.label,
          color: c.color,
          conns: c.conns,
        }))
      : liveApps.length > 0
      ? liveApps.slice(0, 6)
      : snap.appTraffic.slice(0, 6).map((a) => ({
          id: a.id,
          label: a.name,
          color: "",
          conns: a.connections,
        }));

  return (
    <aside className="u5-sticky-rail u5-pane-scroll flex min-h-0 flex-col justify-start gap-4 border-r border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-5 py-4">
      <section className="flex flex-col gap-2.5">
        <button
          type="button"
          onClick={onOpenHardware}
          className="group flex flex-col items-center gap-1 pt-0.5 text-center"
          title={tr("查看硬件与物理网口")}
        >
          <div className="flex h-[122px] w-full items-center justify-center">
            <N150Chassis size={212} leads ports={snap.ports} />
          </div>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("运行 {0}", fmtUptimeZh(snap.router.uptimeSec))}
          </span>
        </button>

        <div className="u5-mono grid grid-cols-4 gap-1 rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-2 py-1.5 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          <button type="button" onClick={onOpenHardware} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{upPorts}/{snap.ports.length}</span>{" "}{tr("口")}
          </button>
          <button type="button" onClick={onOpenRadio} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{snap.apNodes.length}</span> AP
          </button>
          <button type="button" onClick={onOpenClients} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{onlineCount}</span>{" "}{tr("终端")}
          </button>
          <button type="button" onClick={onOpenDocker} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{runningDocker}</span>{" "}{tr("容器##个数")}
          </button>
        </div>

        <CapsuleSeg
          className="w-full [&>button]:flex-1"
          value={sidebarTab}
          onChange={onSidebarTabChange}
          options={[
            { id: "wan1", label: "WAN1" },
            { id: "tailscale", label: "Tailscale" },
          ]}
        />

        {sidebarTab === "wan1" ? (
          <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">WAN IPv4</span>
              <WanAddrToggle
                value={snap.router.wanIp || ""}
                mask={maskWanAddr(snap.router.wanIp || "")}
                className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]"
              />
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("IPv6 前缀")}</span>
              <WanAddrToggle
                value={snap.router.wanAddress?.ipv6Prefix || ""}
                mask={maskWanAddr(snap.router.wanAddress?.ipv6Prefix || "")}
                className="u5-mono truncate text-right text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]"
              />
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("CPU / 内存")}</span>
              <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                {typeof snap.router.cpuLoadPct === "number" ? `${snap.router.cpuLoadPct.toFixed(1)}%` : "—"}{" "}
                {typeof snap.router.memUsedGb === "number" && typeof snap.router.memTotalGb === "number"
                  ? `${snap.router.memUsedGb.toFixed(1)} / ${snap.router.memTotalGb.toFixed(1)} GB`
                  : "—"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("温度 / 功耗")}</span>
              <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                {typeof snap.router.tempC === "number" && snap.router.tempC > 0 ? `${Math.round(snap.router.tempC)}°C` : "—"}{" "}
                {typeof snap.router.cpuPowerW === "number" ? `${snap.router.cpuPowerW.toFixed(1)} W` : ""}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("代理内核")}</span>
              <button type="button" onClick={onOpenProxy} className="u5-mono whitespace-nowrap font-medium text-[var(--u5-blue)] hover:underline">
                {tr("{0} {1} 连接", snap.mihomo.mode === "rule" ? tr("智能分流") : snap.mihomo.mode === "global" ? tr("全局代理") : tr("全部直连"), snap.mihomo.activeConnections)}
              </button>
            </div>
          </div>
        ) : (
          <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("运行状态")}</span>
              <span className="whitespace-nowrap font-medium text-[var(--u5-ok)]">
                {snap.tailscale.online ? tr("子网网关在线") : tr("未启动")}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("宣告子网")}</span>
              <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                {snap.tailscale.subnet || "—"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("节点版本")}</span>
              <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                {snap.tailscale.version || "-"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("直连 / 中继")}</span>
              <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                {tr("{0} 直连 / {1} 中继", snap.tailscale.directPeers, snap.tailscale.relayPeers)}
              </span>
            </div>
          </div>
        )}
      </section>

      <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-1.5">
            <IspCarrierLogo carrierId={snap.router.ispCarrierId} size={17} />
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {snap.router.ispDisplay || snap.router.ispName || tr("宽带接入")}
            </span>
          </div>
          <button type="button" onClick={onOpenSpeed} className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline">
            {tr("测速")}
          </button>
        </div>

        <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("24 小时流量")}</span>
            <span className="u5-mono font-medium text-[var(--u5-ink)]">
              {fmtGb(total24hGb)} <span className="text-[var(--u5-ink-3)]">{tr("({0}% 代理)", proxySharePct)}</span>
            </span>
          </div>
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("实时速率")}</span>
            <span className="u5-mono inline-flex items-center gap-2 font-medium">
              <span className="text-[var(--rate-up)]">↑ {fmtMbps(snap.router.wan1UpMbps)}</span>{" "}
              <span className="text-[var(--rate-down)]">↓ {fmtMbps(snap.router.wan1DownMbps)}</span>
            </span>
          </div>
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("峰值带宽")}</span>
            <span className="u5-mono text-[var(--u5-ink-2)]">
              {snap.router.ispPeakMbps > 0 ? `↓ ${Math.round(snap.router.ispPeakMbps)}M` : "-"}
            </span>
          </div>
        </div>

        <div className="flex flex-col gap-1.5 pt-0.5">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
            <span className="text-[var(--u5-ink-2)]">
              {tr("24h 线路健康")}{" "}
              <span className="u5-mono font-semibold text-[var(--u5-ok)]">
                {snap.wanUptime !== null ? `${snap.wanUptime.toFixed(2)}%` : snap.wanOnline ? "100%" : <OfflineTag />}
              </span>
            </span>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("重拨 {0}", typeof snap.router.wanAddress?.redials === "number" ? tr("{0} 次", snap.router.wanAddress.redials) : "—")}
            </span>
          </div>
          <IspHealthBar timeline={snap.ispTimeline} />
        </div>

        <VendorLatencyGrid
          pings={pings}
          fallbackDirectMs={snap.router.wan1LatencyMs}
          fallbackProxyMs={usLatency}
        />
      </section>

      <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("智能分流托管")}</span>
          <button type="button" onClick={onOpenProxy} className="text-[length:var(--u5-fs-sm)] text-[var(--u5-blue)] hover:underline">
            {snap.mihomo.online ? tr("托管中") : <OfflineTag />}
          </button>
        </div>
        <div className="grid grid-cols-2 gap-x-2 gap-y-0.5">
          {routingItems.map((app) => (
            <button
              key={app.id}
              type="button"
              onClick={() => setOpenApp((cur) => (cur === app.id ? null : app.id))}
              aria-pressed={openApp === app.id}
              className={`-mx-1.5 flex h-7 min-w-0 items-center gap-1.5 rounded-[var(--u5-r-xs)] px-1.5 text-left text-[length:var(--u5-fs-sm)] font-medium transition ${
                openApp === app.id
                  ? "bg-[var(--u5-hover)] text-[var(--u5-blue)]"
                  : "text-[var(--u5-ink)] hover:bg-[var(--u5-hover)]"
              }`}
            >
              <SmartCategoryIcon id={app.id} label={app.label} color={app.color} />
              <span className="truncate">{app.label}</span>
            </button>
          ))}
        </div>
        {openApp !== null && (
          <div className="flex flex-col gap-1 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] px-2.5 py-2">
            {!analyticsLoaded ? (
              <span className="py-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("正在加载…")}</span>
            ) : !appDetail ? (
              <span className="py-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("24 小时内暂无该分类流量")}</span>
            ) : (
              <>
                <div className="flex items-center justify-between">
                  <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                    {tr("24 小时流量明细")}
                  </span>
                  <button
                    type="button"
                    onClick={() => setOpenApp(null)}
                    className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
                  >
                    ✕
                  </button>
                </div>
                <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
                  <span className="text-[var(--u5-ink-2)]">{tr("总流量")}</span>
                  <span className="u5-mono font-medium text-[var(--u5-ink)]">
                    {fmtBytes(appDetail.total)}
                    {appDetail.conns > 0 ? ` · ${tr("{0} 连接", String(appDetail.conns))}` : ""}
                  </span>
                </div>
                <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
                  <span className="text-[var(--u5-ink-2)]">{tr("代理 / 直连")}</span>
                  <span className="u5-mono font-medium text-[var(--u5-ink)]">
                    {appDetail.total > 0
                      ? tr("{0} / {1}", fmtBytes(appDetail.proxyBytes), fmtBytes(appDetail.directBytes))
                      : "—"}
                  </span>
                </div>
                {(appDetail.topDomains?.length ?? 0) > 0 && (
                  <div className="flex flex-col gap-0.5 pt-0.5">
                    <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">{tr("Top 域名")}</span>
                    {appDetail.topDomains.slice(0, 5).map((row) => (
                      <div key={row.key} className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                        <span className="u5-mono truncate text-[var(--u5-ink)]">{row.label || row.key}</span>
                        <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">{fmtBytes(row.total)}</span>
                      </div>
                    ))}
                  </div>
                )}
                {(appDetail.topClients?.length ?? 0) > 0 && (
                  <div className="flex flex-col gap-0.5 pt-0.5">
                    <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">{tr("Top 设备")}</span>
                    {appDetail.topClients.slice(0, 5).map((row) => (
                      <div key={row.key} className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                        <span className="truncate text-[var(--u5-ink)]">{row.label || row.key}</span>
                        <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">{fmtBytes(row.total)}</span>
                      </div>
                    ))}
                  </div>
                )}
              </>
            )}
          </div>
        )}
      </section>

      <section className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("服务与存储")}</span>
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ok)]">
            {snap.tailscale.online ? tr("已接管") : tr("待机")}
          </span>
        </div>
        <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
          <div className="flex items-center justify-between gap-3 py-[2px]">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">Tailscale</span>
            <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
              {snap.tailscale.online ? snap.tailscale.subnet || tr("在线") : tr("未连接")}
            </span>
          </div>
          <div className="flex items-center justify-between gap-3 py-[2px]">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("容器服务")}</span>
            <button type="button" onClick={onOpenDocker} className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ok)] hover:underline">
              {tr("{0} / {1} 运行中", runningDocker, snap.docker.length)}
            </button>
          </div>
          <div className="flex items-center justify-between gap-3 py-[2px]">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("本地存储")}</span>
            <button type="button" onClick={onOpenDrive} className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)] hover:text-[var(--u5-blue)]">
              {nvmeDrive ? `NVMe ${typeof nvmeDrive.tempC === "number" && nvmeDrive.tempC > 0 ? `${Math.round(nvmeDrive.tempC)}°C` : "—"}` : "-"}
              {sataDrive ? `  SATA ${sataDrive.state === "standby" ? tr("休眠") : typeof sataDrive.tempC === "number" && sataDrive.tempC > 0 ? `${Math.round(sataDrive.tempC)}°C` : "—"}` : ""}
            </button>
          </div>
        </div>
      </section>

      <section className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("近期动态与告警")}</span>
          <button type="button" onClick={onOpenEvents} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
            {tr("全部日志")}
          </button>
        </div>
        <div className="flex flex-col gap-1.5 text-[length:var(--u5-fs-sm)]">
          {eventRows.length > 0 ? (
            eventRows.map((ev) => (
              <button
                key={ev.id}
                type="button"
                onClick={onOpenEvents}
                className="-mx-1 flex w-[calc(100%+8px)] items-center justify-between gap-2 rounded-[var(--u5-r-xs)] px-1 text-left transition hover:bg-[var(--u5-hover)]"
              >
                <span
                  className={`truncate ${
                    ev.warn ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"
                  }`}
                >
                  {ev.message}
                </span>
                <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{ev.time}</span>
              </button>
            ))
          ) : (
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("暂无未处理告警")}</div>
          )}
        </div>
      </section>
    </aside>
  );
}
