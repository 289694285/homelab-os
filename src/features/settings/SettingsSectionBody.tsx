import { tr, trServer } from "../../i18n/index.ts";
import React, { useEffect, useState } from "react";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { IconArrowUpRight as ArrowUpRight, IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import { OfflineTag } from "../../components/v5/OfflineTag";
import type { NetworkSnapshot } from "../../types/network";
import type { ThemePreference } from "../../utils/theme";
import { fetchZoneFirewall, type ZoneFirewallRule } from "../../engine/policy6Api";
import {
  displayProtoPort,
  displayZoneRuleName,
  zoneActionBadgeClass,
  zoneActionLabel,
  zoneShortZh,
  zoneState,
  zoneStatusBadgeClass,
  zoneStatusTone,
} from "../policy/policyHelpers";
import { SqmControl, UpnpAudit } from "../../components/control/GatewayControls";
import { AuditLogPanel } from "../../components/tools/AuditLogPanel";
import { ExposurePanel } from "../../components/gateway/ExposurePanel";
import { NotifyPanel } from "../../components/gateway/NotifyPanel";
import { DhcpLedgerPanel } from "../../components/gateway/DhcpLedgerPanel";
import { WanEventsPanel } from "../../components/gateway/WanEventsPanel";
import { WanAddrToggle, maskWanAddr } from "../overview/OverviewWanSection";
import { DnsObservePanel, type DnsStatTotals } from "../../components/observe/DnsObservePanel";
import { telemetryStore } from "../../store/telemetryStore";
import { fetchProxyCore, sendProxyCore, type ProxyCorePayload } from "../../engine/api/proxyCoreApi.ts";
import { errorText, getJSON, postJSON } from "../../components/tools/toolsApi";
import { CapsuleSeg, OutlineSeg, UniFiSelect } from "../../components/v5/UniFiPrimitives";
import { formatFirmwareVersion, useProduct } from "../../lib/version";
import { LanguageSetting } from "./LanguageSetting";
import { AiAccessPanel } from "../../components/settings/AiAccessPanel";
import { PasswordPanel } from "../../components/settings/PasswordPanel";
import { fmtKernel, type OtaStatus, type SettingKey } from "./SettingsNavConfig";

interface SettingsSectionBodyProps {
  active: SettingKey;
  snap: NetworkSnapshot;
  live: boolean;
  compact: boolean;
  themePref: ThemePreference;
  onChangeThemePref: (pref: ThemePreference) => void;
  armedKey: "wan" | "reboot" | null;
  busyKey: string | null;
  onWanReconnect: () => void;
  onSysMsg: (msg: { tone: "ok" | "err"; text: string } | null) => void;
  onSelectSection: (key: SettingKey) => void;
  portForwardSlot: React.ReactNode;
  crontabSlot: React.ReactNode;
  systemBackupSlot: React.ReactNode;
  systemMaintenanceSlot: React.ReactNode;
}

function FirewallZoneSection({
  snap,
  onSelectSection,
}: {
  snap: NetworkSnapshot;
  onSelectSection: (key: SettingKey) => void;
}) {
  const [zoneStateData, setZoneStateData] = useState<{
    status: "loading" | "ok" | "failed";
    rules: ZoneFirewallRule[];
    iotCount: number;
  }>({ status: "loading", rules: [], iotCount: 0 });

  useEffect(() => {
    const ctrl = new AbortController();
    fetchZoneFirewall(ctrl.signal)
      .then((res) => {
        if (ctrl.signal.aborted) return;
        if (res && Array.isArray(res.rules)) {
          setZoneStateData({ status: "ok", rules: res.rules, iotCount: res.iotCount });
        } else {
          setZoneStateData({ status: "failed", rules: [], iotCount: 0 });
        }
      })
      .catch((err: unknown) => {
        if (!ctrl.signal.aborted) {
          if (!(err instanceof DOMException && err.name === "AbortError")) {
            console.warn("[FirewallZoneSection] failed to fetch zone rules:", err);
          }
          setZoneStateData({ status: "failed", rules: [], iotCount: 0 });
        }
      });
    return () => ctrl.abort();
  }, []);

  const hasZoneRules = zoneStateData.status === "ok";
  const enforcedCount = hasZoneRules
    ? zoneStateData.rules.filter((r) => r.enabled && r.kernelEnforced === true).length
    : null;
  const pendingCount = hasZoneRules
    ? zoneStateData.rules.filter((r) => (r.enabled && !r.kernelEnforced) || (!r.enabled && !!r.kernelEnforced)).length
    : null;
  const disabledCount = hasZoneRules
    ? zoneStateData.rules.filter((r) => !r.enabled && !r.kernelEnforced).length
    : null;

  const fallbackEnabled = snap.firewallRules.filter((r) => r.enabled).length;
  const fallbackDisabled = snap.firewallRules.filter((r) => !r.enabled).length;

  const visibleZoneRules = hasZoneRules
    ? [...zoneStateData.rules].sort((a, b) => Number(zoneStatusTone(b) === "warn") - Number(zoneStatusTone(a) === "warn"))
    : [];

  return (
    <div className="flex max-w-[840px] flex-col gap-5">
      <section className="u5-m-card flex flex-col gap-4 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-baseline gap-2.5">
            <span className="u5-sec-title">{tr("区域防火墙")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {hasZoneRules
                ? tr("已标记 IoT {0} 台", zoneStateData.iotCount)
                : snap.firewallRules.length > 0
                  ? tr("内核策略 {0} 条", snap.firewallRules.length)
                  : tr("fw4 默认区域基线")}
            </span>
          </div>
          <a href="/policy" className="u5-btn u5-btn-secondary">
            <span>{tr("管理安全域矩阵")}</span>
            <ArrowUpRight size={13} />
          </a>
        </div>

        <div className="grid grid-cols-3 gap-2.5">
          <div className="rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3.5 py-3">
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("已生效")}</div>
            <div className="u5-mono mt-1 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ok)]">
              {enforcedCount !== null ? enforcedCount : snap.firewallRules.length > 0 ? fallbackEnabled : "—"}
            </div>
          </div>
          <div className="rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3.5 py-3">
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("待核实")}</div>
            <div className="u5-mono mt-1 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-warn)]">
              {pendingCount !== null ? pendingCount : "—"}
            </div>
          </div>
          <div className="rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3.5 py-3">
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("已停用")}</div>
            <div className="u5-mono mt-1 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink-2)]">
              {disabledCount !== null ? disabledCount : snap.firewallRules.length > 0 ? fallbackDisabled : "—"}
            </div>
          </div>
        </div>
      </section>

      <section className="u5-m-card flex flex-col gap-2.5 p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{tr("区域策略明细")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {hasZoneRules ? tr("{0} 条", visibleZoneRules.length) : snap.firewallRules.length > 0 ? tr("{0} 条", snap.firewallRules.length) : ""}
          </span>
        </div>

        {zoneStateData.status === "loading" ? (
          <div className="py-4 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("正在读取安全域策略…")}</div>
        ) : hasZoneRules && visibleZoneRules.length > 0 ? (
          <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
            {visibleZoneRules.map((r) => {
              const tone = zoneStatusTone(r);
              return (
                <div key={r.id} className="flex items-center justify-between gap-3 py-2.5 text-[length:var(--u5-fs-sm)] last:border-b-0">
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-medium text-[var(--u5-ink)]">{displayZoneRuleName(r)}</div>
                    <div className="u5-mono mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      <span>
                        {zoneShortZh(r.srcZone)} → {zoneShortZh(r.dstZone)}
                      </span>
                      <span
                        className={`u5-badge rounded-[var(--u5-r-xs)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${zoneActionBadgeClass(r.action)}`}
                      >
                        {zoneActionLabel(r.action)}
                      </span>
                      <span>{displayProtoPort(r)}</span>
                    </div>
                  </div>
                  <span
                    className={`u5-badge shrink-0 rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${zoneStatusBadgeClass(tone)}`}
                  >
                    {zoneState(r)}
                  </span>
                </div>
              );
            })}
          </div>
        ) : snap.firewallRules.length > 0 ? (
          <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
            {snap.firewallRules.map((r) => (
              <div key={r.id} className="flex items-center justify-between gap-3 py-2.5 text-[length:var(--u5-fs-sm)] last:border-b-0">
                <div className="min-w-0 flex-1">
                  <div className="truncate font-medium text-[var(--u5-ink)]">{r.name}</div>
                  <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {r.src} → {r.dst} / {r.action === "block" ? tr("拦截") : r.action === "return-only" ? tr("端口限制") : tr("允许")}
                  </div>
                </div>
                <span
                  className={`u5-badge ${
                    r.enabled
                      ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                      : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                  }`}
                >
                  {r.enabled ? tr("已启用") : tr("已停用")}
                </span>
              </div>
            ))}
          </div>
        ) : (
          <div className="py-4 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {zoneStateData.status === "failed" ? tr("安全域状态读取失败，请前往安全域矩阵核对") : tr("当前仅按 fw4 默认区域基线运行")}
          </div>
        )}
      </section>

      <section className="u5-m-card flex flex-wrap items-center justify-between gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
        <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{tr("端口转发与 UPnP")}</span>
        <button
          type="button"
          onClick={() => onSelectSection("portforward")}
          className="u5-btn u5-btn-secondary"
        >
          <span>{tr("前往端口转发")}</span>
          <ArrowUpRight size={13} />
        </button>
      </section>
    </div>
  );
}

export function SettingsSectionBody({
  active,
  snap,
  live,
  compact,
  themePref,
  onChangeThemePref,
  armedKey,
  busyKey,
  onWanReconnect,
  onSysMsg,
  onSelectSection,
  portForwardSlot,
  crontabSlot,
  systemBackupSlot,
  systemMaintenanceSlot,
}: SettingsSectionBodyProps) {
  const product = useProduct();
  const [ota, setOta] = useState<OtaStatus | null>(null);
  const [otaError, setOtaError] = useState<string | null>(null);
  const [checkingOta, setCheckingOta] = useState(false);
  const [dnsStats, setDnsStats] = useState<DnsStatTotals | null>(null);
  const [dnsUpCn, setDnsUpCn] = useState(() => localStorage.getItem("hl-dns-up-cn") ?? "");
  const [dnsUpGlobal, setDnsUpGlobal] = useState(() => localStorage.getItem("hl-dns-up-global") ?? tr("随 Open-Box 代理分流"));
  const [proxyInfo, setProxyInfo] = useState<ProxyCorePayload | null>(null);
  useDeferPageUpdate(checkingOta);

  useEffect(() => {
    const ctrl = new AbortController();
    void fetchProxyCore(ctrl.signal).then((info) => {
      if (!ctrl.signal.aborted) setProxyInfo(info);
    });
    return () => ctrl.abort();
  }, []);

  useEffect(() => {
    const ctrl = new AbortController();
    getJSON<OtaStatus>("/api/v1/system/ota", ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) setOta(res);
      })
      .catch((err: unknown) => {
        if (!ctrl.signal.aborted) {
          if (!(err instanceof DOMException && err.name === "AbortError")) {
            console.warn("[SettingsSectionBody] OTA check failed:", err);
          }
          setOta(null);
        }
      });
    return () => ctrl.abort();
  }, []);

  const checkOta = async () => {
    if (checkingOta) return;
    setCheckingOta(true);
    setOtaError(null);
    onSysMsg(null);
    try {
      const res = await postJSON<OtaStatus>("/api/v1/system/ota", {});
      setOta(res);
      if (res.status === "error" && res.error) setOtaError(trServer(res.error));
    } catch (e) {
      setOtaError(errorText(e));
    } finally {
      setCheckingOta(false);
    }
  };

  if (active === "firewall") {
    return <FirewallZoneSection snap={snap} onSelectSection={onSelectSection} />;
  }

  if (active === "wan") {
    return (
      <>
        <section className="u5-m-card flex flex-col gap-4 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="u5-sec-title">{tr("外网宽带")}</span>
            <button
              type="button"
              disabled={busyKey === "wan"}
              onClick={onWanReconnect}
              className={`u5-btn ${armedKey === "wan" ? "u5-btn-danger" : "u5-btn-secondary"}`}
            >
              <RefreshCw size={13} className={busyKey === "wan" ? "animate-spin" : ""} />
              <span>{armedKey === "wan" ? tr("确认重拨") : tr("PPPoE 重拨")}</span>
            </button>
          </div>
          <div className="grid grid-cols-1 gap-x-8 gap-y-2.5 py-1 text-[length:var(--u5-fs-sm)] sm:grid-cols-2">
            <div className="flex justify-between">
              <span className="text-[var(--u5-ink-3)]">{tr("运营商线路")}</span>
              <span className="font-medium text-[var(--u5-ink)]">{snap.router.ispDisplay || snap.router.ispName}</span>
            </div>
            <div className="flex justify-between">
              <span className="text-[var(--u5-ink-3)]">{tr("公网 IPv4")}</span>
              <WanAddrToggle
                value={snap.router.wanIp || ""}
                mask={maskWanAddr(snap.router.wanIp || "")}
                className="u5-mono font-medium text-[var(--u5-ink)]"
              />
            </div>
            <div className="flex flex-col justify-between gap-1 [overflow-wrap:anywhere] md:flex-row">
              <span className="text-[var(--u5-ink-3)]">{tr("IPv6 前缀")}</span>
              <WanAddrToggle
                value={snap.router.wanAddress?.ipv6Prefix || ""}
                mask={maskWanAddr(snap.router.wanAddress?.ipv6Prefix || "")}
                className="u5-mono font-medium text-[var(--u5-ink)]"
              />
            </div>
            <div className="flex justify-between">
              <span className="text-[var(--u5-ink-3)]">{tr("当前拨号状态")}</span>
              <span className="font-medium text-[var(--u5-ok)]">{snap.router.publicState}</span>
            </div>
          </div>
        </section>
        <WanEventsPanel />
      </>
    );
  }

  if (active === "lan") return <DhcpLedgerPanel />;

  if (active === "dns") {
    const dnsHitPct = dnsStats && dnsStats.queries > 0 ? ((dnsStats.cached / dnsStats.queries) * 100).toFixed(1) + "%" : "—";
    const dnsCnOptions = [
      { value: "", label: tr("未指定") },
      { value: "223.5.5.5", label: "223.5.5.5（" + tr("阿里公共 DNS") + "）" },
      { value: "119.29.29.29", label: "119.29.29.29（" + tr("腾讯 DNSPod") + "）" },
      { value: "114.114.114.114", label: "114.114.114.114" },
      { value: "180.76.76.76", label: "180.76.76.76（" + tr("百度公共 DNS") + "）" },
    ];
    const dnsGlobalOptions = [
      { value: "openbox", label: "Open-Box" },
      { value: "openclash", label: "OpenClash" },
      { value: "DoH/DoT", label: "DoH/DoT" },
    ];
    const activeCore =
      proxyInfo?.selection === "openclash" || proxyInfo?.active.core === "openclash"
        ? "openclash"
        : proxyInfo
          ? "openbox"
          : dnsUpGlobal === tr("随 OpenClash 代理分流")
            ? "openclash"
            : "openbox";
    const selectedGlobal = dnsUpGlobal === "DoH/DoT" ? "DoH/DoT" : activeCore;
    const onGlobalChange = async (value: string) => {
      if (value === "DoH/DoT") {
        setDnsUpGlobal(value);
        localStorage.setItem("hl-dns-up-global", value);
        return;
      }
      const updated = await sendProxyCore(value);
      if (updated) setProxyInfo(updated);
      const nextUp = value === "openclash" ? tr("随 OpenClash 代理分流") : tr("随 Open-Box 代理分流");
      setDnsUpGlobal(nextUp);
      localStorage.setItem("hl-dns-up-global", nextUp);
      await telemetryStore.refreshNow(true);
    };
    return (
      <div className="flex flex-col gap-6">
        <section className="u5-m-card flex flex-col gap-4 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
          <span className="u5-sec-title">{tr("DNS 上游")}</span>
          <div className="grid grid-cols-1 gap-x-8 gap-y-3 py-1 text-[length:var(--u5-fs-sm)] sm:grid-cols-2">
            <div className="flex justify-between">
              <span className="text-[var(--u5-ink-3)]">{tr("运行模式")}</span>
              <span className="u5-mono font-medium text-[var(--u5-ink)]">{snap.dns.mode}</span>
            </div>
            <div className="flex justify-between">
              <span className="text-[var(--u5-ink-3)]">{tr("缓存命中率")}</span>
              <span className="u5-mono font-medium text-[var(--u5-ok)]">{dnsHitPct}</span>
            </div>
            <div className="flex items-center justify-between gap-3">
              <span className="text-[var(--u5-ink-3)]">{tr("国内上游 DNS")}</span>
              <UniFiSelect
                ariaLabel={tr("国内上游 DNS")}
                value={dnsUpCn}
                onChange={(v) => { setDnsUpCn(v); localStorage.setItem("hl-dns-up-cn", v); }}
                options={dnsCnOptions}
              />
            </div>
            <div className="flex items-center justify-between gap-3">
              <span className="text-[var(--u5-ink-3)]">{tr("境外加密上游")}</span>
              <div className="flex flex-wrap items-center justify-end gap-1">
                {dnsGlobalOptions.map((opt) => (
                  <button
                    key={opt.value}
                    type="button"
                    aria-pressed={selectedGlobal === opt.value}
                    onClick={() => void onGlobalChange(opt.value)}
                    className={`rounded-[var(--u5-r-ctrl)] border px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium transition ${
                      selectedGlobal === opt.value
                        ? "border-[var(--u5-blue)]/60 bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                        : "border-[var(--u5-border)] text-[var(--u5-ink-2)] hover:border-[var(--u5-blue)]/60 hover:text-[var(--u5-ink)]"
                    }`}
                  >
                    {opt.label}
                  </button>
                ))}
                {proxyInfo && selectedGlobal !== "DoH/DoT" && (
                  <div className="w-full text-right text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {proxyInfo.active.label} · {proxyInfo.active.online ? (proxyInfo.active.version || tr("已连接")) : tr("未启动")}
                  </div>
                )}
              </div>
            </div>
          </div>
        </section>
        <DnsObservePanel
          snap={snap}
          live={live}
          onStats={setDnsStats}
          coreKey={activeCore}
          coreLabel={proxyInfo ? `${proxyInfo.active.label} · ${proxyInfo.active.online ? (proxyInfo.active.version || tr("已连接")) : tr("未启动")}` : undefined}
        />
      </div>
    );
  }

  if (active === "portforward") return <>{portForwardSlot}</>;

  if (active === "ddns") {
    return (
      <>
        <ExposurePanel />
        <NotifyPanel />
      </>
    );
  }

  if (active === "vpn") {
    return (
      <section className="u5-m-card flex flex-col gap-4 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
        <div className="flex items-center justify-between">
          <span className="u5-sec-title">{tr("Tailscale 子网路由")}</span>
          <span
            className={`u5-badge ${
              snap.tailscale.online
                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
            }`}
          >
            {snap.tailscale.online ? tr("在线托管中") : <OfflineTag />}
          </span>
        </div>
        <div className="grid grid-cols-1 gap-x-8 gap-y-3 py-1 text-[length:var(--u5-fs-sm)] sm:grid-cols-2">
          <div className="flex items-center justify-between gap-3">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-3)]">{tr("子网路由宣告")}</span>
            <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">{snap.tailscale.subnet || "—"}</span>
          </div>
          <div className="flex items-center justify-between gap-3">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-3)]">{tr("Tailscale 版本")}</span>
            <span className="u5-mono truncate text-right text-[var(--u5-ink)]">{snap.tailscale.version || "—"}</span>
          </div>
          <div className="flex items-center justify-between gap-3">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-3)]">{tr("直连节点")}</span>
            <span className="u5-mono whitespace-nowrap text-[var(--u5-ok)]">{tr("{0} 台", snap.tailscale.directPeers)}</span>
          </div>
          <div className="flex items-center justify-between gap-3">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-3)]">{tr("中继节点")}</span>
            <span className="u5-mono whitespace-nowrap text-[var(--u5-ink-2)]">{tr("{0} 台", snap.tailscale.relayPeers)}</span>
          </div>
        </div>
      </section>
    );
  }

  if (active === "sqm") {
    return (
      <>
        <SqmControl preview={snap.sqm.enabled ? "both" : "off"} />
        <UpnpAudit />
      </>
    );
  }

  if (active === "crontab") return <>{crontabSlot}</>;

  if (active === "ai") return <AiAccessPanel clients={snap.clients} compact={compact} />;

  if (active === "password") return <PasswordPanel />;

  return (
    <div className="flex w-full max-w-[960px] flex-col gap-4 lg:gap-6">
      <section className="u5-m-card !overflow-visible flex flex-col gap-4 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="u5-sec-title">{tr("外观与固件")}</span>
          {compact ? (
            <div className="w-full">
              <OutlineSeg
                ariaLabel={tr("外观主题")}
                value={themePref}
                onChange={onChangeThemePref}
                options={[
                  { id: "light", label: tr("浅色") },
                  { id: "dark", label: tr("深色") },
                  { id: "system", label: tr("自动") },
                ]}
              />
            </div>
          ) : (
            <CapsuleSeg
              value={themePref}
              onChange={onChangeThemePref}
              options={[
                { id: "light", label: tr("浅色") },
                { id: "dark", label: tr("深色") },
                { id: "system", label: tr("自动") },
              ]}
            />
          )}
        </div>

        <LanguageSetting />

        <div className="flex flex-wrap items-center justify-between gap-3 py-1 text-[length:var(--u5-fs-sm)]">
          <div>
            <div className="font-medium text-[var(--u5-ink)]">
              {product}
              <span className="block [overflow-wrap:anywhere] sm:inline">
                <span className="hidden sm:inline"> / </span>
                {formatFirmwareVersion(snap.router.osVersion)}
              </span>
            </div>
            <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {fmtKernel(snap.router.kernelVersion)}
              {ota?.status === "up_to_date" && tr("  已是最新固件")}
              {ota?.status === "update_available" && ota.latestVersion && (
                <span className="block [overflow-wrap:anywhere]">
                  {(() => {
                    const full = tr("发现新版本 {0}", ota.latestVersion);
                    const idx = full.lastIndexOf(ota.latestVersion);
                    return idx < 0 ? (
                      <span className="font-medium text-[var(--u5-bad)]">{full}</span>
                    ) : (
                      <>
                        {full.slice(0, idx)}
                        <span className="font-medium text-[var(--u5-bad)]">{ota.latestVersion}</span>
                        {full.slice(idx + ota.latestVersion.length)}
                      </>
                    );
                  })()}
                </span>
              )}
              {otaError && <span className="block [overflow-wrap:anywhere]">{otaError}</span>}
            </div>
          </div>
          <button
            type="button"
            disabled={checkingOta}
            onClick={() => void checkOta()}
            className="u5-btn u5-btn-secondary"
          >
            <RefreshCw size={13} className={checkingOta ? "animate-spin" : ""} />
            <span>{checkingOta ? tr("检查中…") : tr("检查更新")}</span>
          </button>
        </div>
      </section>

      {systemBackupSlot}

      {systemMaintenanceSlot}

      <section className="u5-m-card p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
        <div className="mb-3 flex items-center justify-between">
          <span className="u5-sec-title">{tr("审计日志")}</span>
        </div>
        <AuditLogPanel
          devices={snap.clients.map((c) => ({
            name: c.alias || c.name,
            ip: c.ip,
            mac: c.mac,
          }))}
        />
      </section>
    </div>
  );
}
