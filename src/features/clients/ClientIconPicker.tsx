import { useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { HardwareGlyph } from "../../components/HardwareGlyph";
import { DEVICE_ICON_GROUPS } from "../../data/deviceIcons";
import { sendLiveClientIcon } from "../../engine/api/gatewayActionsApi";
import { telemetryStore } from "../../store/telemetryStore";
import type { ClientDevice, DeviceKind } from "../../types/network";

/**
 * Shows the device's icon and lets the operator pick a more accurate one from
 * the full glyph catalogue. The choice is stored per MAC on the agent
 * (client-icons.json) and also survives a future IP/hostname change.
 */
export function ClientIconPicker({ client }: { client: ClientDevice }) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) {
        e.stopPropagation();
        setOpen(false);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, busy]);

  const choose = async (kind: DeviceKind | "") => {
    if (busy) return;
    const current = client.iconOverride ?? "";
    if (kind === current) {
      setOpen(false);
      return;
    }
    setBusy(true);
    setFailed(false);
    try {
      const ok = await sendLiveClientIcon(client.mac, kind);
      if (ok) {
        await telemetryStore.refreshNow();
        setOpen(false);
      } else {
        setFailed(true);
      }
    } catch (err) {
      console.warn("[ClientIconPicker]", err);
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <button
        type="button"
        onClick={() => {
          setFailed(false);
          setOpen(true);
        }}
        aria-label={tr("修改设备图标")}
        title={tr("修改设备图标")}
        className="flex h-12 w-12 shrink-0 items-center justify-center rounded-[var(--u5-r-panel)] bg-[var(--u5-subtle)] transition hover:bg-[var(--u5-hover)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--u5-blue)]"
      >
        <HardwareGlyph kind={client.kind} size="md" />
      </button>
      {open && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4"
          role="presentation"
          onClick={() => {
            if (!busy) setOpen(false);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-label={tr("选择设备图标")}
            className="u5-m-card flex max-h-[82vh] w-full max-w-xl flex-col gap-3 overflow-y-auto p-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between gap-3">
              <h3 className="text-[length:var(--u5-fs-md)] font-semibold">{tr("选择设备图标")}</h3>
              <button
                type="button"
                disabled={busy}
                onClick={() => setOpen(false)}
                aria-label={tr("关闭")}
                className="u5-btn u5-btn-secondary"
              >
                {tr("关闭")}
              </button>
            </div>
            <button
              type="button"
              disabled={busy}
              onClick={() => void choose("")}
              aria-pressed={!client.iconOverride}
              className={`self-start rounded-[var(--u5-r-sm)] border px-3 py-1.5 text-[length:var(--u5-fs-sm)] font-medium transition ${
                !client.iconOverride
                  ? "border-[var(--u5-blue)] bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                  : "border-[var(--u5-border)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)]"
              }`}
            >
              {tr("自动识别")}
            </button>
            {failed && (
              <p role="alert" className="text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">
                {tr("保存图标失败")}
              </p>
            )}
            {DEVICE_ICON_GROUPS.map((group) => (
              <section key={group.title} className="flex flex-col gap-1.5">
                <h4 className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-3)]">{group.title}</h4>
                <div className="grid grid-cols-4 gap-1.5 sm:grid-cols-5">
                  {group.options.map((opt) => {
                    const active = client.iconOverride === opt.kind;
                    return (
                      <button
                        key={opt.kind}
                        type="button"
                        disabled={busy}
                        onClick={() => void choose(opt.kind)}
                        aria-pressed={active}
                        className={`flex flex-col items-center gap-1 rounded-[var(--u5-r-sm)] border px-1 py-2 text-center text-[length:var(--u5-fs-sm)] transition ${
                          active
                            ? "border-[var(--u5-blue)] bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                            : "border-transparent hover:bg-[var(--u5-hover)]"
                        }`}
                      >
                        <HardwareGlyph kind={opt.kind} size="xs" />
                        <span className="leading-tight">{opt.label}</span>
                      </button>
                    );
                  })}
                </div>
              </section>
            ))}
          </div>
        </div>
      )}
    </>
  );
}
