import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useState } from "react";
import {
  IconRefresh as RotateCw,
} from "../../components/v5/KubaiIcons";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { Button, StatusPulseDot, ToggleSwitch } from "../../components/ui/Primitives";
import { CapsuleSeg, UniFiSelect } from "../../components/v5/UniFiPrimitives";
import {
  errorText,
  fmtBytes,
  fmtTime,
  getJSON,
  postJSON,
  type SmartDeviceInfo,
  type SmartReport,
  type WakeReport,
} from "../../components/tools/toolsApi";

export type DiskRoot = "nvme" | "sata" | (string & {});

export const ROOTS = [
  { id: "nvme", label: "NVMe" },
  { id: "sata", label: tr("机械盘") },
] as const;

export const POWER: Record<string, string> = {
  active: tr("运行中"),
  standby: tr("休眠"),
  unknown: tr("状态未知"),
};

interface HdIdleConfig {
  available: boolean;
  enabled: boolean;
  disk: string;
  idleMinutes: number;
  running: boolean;
}

const IDLE_MINUTE_OPTIONS = [5, 10, 15, 30, 60] as const;

export function WakeList({ report }: { report: WakeReport }) {
  if (report.events.length === 0) return <div className="tool-empty">{tr("本次运行以来没有唤醒记录")}</div>;
  return (
    <div className="tool-list">
      {report.events.map((ev) => (
        <div key={ev.ts} className="tool-row">
          <div className="main">
            <div className="u5-mono text-[length:var(--u5-fs-base)] text-[var(--u5-ink)]">
              {fmtTime(ev.ts)}
              {ev.inferred ? tr(" / 推测") : ""}
            </div>
            <div className="meta [overflow-wrap:anywhere]">
              {ev.internal
                ? `HomeLab ${ev.internal}`
                : ev.holders.length > 0
                  ? tr("占用进程 {0}", ev.holders.join(" / "))
                  : tr("未发现占用进程")}
            </div>
          </div>
          <div className="shrink-0 text-right u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            <div>
              {tr("读 {0} 次 / {1}", ev.reads, fmtBytes(ev.readKb * 1024))}
            </div>
            <div>
              {tr("写 {0} 次 / {1}", ev.writes, fmtBytes(ev.writeKb * 1024))}
            </div>
          </div>
        </div>
      ))}
    </div>
  );
}

export function WakeSection({ hdIdleEndpoint = "/api/v1/system/hd-idle" }: { hdIdleEndpoint?: string }) {
  const [report, setReport] = useState<WakeReport | null>(null);
  const [hdIdle, setHdIdle] = useState<HdIdleConfig | null>(null);
  const [savingIdle, setSavingIdle] = useState(false);
  useDeferPageUpdate(savingIdle);
  const [feedback, setFeedback] = useState<{ msg: string; error: string }>({ msg: "", error: "" });
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const ctrl = new AbortController();
    getJSON<WakeReport>("/api/v1/tools/storage/wake", ctrl.signal)
      .then(setReport)
      .catch((e) => {
        if (!ctrl.signal.aborted) setFeedback((f) => ({ ...f, error: errorText(e) }));
      });
    getJSON<HdIdleConfig>(hdIdleEndpoint, ctrl.signal)
      .then((cfg) => {
        if (!ctrl.signal.aborted) setHdIdle(cfg);
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load hd-idle config", err);
      });
    return () => ctrl.abort();
  }, [reload, hdIdleEndpoint]);

  const updateHdIdle = async (nextEnabled: boolean, nextMinutes: number) => {
    if (savingIdle) return;
    setSavingIdle(true);
    setFeedback({ msg: "", error: "" });
    try {
      const res = await postJSON<{ ok: boolean; config: HdIdleConfig }>(hdIdleEndpoint, {
        enabled: nextEnabled,
        idleMinutes: nextMinutes,
      });
      if (res.config) setHdIdle(res.config);
      setFeedback({
        msg: nextEnabled ? tr("已启用 {0} 分钟空闲休眠", nextMinutes) : tr("已停用空闲自动休眠"),
        error: "",
      });
    } catch (e) {
      setFeedback({ msg: "", error: errorText(e) });
    } finally {
      setSavingIdle(false);
    }
  };

  return (
    <div className="tool-stack">
      <div className="tool-bar">
        <StatusPulseDot
          tone={report?.state === "active" ? "green" : report?.state === "standby" ? "amber" : "muted"}
          pulse={false}
          size="xs"
        />
        <span className="text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">
          {report ? POWER[report.state] ?? POWER.unknown : "—"}
        </span>
        <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {tr("最近读写 {0}", fmtTime(report?.lastIoAt))}
        </span>
        <Button
          variant="ghost"
          className="ml-auto tool-touch"
          onClick={() => setReload((n) => n + 1)}
          aria-label={tr("刷新唤醒记录")}
        >
          <RotateCw size={13} />
        </Button>
      </div>
      {hdIdle?.available && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 px-3 py-2 text-[length:var(--u5-fs-sm)]">
          <div className="flex items-center gap-2">
            <span className="font-medium text-[var(--u5-ink)]">{tr("机械盘自动休眠")}</span>
            <span className="font-code text-[var(--u5-ink-3)]">{hdIdle.disk}</span>
          </div>
          <div className="flex items-center gap-2">
            <UniFiSelect
              ariaLabel={tr("空闲休眠时长")}
              disabled={savingIdle}
              value={String(
                IDLE_MINUTE_OPTIONS.includes(hdIdle.idleMinutes as (typeof IDLE_MINUTE_OPTIONS)[number])
                  ? hdIdle.idleMinutes
                  : 10,
              )}
              onChange={(v) => void updateHdIdle(hdIdle.enabled, Number(v))}
              options={IDLE_MINUTE_OPTIONS.map((m) => ({ value: String(m), label: tr("{0} 分钟", m) }))}
            />
            <ToggleSwitch
              checked={hdIdle.enabled}
              ariaLabel={tr("切换机械盘自动休眠")}
              onChange={() => {
                if (!savingIdle) void updateHdIdle(!hdIdle.enabled, hdIdle.idleMinutes);
              }}
            />
          </div>
        </div>
      )}
      {feedback.msg && (
        <div className="tool-note" role="status">
          {feedback.msg}
        </div>
      )}
      {feedback.error && (
        <div className="tool-note" data-tone="err" role="alert">
          {feedback.error}
        </div>
      )}
      {report && <WakeList report={report} />}
    </div>
  );
}

const SMART_KIND_LABEL: Record<string, string> = {
  nvme: "NVMe",
  ssd: tr("固态硬盘"),
  hdd: tr("机械盘"),
  usb: tr("USB 存储"),
};
const SMART_KIND_ORDER: Record<string, number> = { nvme: 0, ssd: 1, hdd: 2, usb: 3 };

export function SmartSection() {
  const [devices, setDevices] = useState<SmartDeviceInfo[] | null>(null);
  const [disk, setDisk] = useState("");
  const [report, setReport] = useState<SmartReport | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const ctrl = new AbortController();
    const load = () =>
      getJSON<{ devices: SmartDeviceInfo[] }>("/api/v1/tools/storage/smart", ctrl.signal)
        .then((d) => {
          const list = (d.devices ?? [])
            .filter((x) => x && x.id && x.kind && SMART_KIND_ORDER[x.kind] !== undefined)
            .sort((a, b) => (SMART_KIND_ORDER[a.kind] ?? 9) - (SMART_KIND_ORDER[b.kind] ?? 9));
          if (ctrl.signal.aborted) return;
          setDevices(list);
          setDisk((cur) => (cur && list.some((x) => x.id === cur) ? cur : list[0]?.id ?? ""));
        })
        .catch((e) => {
          // Older agent without the device list: fall back to the legacy roots.
          if (!ctrl.signal.aborted) {
            setDevices([
              { id: "nvme", device: "/dev/nvme0", kind: "nvme" },
              { id: "sata", device: "/dev/sda", kind: "hdd" },
            ]);
            setDisk((cur) => cur || "nvme");
            setError(errorText(e));
          }
        });
    void load();
    const timer = window.setInterval(() => void load(), 10000);
    return () => {
      ctrl.abort();
      window.clearInterval(timer);
    };
  }, []);

  useEffect(() => {
    if (!disk) return;
    const ctrl = new AbortController();
    setReport(null);
    setError("");
    setLoading(true);
    getJSON<SmartReport>(`/api/v1/tools/storage/smart?disk=${disk}`, ctrl.signal)
      .then(setReport)
      .catch((e) => {
        if (!ctrl.signal.aborted) setError(errorText(e));
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false);
      });
    return () => ctrl.abort();
  }, [disk, reload]);

  const tabs = useMemo(() => {
    const counts = new Map<string, number>();
    return (devices ?? []).map((d) => {
      const base = SMART_KIND_LABEL[d.kind] ?? tr("硬盘");
      const n = (counts.get(base) ?? 0) + 1;
      counts.set(base, n);
      return { id: d.id, label: n > 1 ? `${base} ${n}` : base };
    });
  }, [devices]);
  const curDev = devices?.find((d) => d.id === disk);

  return (
    <div className="tool-stack">
      <div className="tool-bar">
        {devices === null ? (
          <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("正在读取磁盘列表…")}</span>
        ) : tabs.length === 0 ? (
          <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("没有可读取 S.M.A.R.T. 的磁盘")}</span>
        ) : (
          <CapsuleSeg options={tabs} value={disk} onChange={setDisk} />
        )}
        <Button
          variant="ghost"
          className="ml-auto tool-touch"
          disabled={loading}
          onClick={() => setReload((n) => n + 1)}
          aria-label={tr("重新读取")}
        >
          <RotateCw size={13} className={loading ? "animate-spin" : ""} />
        </Button>
      </div>
      {curDev?.device && (
        <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {curDev.model ? `${curDev.model} · ` : ""}
          {curDev.device}
        </div>
      )}
      {error && (
        <div className="tool-note" data-tone="err" role="alert">
          {error}
        </div>
      )}
      {report && report.state !== "active" && report.attrs.length > 0 && (
        <div className="tool-note" data-tone="warn">
          {tr("机械盘{0}，未读取属性以免唤醒。{1}", POWER[report.state] ?? POWER.unknown, report.attrs.length > 0 ? tr("下方为 {0} 的读数。", fmtTime(report.readAt)) : "")}
        </div>
      )}
      {report && report.attrs.length === 0 && !error && !loading && (
        <div className="tool-empty">{tr("未检测到该类型的磁盘")}</div>
      )}
      {report && report.attrs.length > 0 && (
        <div className="tool-list">
          {report.attrs.map((a) => (
            <div key={`${a.id ?? ""}${a.name}`} className="tool-row">
              <div className="main">
                <div
                  className={`text-[length:var(--u5-fs-base)] [overflow-wrap:anywhere] ${
                    a.failed ? "text-[var(--u5-bad)]" : "text-[var(--u5-ink)]"
                  }`}
                >
                  {a.name}
                  {a.failed ? tr(" / 已超阈值") : ""}
                </div>
                {a.value && (
                  <div className="meta">
                    {tr("当前 {0} / 最差 {1} / 阈值 {2}", a.value, a.worst, a.thresh)}
                  </div>
                )}
              </div>
              <span className="tool-mono shrink-0 text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)]">{a.raw}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
