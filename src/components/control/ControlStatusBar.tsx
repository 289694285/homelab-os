import { tr } from "../../i18n/index.ts";
import { DeviceIcon } from "../DeviceIcon";
import { useEffect, useRef, useState } from "react";
import {
  IconChevronDown as ChevronDown,
} from "../v5/KubaiIcons";
import { pollVisible } from "../../engine/visiblePolling";
import { Button } from "../ui/Primitives";
import { useConfirmedAction, useControlStatus } from "./controlHooks";
import { armGuard, controlStore, forgetDevice, formatRemaining, isPaused, modeLabel, releaseDevice, sameMac, statusChips, trustDevice, type ControlStatus } from "./controlModel";

/**
 * Always-on strip under the top bar. It renders nothing unless a device is
 * paused, LAN only or exempted, a network change awaits confirmation, or an
 * unknown device joined. Lists and the dashboard stay read only.
 */
export function ControlStatusBar({ onOpenDevice }: { onOpenDevice: (mac: string) => boolean }) {
  const status = useControlStatus();
  const [open, setOpen] = useState(false);
  const [releasing, setReleasing] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<string | null>(null);
  const releaseGuard = useRef(armGuard());
  const deleteGuard = useRef(armGuard());
  const action = useConfirmedAction();

  useEffect(() => {
    let request: AbortController;
    return pollVisible(() => {
      request = new AbortController();
      return controlStore.refresh(request.signal);
    }, () => request?.abort(), 15_000, true);
  }, []);

  const openDevice = (mac: string) => {
    if (!onOpenDevice(mac)) {
      action.setError(tr("设备暂不在列表中"));
      return;
    }
    action.cancel();
    action.setError(null);
    setReleasing(null);
    setDeleting(null);
    setOpen(false);
  };

  // Hide the "暂停上网 N" summary chip; paused new devices already show their
  // own red "禁止联网" toggle in the row below.
  const chips = statusChips(status).filter(c => c.key !== "pause");
  if (!status || chips.length === 0) return null;
  // New-device rows already carry the pause/resume toggle; skip their duplicate
  // paused row in the controlled-devices list above.
  const controlledDevices = status.devices.filter(
    d => !status.newDevices.some(n => sameMac(n.mac, d.mac))
  );
  // Pausing a new device is confirmed in a modal dialog rather than the strip.
  const pauseTarget = action.armed && action.armed.intent.action === "pause"
    ? status.newDevices.find(n => sameMac(n.mac, action.armed!.intent.mac))
    : undefined;

  const run = async (work: () => Promise<{ status: ControlStatus }>) => {
    action.setError(null);
    try { controlStore.set((await work()).status); }
    catch (e) { action.setError(e instanceof Error ? e.message : tr("操作失败")); }
  };
  const release = (mac: string) => {
    if (releasing !== mac) { releaseGuard.current.arm(); setReleasing(mac); return; }
    if (!releaseGuard.current.ready()) return;
    setReleasing(null);
    void run(() => releaseDevice(mac));
  };
  const forget = (mac: string) => {
    if (status?.newDevices.some(d => sameMac(d.mac, mac) && d.online)) return;
    if (deleting !== mac) { deleteGuard.current.arm(); setDeleting(mac); return; }
    if (!deleteGuard.current.ready()) return;
    setDeleting(null);
    void run(() => forgetDevice(mac));
  };

  return (
    <section className="control-bar" aria-label={tr("活跃控制")}>
      <button type="button" className="control-bar-summary" aria-expanded={open} aria-controls="control-bar-detail" onClick={() => setOpen(!open)}>
        <span className="control-chips">
          {chips.map(c => <span key={c.key} className="control-chip" data-tone={c.tone}>{c.text}</span>)}
        </span>
        <ChevronDown size={14} className={open ? "rotate-180" : ""} aria-hidden="true" />
      </button>
      {open && (
        <div id="control-bar-detail" className="control-bar-detail">
          {action.error && <p role="alert" className="control-error">{action.error}</p>}
          {controlledDevices.map(d => (
            <div key={d.mac} className="control-row">
              <DeviceIcon mac={d.mac} name={d.name} size={28} />
              <button type="button" className="control-row-name" onClick={() => openDevice(d.mac)}>
                <span className="truncate">{d.name}</span>
                <span className="control-row-state">
                  {d.emergencySec ? tr("临时放行 {0}", formatRemaining(d.emergencySec)) : modeLabel(d.mode) + (d.mode === "guard" ? "" : " / " + formatRemaining(d.remainingSec))}
                </span>
              </button>
              <Button className="control-action" variant={releasing === d.mac ? "primary" : "secondary"} onClick={() => release(d.mac)}>
                {releasing === d.mac ? tr("确认恢复") : tr("恢复")}
              </Button>
            </div>
          ))}
          {status.newDevices.map(d => {
            const entry = status.devices.find(k => sameMac(k.mac, d.mac));
            const paused = Boolean(entry && isPaused(entry.mode) && !entry.emergencySec);
            const self = sameMac(status.operator?.mac, d.mac);
            const writable = Boolean(status.available && status.armed) && !self;
            return (
              <div key={"new-" + d.mac} className="control-row">
                <DeviceIcon mac={d.mac} name={d.name} size={28} />
                <button type="button" className="control-row-name" onClick={() => openDevice(d.mac)}>
                  <span className="truncate">{d.name}</span>
                  <span className="control-row-state u5-mono">{d.mac}{d.randomMac ? tr(" / 随机 MAC") : ""}{d.ssid ? " / " + d.ssid : ""}</span>
                </button>
                <div className="control-actions">
                  <Button className="control-action" variant="secondary" onClick={() => void run(() => trustDevice(d.mac))}>{tr("信任")}</Button>
                  <Button className="control-action" onClick={() => openDevice(d.mac)}>{tr("高级管控")}</Button>
                  <Button className="control-action" data-net={paused ? "paused" : "ok"} variant="secondary" aria-pressed={paused}
                    disabled={action.busy || (!paused && !writable)}
                    title={paused ? tr("点击恢复上网") : tr("点击暂停上网")}
                    onClick={() => {
                      if (paused) void run(() => releaseDevice(d.mac));
                      else void action.request({ action: "pause", mac: d.mac, duration: "forever" }, tr("暂停 {0} 上网", d.name));
                    }}>
                    {tr("禁止联网")}
                  </Button>
                  <Button className="control-action" variant={deleting === d.mac ? "danger-solid" : "danger"}
                    disabled={Boolean(d.online)} title={d.online ? tr("设备在线，无法删除") : undefined}
                    onClick={() => forget(d.mac)}>
                    {deleting === d.mac ? tr("确认删除设备") : tr("删除设备")}
                  </Button>
                </div>
              </div>
            );
          })}
          {action.armed && !pauseTarget && (
            <div className="control-confirm" role="group" aria-label={tr("确认操作")}>
              <span className="control-confirm-text">{action.armed.label}</span>
              <div className="control-actions">
                <Button className="control-action" variant="ghost" onClick={action.cancel}>{tr("取消")}</Button>
                <Button className="control-action" variant="danger-solid" disabled={action.busy} onClick={() => void action.confirm()}>{tr("确认")}</Button>
              </div>
            </div>
          )}
        </div>
      )}
      {pauseTarget && action.armed && (
        <div className="control-modal-backdrop" onClick={() => { if (!action.busy) action.cancel(); }}>
          <div className="control-modal" role="dialog" aria-modal="true" aria-labelledby="control-pause-title"
            onClick={e => e.stopPropagation()}>
            <h2 id="control-pause-title">{tr("禁止 {0} 联网？", pauseTarget.name)}</h2>
            <p>{tr("该设备将无法访问互联网，可随时点击「禁止联网」恢复")}</p>
            <div className="control-modal-actions">
              <Button variant="secondary" disabled={action.busy} onClick={action.cancel}>{tr("取消")}</Button>
              <Button variant="primary" disabled={action.busy} onClick={() => void action.confirm()}>{tr("确认禁止")}</Button>
            </div>
          </div>
        </div>
      )}
    </section>
  );
}
