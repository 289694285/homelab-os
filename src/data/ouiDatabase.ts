import type { VendorId } from "../types/network";
import { lookupOuiVendor, vendorCountry } from "./ouiRegistry";

export interface OuiVendorInfo {
  vendorId: VendorId;
  vendorName: string;
  shortName: string;
  country: string;
  accent: string;
}

const ACCENTS: Partial<Record<VendorId, string>> = {
  apple: "#94A3B8",
  xiaomi: "#FF6900",
  aqara: "#10B981",
  yeelight: "#F59E0B",
  huawei: "#E11D48",
  honor: "#2563EB",
  vivo: "#2563EB",
  oppo: "#16A34A",
  samsung: "#1428A0",
  sony: "#38BDF8",
  nintendo: "#E60012",
  microsoft: "#00A4EF",
  google: "#4285F4",
  amazon: "#FF9900",
  intel: "#006FFF",
  amd: "#ED1C24",
  nvidia: "#76B900",
  realtek: "#00A4EF",
  ruijie: "#0091D5",
  tplink: "#4BAF4F",
  ubiquiti: "#0559C9",
  netgear: "#008CC1",
  cisco: "#1BA0D7",
  espressif: "#E7352C",
  tuya: "#F97316",
  xgimi: "#0EA5E9",
  synology: "#B5B5B5",
  dell: "#007DB8",
  hp: "#0096D6",
  lenovo: "#E2231A",
  asus: "#00539B",
};

const SHORT_NAMES: Partial<Record<VendorId, string>> = {
  apple: "Apple",
  xiaomi: "Xiaomi",
  aqara: "Aqara",
  yeelight: "Yeelight",
  huawei: "Huawei",
  honor: "HONOR",
  vivo: "vivo",
  oppo: "OPPO",
  samsung: "Samsung",
  sony: "Sony",
  nintendo: "Nintendo",
  microsoft: "Microsoft",
  google: "Google",
  amazon: "Amazon",
  intel: "Intel",
  amd: "AMD",
  nvidia: "NVIDIA",
  realtek: "Realtek",
  broadcom: "Broadcom",
  qualcomm: "Qualcomm",
  mediatek: "MediaTek",
  ruijie: "Ruijie",
  tplink: "TP-Link",
  ubiquiti: "Ubiquiti",
  netgear: "NETGEAR",
  cisco: "Cisco",
  h3c: "H3C",
  mikrotik: "MikroTik",
  espressif: "Espressif",
  tuya: "Tuya",
  xgimi: "XGIMI",
  asus: "ASUS",
  dell: "Dell",
  hp: "HP",
  lenovo: "Lenovo",
  acer: "Acer",
  msi: "MSI",
  gigabyte: "GIGABYTE",
  midea: "Midea",
  toshiba: "Toshiba",
  synology: "Synology",
  qnap: "QNAP",
  hikvision: "Hikvision",
  dahua: "Dahua",
  raspberry: "Raspberry Pi",
  dji: "DJI",
  anker: "Anker",
  sonos: "Sonos",
};

// Corporate suffixes stripped when deriving a readable short vendor name.
const LEGAL_SUFFIX = /\b(co\.?,?\s*ltd\.?|ltd\.?|inc\.?|corp\.?|corporation|company|limited|gmbh|s\.?a\.?|b\.?v\.?|pty\.?|llc|technologies?|technology|electronics?|electric|communication|communications|software|networks?|systems?|group|holding|international|\(.*?\))\b/gi;

function deriveShortName(vendorName: string, vendorId: VendorId): string {
  const known = SHORT_NAMES[vendorId];
  if (known) return known;
  const cleaned = vendorName
    .replace(/["']/g, " ")
    .replace(LEGAL_SUFFIX, " ")
    .replace(/[^A-Za-z0-9\u4e00-\u9fa5&.-]+/g, " ")
    .trim();
  if (!cleaned) return vendorName.slice(0, 16);
  const words = cleaned.split(/\s+/).filter(Boolean);
  return words.slice(0, 2).join(" ").slice(0, 18);
}

export function resolveMacVendor(mac: string): OuiVendorInfo {
  const prefix = mac.toUpperCase().replace(/-/g, ":").slice(0, 8);
  const found = /^[0-9A-F]{2}:[0-9A-F]{2}:[0-9A-F]{2}$/.test(prefix) ? lookupOuiVendor(prefix.replace(/:/g, "")) : null;
  if (found) {
    return {
      vendorId: found.vendorId,
      vendorName: found.vendorName,
      shortName: deriveShortName(found.vendorName, found.vendorId),
      country: vendorCountry(found.vendorId) ?? "--",
      accent: ACCENTS[found.vendorId] ?? "#64748B",
    };
  }
  return {
    vendorId: "unknown",
    vendorName: "IEEE 802.3 / 802.11 Device",
    shortName: "Generic",
    country: "--",
    accent: "#64748B",
  };
}
