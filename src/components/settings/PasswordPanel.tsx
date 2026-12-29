import { tr, trServer } from "../../i18n/index.ts";
import React, { useEffect, useState } from "react";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { httpRaw } from "../../lib/http";
import { IconCheck as Check, IconKey as KeyRound } from "../v5/KubaiIcons";

interface AuthStatusInfo {
  authenticated: boolean;
  authEnabled: boolean;
  method?: string;
  label?: string;
}

const METHOD_LABEL: Record<string, string> = {
  cookie: "管理密码登录",
  whitelist: "白名单设备免密",
  whitelist_tailscale: "白名单设备免密",
  token: "接口令牌",
  disabled: "未启用鉴权",
  none: "未登录",
};

async function readJson(res: Response): Promise<Record<string, unknown>> {
  try {
    const raw: unknown = await res.json();
    if (raw && typeof raw === "object" && !Array.isArray(raw)) {
      return raw as Record<string, unknown>;
    }
  } catch (err) {
    void err;
  }
  return {};
}

/**
 * Settings section for the console admin password:
 * shows whether password auth is active and lets the signed-in admin rotate it.
 */
export function PasswordPanel() {
  const [info, setInfo] = useState<AuthStatusInfo | null>(null);
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const [changed, setChanged] = useState(false);
  useDeferPageUpdate(submitting || changed);

  useEffect(() => {
    const ctrl = new AbortController();
    (async () => {
      try {
        const res = await httpRaw("/api/v1/auth/status", {
          cache: "no-store",
          credentials: "same-origin",
          ignoreUnauthorized: true,
          signal: ctrl.signal,
        });
        const data = await readJson(res);
        if (ctrl.signal.aborted) return;
        if (res.ok && data.ok === true) {
          setInfo({
            authenticated: data.authenticated === true,
            authEnabled: data.authEnabled === true,
            method: typeof data.method === "string" ? data.method : undefined,
            label: typeof data.label === "string" ? data.label : undefined,
          });
        }
      } catch (err) {
        if (!(err instanceof DOMException && err.name === "AbortError")) {
          console.warn("[PasswordPanel] status failed:", err);
        }
      }
    })();
    return () => ctrl.abort();
  }, []);

  useEffect(() => {
    if (!changed) return;
    const timer = window.setTimeout(() => window.location.reload(), 1800);
    return () => window.clearTimeout(timer);
  }, [changed]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (submitting) return;
    setError("");
    if (!currentPassword) {
      setError(tr("请输入当前管理密码"));
      return;
    }
    if (newPassword.trim().length === 0) {
      setError(tr("请输入新管理密码"));
      return;
    }
    if (newPassword.length < 8) {
      setError(tr("新密码长度至少 8 位"));
      return;
    }
    if (newPassword === currentPassword) {
      setError(tr("新密码不能与当前密码相同"));
      return;
    }
    if (newPassword !== confirmPassword) {
      setError(tr("两次输入的新密码不一致"));
      return;
    }
    setSubmitting(true);
    try {
      const res = await httpRaw("/api/v1/auth/password", {
        method: "POST",
        credentials: "same-origin",
        body: { currentPassword, newPassword },
        timeoutMs: 20_000,
      });
      const data = await readJson(res);
      if (res.ok && data.ok === true) {
        setCurrentPassword("");
        setNewPassword("");
        setConfirmPassword("");
        setChanged(true);
        return;
      }
      const serverMsg = typeof data.error === "string" ? data.error : "";
      setError(trServer(serverMsg) || tr("修改密码失败，请稍后重试"));
      setCurrentPassword("");
    } catch (err) {
      console.warn("[PasswordPanel] change failed:", err);
      setError(tr("无法连接路由器，请稍后重试"));
    } finally {
      setSubmitting(false);
    }
  };

  const enabled = info ? info.authEnabled : true;
  const methodKey = info?.method ? METHOD_LABEL[info.method] : undefined;
  const methodText = info ? (methodKey ? tr(methodKey) : tr("未知方式")) : "—";

  return (
    <div className="flex w-full max-w-[720px] flex-col gap-4 lg:gap-6">
      <section className="u5-m-card flex flex-col gap-4 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="u5-sec-title">{tr("管理密码")}</span>
          <span
            className={`u5-badge ${
              enabled
                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
            }`}
          >
            {enabled ? tr("已启用") : tr("未启用")}
          </span>
        </div>
        <div className="grid grid-cols-1 gap-x-8 gap-y-2.5 py-1 text-[length:var(--u5-fs-sm)] sm:grid-cols-2">
          <div className="flex justify-between gap-3">
            <span className="text-[var(--u5-ink-3)]">{tr("当前登录方式")}</span>
            <span className="font-medium text-[var(--u5-ink)]">{methodText}</span>
          </div>
          {info?.label && (
            <div className="flex justify-between gap-3">
              <span className="text-[var(--u5-ink-3)]">{tr("当前身份")}</span>
              <span className="truncate font-medium text-[var(--u5-ink)]">{info.label}</span>
            </div>
          )}
        </div>
        <p className="text-[length:var(--u5-fs-sm)] leading-relaxed text-[var(--u5-ink-3)]">
          {tr("管理密码用于登录 HomeLab OS 控制台，建议使用 8 位以上且不易猜测的密码。")}
        </p>
      </section>

      <section className="u5-m-card flex flex-col gap-4 p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
        <div className="flex items-center gap-2">
          <KeyRound size={15} className="text-[var(--u5-ink-3)]" />
          <span className="u5-sec-title">{tr("修改管理密码")}</span>
        </div>

        {changed ? (
          <div className="flex flex-col gap-3 rounded-[var(--u5-r-panel)] bg-[var(--u5-ok-soft)] p-4">
            <div className="flex items-center gap-2 text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ok)]">
              <Check size={16} />
              <span>{tr("管理密码已修改")}</span>
            </div>
            <p className="text-[length:var(--u5-fs-sm)] leading-relaxed text-[var(--u5-ink-2)]">
              {tr("所有管理会话已失效，请使用新密码重新登录。")}
            </p>
            <button
              type="button"
              onClick={() => window.location.reload()}
              className="u5-btn u5-btn-primary self-start"
            >
              {tr("前往登录")}
            </button>
          </div>
        ) : (
          <form onSubmit={(e) => void handleSubmit(e)} className="flex max-w-[420px] flex-col gap-3">
            <label className="flex flex-col gap-1">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("当前管理密码")}</span>
              <input
                type="password"
                className="u5-input w-full"
                value={currentPassword}
                autoComplete="current-password"
                placeholder={tr("输入当前管理密码")}
                onChange={(e) => {
                  setCurrentPassword(e.target.value);
                  if (error) setError("");
                }}
                disabled={submitting}
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("新管理密码")}</span>
              <input
                type="password"
                className="u5-input w-full"
                value={newPassword}
                autoComplete="new-password"
                placeholder={tr("至少 8 位")}
                onChange={(e) => {
                  setNewPassword(e.target.value);
                  if (error) setError("");
                }}
                disabled={submitting}
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("确认新管理密码")}</span>
              <input
                type="password"
                className="u5-input w-full"
                value={confirmPassword}
                autoComplete="new-password"
                placeholder={tr("再次输入新密码")}
                onChange={(e) => {
                  setConfirmPassword(e.target.value);
                  if (error) setError("");
                }}
                disabled={submitting}
              />
            </label>
            {error && (
              <div role="alert" className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]">
                {error}
              </div>
            )}
            <div className="flex flex-wrap items-center gap-3 pt-1">
              <button
                type="submit"
                disabled={submitting || !currentPassword || !newPassword || !confirmPassword}
                className="u5-btn u5-btn-primary"
              >
                {submitting ? tr("正在修改…") : tr("确认修改")}
              </button>
              <span className="text-[length:var(--u5-fs-xs)] leading-relaxed text-[var(--u5-ink-3)]">
                {tr("修改后所有已登录会话将失效，需要使用新密码重新登录。")}
              </span>
            </div>
          </form>
        )}
      </section>
    </div>
  );
}
