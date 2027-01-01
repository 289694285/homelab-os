import { tr } from "../../i18n/index.ts";
import { useEffect, useState } from "react";
import { Button } from "../ui/Primitives";
import { useControlStatus } from "./controlHooks";
import { controlStore, isTrustedDevice, untrustDevice } from "./controlModel";

/**
 * The trust row at the bottom of a client's control card. Only a trusted
 * device shows it. Untrusting sends the device back through the new-device
 * confirmation the next time it appears; an online device may be untrusted.
 * Every hook runs before the early return so the hook order stays stable.
 */
export function DeviceTrustControls({ mac, name }: { mac: string; name: string }) {
  const status = useControlStatus();
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const modalKey = confirming ? mac : "";
  // The dialog closes itself after a 10-second countdown shown on the
  // cancel button, so an unanswered confirmation never lingers.
  const [countdown, setCountdown] = useState(10);
  useEffect(() => { void controlStore.refresh(); }, []);
  useEffect(() => {
    if (!modalKey) return;
    setCountdown(10);
    const t = setInterval(() => setCountdown(c => (c <= 1 ? 0 : c - 1)), 1000);
    return () => clearInterval(t);
  }, [modalKey]);
  useEffect(() => {
    if (!modalKey || countdown > 0) return;
    if (busy) { setCountdown(10); return; }
    setConfirming(false);
  }, [modalKey, countdown]);

  if (!isTrustedDevice(status, mac)) return null;

  const confirm = async () => {
    setBusy(true);
    setError(null);
    try {
      const res = await untrustDevice(mac);
      controlStore.set(res.status);
      setConfirming(false);
    } catch (e) {
      setError(e instanceof Error ? e.message : tr("操作失败"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <div className="flex min-h-[44px] items-center justify-between gap-3 border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-base)]">
        <span className="text-[var(--u5-ink)]">{tr("设备信任")}</span>
        <Button className="control-action" variant="danger" onClick={() => { setConfirming(true); setError(null); }}>
          {tr("取消信任")}
        </Button>
      </div>
      {confirming && (
        <div className="control-modal-backdrop" onClick={() => { if (!busy) setConfirming(false); }}>
          <div className="control-modal" role="dialog" aria-modal="true" aria-labelledby="untrust-modal-title"
            onClick={e => e.stopPropagation()}>
            <div className="control-modal-head">
              <div className="control-modal-icon" aria-hidden="true">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
                  <path d="M12 3l7 3v5c0 4.6-3 8.4-7 10-4-1.6-7-5.4-7-10V6l7-3z" />
                  <path d="M9 9.5l6 5M15 9.5l-6 5" />
                </svg>
              </div>
              <div className="control-modal-headtext">
                <h2 id="untrust-modal-title">{tr("取消信任 {0}？", name)}</h2>
                <p className="control-modal-desc">{tr("该设备将退回普通设备，再次出现时需重新确认信任")}</p>
              </div>
            </div>
            <div className="control-modal-device">
              <span className="control-modal-dot" aria-hidden="true" />
              <span className="control-modal-name">{name}</span>
              <span className="control-modal-mac">{mac}</span>
            </div>
            {error && <p role="alert" className="control-error">{error}</p>}
            <div className="control-modal-divider" aria-hidden="true" />
            <div className="control-modal-actions">
              <Button variant="secondary" disabled={busy} onClick={() => setConfirming(false)}>
                {tr("取消")} ({countdown}s)
              </Button>
              <Button variant="danger-solid" disabled={busy} onClick={() => void confirm()}>{tr("确认取消信任")}</Button>
            </div>
          </div>
        </div>
      )}
    </>
  );
}
