import { httpRaw, isRecord } from "../../lib/http.ts";

export interface ProxyCoreCandidate {
  core: string;
  label: string;
  online: boolean;
  version?: string;
  selected: boolean;
  active: boolean;
  configured: boolean;
}

export interface ProxyCorePayload {
  selection: string;
  active: {
    core: string;
    label: string;
    baseUrl: string;
    version?: string;
    online: boolean;
  };
  candidates: ProxyCoreCandidate[];
}

function parseProxyCorePayload(value: unknown): ProxyCorePayload | null {
  if (!isRecord(value) || !isRecord(value.active)) return null;
  const a = value.active;
  const candidates: ProxyCoreCandidate[] = Array.isArray(value.candidates)
    ? value.candidates
        .filter(isRecord)
        .map((c) => ({
          core: typeof c.core === "string" ? c.core : "",
          label: typeof c.label === "string" ? c.label : "",
          online: c.online === true,
          version: typeof c.version === "string" ? c.version : undefined,
          selected: c.selected === true,
          active: c.active === true,
          configured: c.configured === true,
        }))
        .filter((c) => c.core !== "")
    : [];
  return {
    selection: typeof value.selection === "string" ? value.selection : "auto",
    active: {
      core: typeof a.core === "string" ? a.core : "",
      label: typeof a.label === "string" ? a.label : "",
      baseUrl: typeof a.baseUrl === "string" ? a.baseUrl : "",
      version: typeof a.version === "string" ? a.version : undefined,
      online: a.online === true,
    },
    candidates,
  };
}

export async function fetchProxyCore(signal?: AbortSignal): Promise<ProxyCorePayload | null> {
  try {
    const res = await httpRaw("/api/v1/proxy/core", { signal });
    if (!res.ok) return null;
    return parseProxyCorePayload(await res.json());
  } catch {
    return null;
  }
}

export async function sendProxyCore(core: string, signal?: AbortSignal): Promise<ProxyCorePayload | null> {
  try {
    const res = await httpRaw("/api/v1/proxy/core", { method: "POST", body: { core }, signal });
    if (!res.ok) return null;
    return parseProxyCorePayload(await res.json());
  } catch {
    return null;
  }
}
