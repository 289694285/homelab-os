import { useEffect, useState } from "react";
import { version } from "../../package.json";

export const PRODUCT = `HomeLab OS ${version}`;

/** 路由器固件版本显示为「ImmortalWrt x.y.z」。 */
export function formatFirmwareVersion(v: string): string {
  const s = (v || "").trim();
  if (!s) return "";
  return s.replace(/^ImmortalWrt固件\s*/i, "ImmortalWrt ");
}

export function useProduct(): string {
  const [product, setProduct] = useState(PRODUCT);
  useEffect(() => {
    const ctrl = new AbortController();
    fetch(`/app-version.json?t=${Date.now()}`, { cache: "no-store", signal: ctrl.signal })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error("bad status"))))
      .then((d: { version?: unknown }) => {
        const v = typeof d?.version === "string" ? d.version.trim() : "";
        if (/^[A-Za-z0-9._-]{1,32}$/.test(v) && !ctrl.signal.aborted) {
          setProduct(`HomeLab OS ${v}`);
        }
      })
      .catch(() => {});
    return () => ctrl.abort();
  }, []);
  return product;
}
