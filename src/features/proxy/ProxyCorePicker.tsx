import { useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { UniFiSelect } from "../../components/v5/UniFiPrimitives";
import { telemetryStore } from "../../store/telemetryStore";
import { fetchProxyCore, sendProxyCore, type ProxyCorePayload } from "../../engine/api/proxyCoreApi.ts";

type CoreValue = "openbox" | "openclash";

const CORE_OPTIONS: Array<{ value: CoreValue; label: string }> = [
  { value: "openbox", label: "Open-Box" },
  { value: "openclash", label: "OpenClash" },
];

function isCoreValue(v: string): v is CoreValue {
  return v === "openbox" || v === "openclash";
}

/**
 * Lets the operator pick which locally installed proxy core (Open-Box or
 * OpenClash) HomeLab reads status/rules/connections from.
 */
export function ProxyCorePicker() {
  const [info, setInfo] = useState<ProxyCorePayload | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const ctrl = new AbortController();
    void fetchProxyCore(ctrl.signal).then((next) => {
      if (!ctrl.signal.aborted) setInfo(next);
    });
    return () => ctrl.abort();
  }, []);

  if (!info) return null;

  const value: CoreValue = isCoreValue(info.selection)
    ? info.selection
    : isCoreValue(info.active.core)
      ? info.active.core
      : "openbox";

  const change = async (next: CoreValue) => {
    if (busy || next === value) return;
    setBusy(true);
    try {
      const updated = await sendProxyCore(next);
      if (updated) setInfo(updated);
      await telemetryStore.refreshNow(true);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex items-center justify-between gap-2 py-[3px] text-[length:var(--u5-fs-sm)]">
      <span className="shrink-0 text-[var(--u5-ink-2)]">{tr("代理软件")}</span>
      <UniFiSelect<CoreValue>
        value={value}
        onChange={(next) => void change(next)}
        options={CORE_OPTIONS}
        disabled={busy}
        ariaLabel={tr("代理软件")}
      />
    </div>
  );
}
