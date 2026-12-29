// Carrier SVG brand badges

export type IspCarrierId = "telecom" | "unicom" | "mobile" | "other";

export function IspCarrierLogo({
  carrierId = "other",
  size = 18,
}: {
  carrierId?: IspCarrierId | string;
  size?: number;
}) {
  if (carrierId === "telecom") {
    return (
      <img
        alt=""
        width={size}
        height={size}
        src="/china-telecom.svg"
        className="shrink-0"
      />
    );
  }

  if (carrierId === "unicom") {
    return (
      <img
        alt=""
        width={size}
        height={size}
        src="/china-unicom.svg"
        className="shrink-0"
      />
    );
  }

  if (carrierId === "mobile") {
    return (
      <img
        alt=""
        width={size}
        height={size}
        src="/china-mobile.svg"
        className="shrink-0"
      />
    );
  }

  // Generic clean ISP globe icon for any other / unknown carrier
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      aria-hidden="true"
      className="shrink-0"
    >
      <rect x="1" y="1" width="22" height="22" rx="6" fill="currentColor" fillOpacity="0.08" />
      <circle cx="12" cy="12" r="6.5" stroke="currentColor" strokeOpacity="0.7" strokeWidth="1.6" />
      <ellipse cx="12" cy="12" rx="3" ry="6.5" stroke="currentColor" strokeOpacity="0.7" strokeWidth="1.4" />
      <path d="M5.8 12H18.2" stroke="currentColor" strokeOpacity="0.7" strokeWidth="1.4" />
    </svg>
  );
}

export function formatCarrierLabel(carrierId?: string, ispDisplay?: string): string {
  if (ispDisplay && ispDisplay.trim()) return ispDisplay.trim();
  if (carrierId === "telecom") return "China Telecom";
  if (carrierId === "unicom") return "China Unicom";
  if (carrierId === "mobile") return "China Mobile";
  return "WAN Internet";
}
