import { tr, trServer } from "../../i18n/index.ts";
import React, { useEffect, useRef, useState } from "react";
import { HomeLabBrandH } from "./UniFiPrimitives";
import { expectObject, httpRaw } from "../../lib/http";

interface AuthGateProps {
  onUnlocked: () => void;
  mode?: "login" | "setup";
}

/**
 * Minimalist LAN access gate:
 * - login: brand logo + single large-radius pill password input (press Enter/Go to unlock).
 * - setup: first-run screen to create the admin password when auth.json is missing.
 */
export function AuthGate({ onUnlocked, mode = "login" }: AuthGateProps) {
  const isSetup = mode === "setup";
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const [shakeSeq, setShakeSeq] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const id = window.setTimeout(() => {
      inputRef.current?.focus();
    }, 60);
    return () => window.clearTimeout(id);
  }, [mode]);

  const fail = (message: string) => {
    setError(message);
    setShakeSeq((n) => n + 1);
    window.requestAnimationFrame(() => inputRef.current?.focus());
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (submitting) return;
    if (isSetup) {
      if (!password) {
        fail(tr("请输入管理密码"));
        return;
      }
      if (password.trim().length < 8) {
        fail(tr("密码长度至少 8 位"));
        return;
      }
      if (password !== confirm) {
        fail(tr("两次输入的密码不一致"));
        return;
      }
    } else if (!password) {
      return;
    }
    setSubmitting(true);
    setError("");
    try {
      const res = await httpRaw(isSetup ? "/api/v1/auth/setup" : "/api/v1/auth/login", {
        method: "POST",
        credentials: "same-origin",
        body: { password },
        ignoreUnauthorized: true,
      });
      let data: { ok?: boolean; authenticated?: boolean; error?: string } = {};
      try {
        data = expectObject<{ ok?: boolean; authenticated?: boolean; error?: string }>(
          await res.json(),
          tr(isSetup ? "设置密码响应" : "登录响应"),
        );
      } catch (err) {
        console.warn("[AuthGate]", err);
      }
      if (res.ok && data.ok && (data.authenticated || isSetup)) {
        onUnlocked();
        return;
      }
      if (res.ok && data.ok && isSetup) {
        // Password was saved but the session cookie was not issued; reload so
        // the gate switches to the normal login form.
        window.location.reload();
        return;
      }
      fail(
        trServer(data.error) ||
          tr(isSetup ? "设置管理密码失败，请稍后重试" : "密码错误"),
      );
      setPassword("");
      setConfirm("");
      window.requestAnimationFrame(() => inputRef.current?.focus());
    } catch (err) {
      console.warn("[AuthGate]", err);
      fail(tr("无法连接路由器"));
    } finally {
      setSubmitting(false);
    }
  };

  const fieldClass = (bad: boolean) =>
    `h-12 w-full rounded-full border bg-[var(--u5-surface)] text-center text-[length:var(--u5-fs-lg)] text-[var(--u5-ink)] shadow-[0_2px_10px_rgba(15,23,42,0.04)] !outline-none focus:!outline-none focus-visible:!outline-none transition-all placeholder:text-[length:var(--u5-fs-md)] placeholder:tracking-normal placeholder:text-[var(--u5-ink-3)] ${
      bad
        ? "border-[var(--u5-bad)]/80 focus:border-[var(--u5-bad)] focus:ring-4 focus:ring-[var(--u5-bad)]/12"
        : "border-[var(--u5-border)] focus:border-[var(--u5-blue)] focus:ring-4 focus:ring-[var(--u5-blue)]/12"
    } ${submitting ? "opacity-70" : ""}`;

  return (
    <div className="fixed inset-0 flex flex-col items-center justify-center bg-[var(--u5-canvas)] px-6 text-[var(--u5-ink)] select-none">
      <style>{`
        @keyframes hlAuthShake {
          0%, 100% { transform: translateX(0); }
          20% { transform: translateX(-6px); }
          40% { transform: translateX(6px); }
          60% { transform: translateX(-4px); }
          80% { transform: translateX(4px); }
        }
      `}</style>
      <div
        className={`-mt-10 flex w-full flex-col items-center ${
          isSetup ? "max-w-[320px]" : "max-w-[272px]"
        }`}
      >
        <div className="mb-8 opacity-95">
          <HomeLabBrandH size={48} />
        </div>
        {isSetup && (
          <div className="mb-5 text-center">
            <div className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {tr("设置管理密码")}
            </div>
            <div className="mt-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("首次使用，请为 HomeLab OS 设置管理密码")}
            </div>
          </div>
        )}
        <form
          onSubmit={handleSubmit}
          key={shakeSeq}
          style={shakeSeq > 0 ? { animation: "hlAuthShake 320ms cubic-bezier(0.36, 0.07, 0.19, 0.97)" } : undefined}
          className="relative flex w-full flex-col gap-3"
        >
          {isSetup ? (
            <>
              <input
                ref={inputRef}
                type="password"
                value={password}
                disabled={submitting}
                onChange={(e) => {
                  setPassword(e.target.value);
                  if (error) setError("");
                }}
                placeholder={tr("管理密码（至少 8 位）")}
                aria-label={tr("管理密码")}
                autoComplete="new-password"
                enterKeyHint="next"
                className={`${fieldClass(Boolean(error))} px-5 tracking-[0.08em]`}
              />
              <input
                type="password"
                value={confirm}
                disabled={submitting}
                onChange={(e) => {
                  setConfirm(e.target.value);
                  if (error) setError("");
                }}
                placeholder={tr("再次输入密码确认")}
                aria-label={tr("确认管理密码")}
                autoComplete="new-password"
                enterKeyHint="go"
                className={`${fieldClass(Boolean(error))} px-5 tracking-[0.08em]`}
              />
              <button
                type="submit"
                disabled={submitting || !password || !confirm}
                className="u5-btn u5-btn-primary h-11 w-full justify-center rounded-full text-[length:var(--u5-fs-md)] disabled:opacity-30"
              >
                {submitting ? (
                  <span
                    aria-hidden="true"
                    className="h-4 w-4 animate-spin rounded-full border-2 border-white/30 border-t-white"
                  />
                ) : null}
                <span>{submitting ? tr("正在设置…") : tr("设置并进入")}</span>
              </button>
              <div className="text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("至少 8 位，之后用它登录控制台")}
              </div>
            </>
          ) : (
            <div className="relative w-full">
              <input
                ref={inputRef}
                type="password"
                value={password}
                disabled={submitting}
                onChange={(e) => {
                  setPassword(e.target.value);
                  if (error) setError("");
                }}
                placeholder={tr("输入访问密码")}
                aria-label={tr("访问密码")}
                autoComplete="current-password"
                enterKeyHint="go"
                className={`${fieldClass(Boolean(error))} pl-5 pr-12 tracking-[0.14em]`}
              />
              <button
                type="submit"
                disabled={submitting || !password}
                aria-label={tr("解锁")}
                className="absolute right-1.5 top-1/2 flex h-9 w-9 -translate-y-1/2 items-center justify-center rounded-full bg-[var(--u5-blue)] text-white transition-opacity disabled:opacity-25"
              >
                {submitting ? (
                  <span
                    aria-hidden="true"
                    className="h-4 w-4 animate-spin rounded-full border-2 border-white/30 border-t-white"
                  />
                ) : (
                  <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                    <path d="M3 8h10M9 4l4 4-4 4" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
                  </svg>
                )}
              </button>
            </div>
          )}
        </form>
        <div className="mt-3 min-h-5 text-center text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]" role="alert">
          {error || (
            !isSetup && (
              <span className="font-normal text-[var(--u5-ink-3)]">{tr("输入密码后按回车或点击箭头")}</span>
            )
          )}
        </div>
      </div>
    </div>
  );
}
