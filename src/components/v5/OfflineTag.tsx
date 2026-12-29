import { tr } from "../../i18n/index.ts";

/** Standalone "离线" status label, always shown in the error colour. */
export function OfflineTag() {
  return <span className="text-[var(--u5-bad)]">{tr("离线")}</span>;
}
