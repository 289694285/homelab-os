import { tr } from "../../i18n/index.ts";
import { useCallback, useEffect, useRef, useState } from "react";
import { CenteredModal, ModalHeader } from "../../components/v5/primitives/ModalPrimitives";
import {
  addApNode,
  discoverApCandidates,
  fetchApStatus,
  loginApAccount,
  logoutApAccount,
  removeApNode,
  type LiveApDiscoverCandidate,
  type LiveApDiscoverResult,
  type LiveApInfo,
  type LiveApItem,
  type LiveApStatus,
} from "../../engine/api/telemetryApi";

function apStatusLabel(item: LiveApItem | null | undefined, loading: boolean): { text: string; tone: string } {
  if (loading && !item) return { text: tr("检查中…"), tone: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
  if (item?.authenticated) return { text: tr("已登录"), tone: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
  if (item?.configured) return { text: tr("登录已失效"), tone: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  return { text: tr("未登录"), tone: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
}

function apInfoLines(info: LiveApInfo | undefined, baseUrl: string | undefined): { title: string; meta: string } {
  if (!info) {
    return { title: "", meta: "" };
  }
  const firmware = (info.firmware || "").split(";")[0]?.trim() || "";
  const title = [info.model || info.product || "", firmware].filter(Boolean).join(" · ");
  const ssids = (info.ssids || []).filter((s) => s.enabled).map((s) => s.name);
  const meta = [
    info.serial ? `SN ${info.serial}` : "",
    info.ip || baseUrl || "",
    ssids.length ? `SSID ${ssids.join(" / ")}` : "",
  ]
    .filter(Boolean)
    .join(" · ");
  return { title, meta };
}

function apEmptyHint(item: LiveApItem | undefined, loading: boolean): string {
  if (loading && !item) return "";
  if (!item || !item.hasBase) return tr("未配置锐捷 AP 地址");
  if (item.authenticated) return tr("正在读取 AP 信息…");
  if (item.source === "loggedOut") return tr("已退出登录，点击登录 AP 重新获取信息");
  if (item.configured) return tr("登录已失效，请重新登录 AP 以恢复射频与终端数据");
  return tr("登录 AP 账号后自动获取 AP 信息");
}

/**
 * AP sign-in list + modal. Ruijie APs come from site.json or from the console:
 *   - 手动添加 AP: enter an AP address on the LAN and verify it over HTTPS;
 *   - 扫描局域网 AP: probe DHCP leases + ARP neighbors for Ruijie eWeb APs.
 * Console-added APs are stored on the router (0600) and merged with site.json
 * APs; each AP keeps its own account and can be removed again.
 */
export function ApLoginPanel({
  refreshSignal,
  onLoggedIn,
  onStatusChange,
  onSelectAp,
}: {
  refreshSignal: number;
  onLoggedIn: () => void;
  /** Reports the latest AP list so the radio analysis section can offer an AP switcher. */
  onStatusChange?: (aps: LiveApItem[]) => void;
  /** Selects the AP in the radio analysis section (e.g. right after a successful login). */
  onSelectAp?: (apId: string) => void;
}) {
  const [status, setStatus] = useState<LiveApStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [modalOpen, setModalOpen] = useState(false);
  const [activeId, setActiveId] = useState("");
  const [username, setUsername] = useState("admin");
  const [password, setPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const usernameRef = useRef<HTMLInputElement>(null);
  const passwordRef = useRef<HTMLInputElement>(null);
  const autoOpenedRef = useRef(false);
  const mountedRef = useRef(true);

  const [addOpen, setAddOpen] = useState(false);
  const [addIP, setAddIP] = useState("");
  const [addName, setAddName] = useState("");
  const [addBusy, setAddBusy] = useState(false);
  const [addError, setAddError] = useState("");
  const addIPRef = useRef<HTMLInputElement>(null);

  const [scanning, setScanning] = useState(false);
  const [scanResult, setScanResult] = useState<LiveApDiscoverResult | null>(null);
  const [scanError, setScanError] = useState("");
  const [addingScanIP, setAddingScanIP] = useState("");
  const [removeBusyId, setRemoveBusyId] = useState("");
  const [listError, setListError] = useState("");

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const loadStatus = useCallback(async () => {
    const next = await fetchApStatus();
    if (!mountedRef.current) return;
    setLoading(false);
    if (!next) return;
    setStatus(next);
    const firstPending = next.aps.find(
      (ap) => ap.hasBase && !ap.configured && ap.source !== "loggedOut",
    );
    if (!autoOpenedRef.current && firstPending) {
      // First visit with APs that still need an account: open the first one.
      autoOpenedRef.current = true;
      setActiveId(firstPending.id);
      setUsername(firstPending.username || "admin");
      setPassword("");
      setError("");
      setNotice("");
      setModalOpen(true);
    }
    return next;
  }, []);

  useEffect(() => {
    void loadStatus();
  }, [loadStatus, refreshSignal]);

  useEffect(() => {
    onStatusChange?.(status?.aps ?? []);
  }, [status, onStatusChange]);

  useEffect(() => {
    if (!modalOpen) return;
    const id = window.setTimeout(() => passwordRef.current?.focus(), 60);
    return () => window.clearTimeout(id);
  }, [modalOpen]);

  useEffect(() => {
    if (!addOpen) return;
    const id = window.setTimeout(() => addIPRef.current?.focus(), 60);
    return () => window.clearTimeout(id);
  }, [addOpen]);

  const aps = status?.aps ?? [];
  const active = aps.find((ap) => ap.id === activeId) ?? null;
  const activeBadge = apStatusLabel(active, loading);
  const knownAPIPs = new Set(aps.map((ap) => ap.ip).filter((ip): ip is string => Boolean(ip)));
  const newCandidates = (scanResult?.candidates ?? []).filter(
    (c) => !c.configured && !knownAPIPs.has(c.ip),
  );

  const openModal = (item: LiveApItem) => {
    if (!item.hasBase) return;
    setActiveId(item.id);
    setUsername(item.username || "admin");
    setPassword("");
    setError("");
    setNotice("");
    setModalOpen(true);
  };

  const closeModal = () => {
    if (submitting || loggingOut) return;
    setModalOpen(false);
    setError("");
    setNotice("");
    setPassword("");
  };

  const openAfterAdd = async (apId: string | undefined, fallback?: LiveApItem) => {
    autoOpenedRef.current = true;
    const next = await loadStatus();
    if (!mountedRef.current) return;
    const item = next?.aps.find((ap) => ap.id === apId) ?? fallback;
    if (item && item.hasBase) {
      openModal(item);
    }
  };

  const openAddDialog = () => {
    setAddIP("");
    setAddName("");
    setAddError("");
    setAddOpen(true);
  };

  const closeAddDialog = () => {
    if (addBusy) return;
    setAddOpen(false);
    setAddError("");
  };

  const submitAdd = async (e: React.FormEvent) => {
    e.preventDefault();
    const ip = addIP.trim();
    if (!ip || addBusy) return;
    setAddBusy(true);
    setAddError("");
    const res = await addApNode({ ip, name: addName.trim() });
    if (!mountedRef.current) return;
    setAddBusy(false);
    if (!res.ok) {
      setAddError(res.error || tr("添加 AP 失败，请检查 AP 地址"));
      return;
    }
    setAddOpen(false);
    await openAfterAdd(res.data?.apId, res.data?.ap);
  };

  const scanAPs = async () => {
    if (scanning) return;
    setScanning(true);
    setScanError("");
    setListError("");
    setScanResult(null);
    const res = await discoverApCandidates();
    if (!mountedRef.current) return;
    setScanning(false);
    if (!res.ok || !res.data) {
      setScanError(res.error || tr("扫描 AP 失败，请稍后重试"));
      return;
    }
    setScanResult(res.data);
  };

  const addCandidate = async (c: LiveApDiscoverCandidate) => {
    if (addingScanIP) return;
    setAddingScanIP(c.ip);
    setScanError("");
    setListError("");
    const res = await addApNode({
      ip: c.ip,
      name: c.hostname || "",
      mac: c.mac || "",
      model: c.model || "",
    });
    if (!mountedRef.current) return;
    setAddingScanIP("");
    if (!res.ok) {
      setScanError(res.error || tr("添加 AP 失败，请检查 AP 地址"));
      return;
    }
    setScanResult((prev) =>
      prev
        ? {
            ...prev,
            candidates: prev.candidates.map((it) =>
              it.ip === c.ip ? { ...it, configured: true, apId: res.data?.apId } : it,
            ),
          }
        : prev,
    );
    await openAfterAdd(res.data?.apId, res.data?.ap);
  };

  const removeAP = async (item: LiveApItem) => {
    if (!item.added || removeBusyId) return;
    if (!window.confirm(tr("移除该 AP？保存的账号也会被清除。"))) return;
    setRemoveBusyId(item.id);
    setListError("");
    const res = await removeApNode(item.id);
    if (!mountedRef.current) return;
    setRemoveBusyId("");
    if (!res.ok) {
      setListError(res.error || tr("移除 AP 失败，请稍后重试"));
      return;
    }
    if (activeId === item.id) {
      setModalOpen(false);
      setActiveId("");
    }
    setScanResult((prev) =>
      prev
        ? {
            ...prev,
            candidates: prev.candidates.map((c) =>
              c.ip === item.ip ? { ...c, configured: false, apId: undefined } : c,
            ),
          }
        : prev,
    );
    await loadStatus();
  };

  const logout = async () => {
    const target = active;
    if (!target || submitting || loggingOut) return;
    const targetId = target.id;
    setLoggingOut(true);
    setError("");
    setNotice("");
    const res = await logoutApAccount(targetId);
    if (!mountedRef.current) return;
    setLoggingOut(false);
    if (!res.ok) {
      setError(res.error || tr("退出 AP 登录失败，请稍后重试"));
      return;
    }
    autoOpenedRef.current = true;
    setStatus((prev) => {
      if (!prev) return prev;
      return {
        ...prev,
        aps: prev.aps.map((ap) =>
          ap.id === targetId
            ? {
                ...ap,
                configured: false,
                authenticated: false,
                username: undefined,
                source: "loggedOut",
                info: undefined,
              }
            : ap,
        ),
      };
    });
    setUsername("admin");
    setPassword("");
    setNotice(tr("已退出登录，请输入新的 AP 账号密码"));
    window.setTimeout(() => usernameRef.current?.focus(), 0);
    // The backend dropped this AP's cached radios; refresh the analysis table.
    onLoggedIn();
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const target = active;
    const user = username.trim();
    if (!target || !target.hasBase || submitting || loggingOut || !user || !password) return;
    const targetId = target.id;
    setSubmitting(true);
    setError("");
    setNotice("");
    const res = await loginApAccount(targetId, user, password);
    if (!mountedRef.current) return;
    setSubmitting(false);
    if (!res.ok) {
      setError(res.error || tr("AP 登录失败，请检查账号密码"));
      return;
    }
    autoOpenedRef.current = true;
    setStatus((prev) => {
      if (!prev) return prev;
      return {
        ...prev,
        aps: prev.aps.map((ap) => {
          if (ap.id !== targetId) return ap;
          if (res.data?.ap) return { ...ap, ...res.data.ap };
          return {
            ...ap,
            configured: true,
            authenticated: true,
            username: res.data?.username || user,
            source: res.data?.source || "stored",
            info: res.data?.info ?? ap.info,
          };
        }),
      };
    });
    setPassword("");
    setNotice("");
    setModalOpen(false);
    onSelectAp?.(targetId);
    onLoggedIn();
  };

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {aps.length > 0 ? tr("已配置 {0} 台 AP", aps.length) : ""}
        </span>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            className="u5-btn u5-btn-secondary"
            onClick={openAddDialog}
            disabled={scanning}
          >
            {tr("手动添加 AP")}
          </button>
          <button
            type="button"
            className="u5-btn u5-btn-secondary"
            onClick={() => void scanAPs()}
            disabled={scanning || Boolean(addingScanIP)}
          >
            {scanning ? tr("扫描中…") : tr("扫描局域网 AP")}
          </button>
        </div>
      </div>
      {listError && (
        <p role="alert" className="break-all text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]">
          {listError}
        </p>
      )}
      {scanError && (
        <p role="alert" className="break-all text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]">
          {scanError}
        </p>
      )}
      {scanResult && (
        <section className="u5-m-card flex flex-col gap-2 p-4 lg:!rounded-none lg:!border-0 lg:!border-b lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:!px-0 lg:!pb-4 lg:!shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0">
              <div className="u5-sec-title">{tr("局域网扫描结果")}</div>
              <div className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("扫描了 {0} 个局域网地址，发现 {1} 台锐捷 AP", scanResult.scanned, scanResult.candidates.length)}
              </div>
            </div>
          </div>
          {newCandidates.length === 0 ? (
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {scanResult.candidates.length > 0
                ? tr("发现的 {0} 台锐捷 AP 均已添加。", scanResult.candidates.length)
                : tr("未发现新的锐捷 AP，请确认 AP 与路由器在同一局域网。")}
            </p>
          ) : (
            <div className="flex flex-col gap-2">
              {newCandidates.map((c) => (
                <div
                  key={c.ip}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3 py-2"
                >
                  <div className="min-w-0 flex-1">
                    <div className="u5-mono truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)]">
                      {c.ip}
                      {c.hostname ? ` · ${c.hostname}` : ""}
                    </div>
                    <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {[c.model || c.title, c.mac, c.source].filter(Boolean).join(" · ")}
                    </div>
                  </div>
                  <button
                    type="button"
                    className="u5-btn u5-btn-primary"
                    onClick={() => void addCandidate(c)}
                    disabled={Boolean(addingScanIP)}
                  >
                    {addingScanIP === c.ip ? tr("添加中…") : tr("添加并登录")}
                  </button>
                </div>
              ))}
            </div>
          )}
        </section>
      )}
      <div className="flex flex-col gap-3">
        {aps.length === 0 ? (
          <section className="u5-m-card flex flex-wrap items-center justify-between gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!border-b lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-4 lg:!shadow-none">
            <div className="flex min-w-0 flex-1 items-center gap-3">
              <span className="u5-mono flex h-9 w-9 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-blue-soft)] text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-blue)]">
                AP
              </span>
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="u5-sec-title">{tr("锐捷 AP")}</span>
                  <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                    {loading ? tr("检查中…") : tr("未登录")}
                  </span>
                </div>
                {!loading && (
                  <div className="mt-0.5 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                    {tr("未配置锐捷 AP 地址，可手动添加或扫描局域网自动发现")}
                  </div>
                )}
              </div>
            </div>
          </section>
        ) : (
          aps.map((ap) => {
            const itemBadge = apStatusLabel(ap, loading);
            const lines = apInfoLines(ap.info, ap.baseUrl);
            const hasInfoLine = Boolean(lines.title || lines.meta);
            return (
              <section
                key={ap.id}
                className="u5-m-card flex flex-wrap items-center justify-between gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!border-b lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-4 lg:!shadow-none"
              >
                <div className="flex min-w-0 flex-1 items-center gap-3">
                  <span className="u5-mono flex h-9 w-9 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-blue-soft)] text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-blue)]">
                    AP
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="u5-sec-title">
                        {ap.name || ap.info?.model || tr("锐捷 AP")}
                      </span>
                      <span className={`u5-badge ${itemBadge.tone}`}>{itemBadge.text}</span>
                      {ap.added ? (
                        <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                          {tr("手动添加")}
                        </span>
                      ) : null}
                      {ap.authenticated && ap.info?.clientCount ? (
                        <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                          {tr("{0} 台终端", ap.info.clientCount)}
                        </span>
                      ) : null}
                    </div>
                    {hasInfoLine ? (
                      <>
                        {lines.title && (
                          <div
                            className="mt-0.5 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]"
                            title={lines.title}
                          >
                            {lines.title}
                          </div>
                        )}
                        {lines.meta && (
                          <div
                            className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]"
                            title={lines.meta}
                          >
                            {lines.meta}
                          </div>
                        )}
                      </>
                    ) : (
                      <div className="mt-0.5 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                        {apEmptyHint(ap, loading)}
                        {ap.baseUrl ? ` · ${ap.baseUrl}` : ""}
                      </div>
                    )}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  {ap.added ? (
                    <button
                      type="button"
                      onClick={() => void removeAP(ap)}
                      disabled={removeBusyId === ap.id}
                      className="u5-btn u5-btn-secondary"
                    >
                      {removeBusyId === ap.id ? tr("移除中…") : tr("移除")}
                    </button>
                  ) : null}
                  <button
                    type="button"
                    onClick={() => openModal(ap)}
                    disabled={!ap.hasBase}
                    className={`u5-btn ${ap.authenticated ? "u5-btn-secondary" : "u5-btn-primary"}`}
                  >
                    {ap.authenticated ? tr("重新登录") : tr("登录 AP")}
                  </button>
                </div>
              </section>
            );
          })
        )}
      </div>

      <CenteredModal
        open={addOpen}
        onClose={closeAddDialog}
        maxWidth={430}
        dismissible={!addBusy}
        ariaLabelledBy="ap-add-title"
      >
        <ModalHeader
          title={<span id="ap-add-title">{tr("手动添加 AP 地址")}</span>}
          subtitle={tr("仅支持局域网内的锐捷 AP")}
          onClose={closeAddDialog}
        />
        <form onSubmit={submitAdd} className="flex flex-col gap-3 px-5 pb-5">
          <label className="flex flex-col gap-1">
            <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{tr("AP 地址")}</span>
            <input
              ref={addIPRef}
              className="u5-input"
              value={addIP}
              onChange={(e) => {
                setAddIP(e.target.value);
                if (addError) setAddError("");
              }}
              disabled={addBusy}
              autoComplete="off"
              autoCapitalize="off"
              spellCheck={false}
              maxLength={255}
              placeholder="192.168.100.142"
              aria-label={tr("AP 地址")}
            />
          </label>
          <p className="text-[length:var(--u5-fs-xs)] leading-relaxed text-[var(--u5-ink-3)]">
            {tr("输入 AP 的管理地址（IP），添加后输入 AP 账号密码即可自动获取 AP 信息。")}
          </p>
          <label className="flex flex-col gap-1">
            <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
              {tr("AP 名称（可选）")}
            </span>
            <input
              className="u5-input"
              value={addName}
              onChange={(e) => {
                setAddName(e.target.value);
                if (addError) setAddError("");
              }}
              disabled={addBusy}
              autoComplete="off"
              maxLength={64}
              placeholder={tr("例如 客厅 AP")}
              aria-label={tr("AP 名称（可选）")}
            />
          </label>
          {addError && (
            <p role="alert" className="break-all text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]">
              {addError}
            </p>
          )}
          <div className="mt-1 flex justify-end gap-2">
            <button
              type="button"
              className="u5-btn u5-btn-secondary"
              onClick={closeAddDialog}
              disabled={addBusy}
            >
              {tr("取消")}
            </button>
            <button
              type="submit"
              className="u5-btn u5-btn-primary"
              disabled={addBusy || !addIP.trim()}
            >
              {addBusy ? tr("添加中…") : tr("添加 AP")}
            </button>
          </div>
        </form>
      </CenteredModal>

      <CenteredModal
        open={modalOpen}
        onClose={closeModal}
        maxWidth={430}
        dismissible={!submitting && !loggingOut}
        ariaLabelledBy="ap-login-title"
      >
        <ModalHeader
          title={<span id="ap-login-title">{tr("登录 AP 账号")}</span>}
          subtitle={[active?.name, active?.baseUrl].filter(Boolean).join(" · ") || undefined}
          onClose={closeModal}
        />
        <form onSubmit={submit} className="flex flex-col gap-3 px-5 pb-5">
          <p className="text-[length:var(--u5-fs-sm)] leading-relaxed text-[var(--u5-ink-2)]">
            {tr("登录后自动获取 AP 的型号、固件、SSID、射频与终端信息。")}
          </p>
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3 py-2">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("登录状态")}</span>
              <span className={`u5-badge ${activeBadge.tone}`}>{activeBadge.text}</span>
              {active?.authenticated && active.username ? (
                <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  {tr("当前账号 {0}", active.username)}
                </span>
              ) : null}
            </div>
            {active?.authenticated ? (
              <button
                type="button"
                className="u5-btn u5-btn-secondary"
                onClick={() => void logout()}
                disabled={submitting || loggingOut}
              >
                {loggingOut ? tr("退出中…") : tr("退出登录")}
              </button>
            ) : null}
          </div>
          <label className="flex flex-col gap-1">
            <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{tr("AP 账号")}</span>
            <input
              ref={usernameRef}
              className="u5-input"
              value={username}
              onChange={(e) => {
                setUsername(e.target.value);
                if (error) setError("");
                if (notice) setNotice("");
              }}
              disabled={submitting || loggingOut}
              autoComplete="username"
              autoCapitalize="off"
              spellCheck={false}
              maxLength={64}
              placeholder="admin"
              aria-label={tr("AP 账号")}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{tr("AP 密码")}</span>
            <input
              ref={passwordRef}
              type="password"
              className="u5-input"
              value={password}
              onChange={(e) => {
                setPassword(e.target.value);
                if (error) setError("");
                if (notice) setNotice("");
              }}
              disabled={submitting || loggingOut}
              autoComplete="current-password"
              maxLength={256}
              placeholder={tr("输入 AP 管理密码")}
              aria-label={tr("AP 密码")}
            />
          </label>
          <p className="text-[length:var(--u5-fs-xs)] leading-relaxed text-[var(--u5-ink-3)]">
            {tr("账号密码仅保存在本机路由器，用于自动获取 AP 信息。")}
          </p>
          {notice && !error && (
            <p role="status" className="break-all text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
              {notice}
            </p>
          )}
          {error && (
            <p role="alert" className="break-all text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]">
              {error}
            </p>
          )}
          <div className="mt-1 flex justify-end gap-2">
            <button
              type="button"
              className="u5-btn u5-btn-secondary"
              onClick={closeModal}
              disabled={submitting || loggingOut}
            >
              {tr("取消")}
            </button>
            <button
              type="submit"
              className="u5-btn u5-btn-primary"
              disabled={
                submitting ||
                loggingOut ||
                !active?.hasBase ||
                !username.trim() ||
                !password
              }
            >
              {submitting ? tr("登录中…") : tr("登录")}
            </button>
          </div>
        </form>
      </CenteredModal>
    </>
  );
}

/** Re-exported so callers do not need to import the API module directly. */
export type { LiveApInfo, LiveApItem, LiveApStatus };
