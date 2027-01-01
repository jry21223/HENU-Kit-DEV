"use client";

/**
 * Existing recovery shell wired to Platform Core password recovery.
 */

import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { HenuEmailField } from "@/components/account/henu-email-field";
import { useReveal } from "@/components/account/use-reveal";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  AccountCenterError,
  bootstrapPasswordRecovery,
  portalOAuthStartUrl,
  recoverPassword,
  requestRecoveryCode,
} from "@/lib/auth/account-center";
import {
  isValidHenuLocalPart,
  toHenuEmail,
} from "@/lib/auth/henu-email";
import { cn } from "@/lib/cn";

const STEPS = ["验证邮箱", "重置密码", "完成"] as const;

export default function RecoverPage() {
  useReveal();
  const [step, setStep] = useState(0);
  const [localPart, setLocalPart] = useState("");
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [passwordConfirm, setPasswordConfirm] = useState("");
  const [csrf, setCsrf] = useState("");
  const csrfBootstrap = useRef<Promise<string> | null>(null);
  const sendingCode = useRef(false);
  const [returnTo] = useState(() => portalOAuthStartUrl("/account"));
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [cd, setCd] = useState(0);
  const fullEmail = toHenuEmail(localPart);

  useEffect(() => {
    if (cd <= 0) return;
    const t = window.setTimeout(() => setCd((c) => c - 1), 1000);
    return () => window.clearTimeout(t);
  }, [cd]);

  useEffect(() => {
    if (step !== 2) return;
    const timer = window.setTimeout(() => window.location.assign(returnTo), 500);
    return () => window.clearTimeout(timer);
  }, [returnTo, step]);

  const ensureCsrf = async () => {
    if (csrf) return csrf;
    if (!csrfBootstrap.current) {
      csrfBootstrap.current = bootstrapPasswordRecovery().then(
        (result) => result.csrfToken
      );
    }
    const pendingBootstrap = csrfBootstrap.current;
    try {
      const token = await pendingBootstrap;
      setCsrf(token);
      return token;
    } finally {
      if (csrfBootstrap.current === pendingBootstrap) {
        csrfBootstrap.current = null;
      }
    }
  };

  const onSend = async () => {
    if (pending || cd > 0 || sendingCode.current) return;
    setError("");
    if (!isValidHenuLocalPart(localPart)) {
      setError("请输入邮箱前缀（自动补全 @henu.edu.cn）");
      return;
    }
    sendingCode.current = true;
    setPending(true);
    try {
      const token = await ensureCsrf();
      const result = await requestRecoveryCode({
        csrfToken: token,
        email: fullEmail,
      });
      setCsrf(result.csrfToken);
      setStep(1);
      setCd(60);
    } catch (e) {
      if (e instanceof AccountCenterError && e.code === "CSRF") {
        setCsrf("");
      }
      if (
        e instanceof AccountCenterError &&
        e.code === "RATE_LIMITED" &&
        e.retryAfterSeconds !== undefined &&
        e.retryAfterSeconds <= 120
      ) {
        const retryAfter = e.retryAfterSeconds;
        setCd((current) => Math.max(current, retryAfter));
      }
      setError(
        e instanceof AccountCenterError
          ? e.message
          : "验证码暂时发不出去，请稍后再试；仍不行请联系管理员"
      );
    } finally {
      sendingCode.current = false;
      setPending(false);
    }
  };

  const onVerify = async () => {
    if (pending) return;
    setError("");
    if (!/^\d{6}$/.test(code.trim())) {
      setError("请输入 6 位数字验证码");
      return;
    }
    if (Array.from(password).length < 10) {
      setError("新密码至少 10 个字符");
      return;
    }
    if (password !== passwordConfirm) {
      setError("两次输入的新密码不一致");
      return;
    }
    setPending(true);
    try {
      const token = await ensureCsrf();
      await recoverPassword({
        csrfToken: token,
        email: fullEmail,
        code: code.trim(),
        password,
      });
      setStep(2);
      // Always continue via Portal Gateway OAuth after core session is set.
    } catch (e) {
      if (e instanceof AccountCenterError && e.code === "CSRF") {
        setCsrf("");
      }
      setError(
        e instanceof AccountCenterError ? e.message : "验证失败，请重试"
      );
      setPending(false);
    }
  };

  return (
    <main className="bg-blueprint flex min-h-svh items-center justify-center px-4 py-10 sm:px-5 sm:py-16">
      <div
        data-enter
        className="w-full max-w-md border border-ink bg-paper p-5 sm:p-8 md:p-10"
      >
        <div className="flex items-baseline justify-between">
          <p className="font-mono text-xs text-ink/60">
            账号恢复
          </p>
          {/* 点击区撑到 44 × 44，等量负外边距让这一行的高度不变。 */}
          <Link
            href="/account/login"
            className="-my-3.5 inline-flex min-h-11 min-w-11 items-center justify-end font-mono text-xs text-ink/60 hover:text-accent-text"
          >
            ← 登录
          </Link>
        </div>
        <h1 className="mt-4 font-display text-4xl font-bold tracking-tight">
          找回密码
        </h1>
        <p className="mt-3 font-mono text-xs leading-6 text-ink/60">
          验证学校邮箱后设置新密码；完成后旧会话会全部失效，并自动登录当前设备。
        </p>

        <ol className="mt-6 flex flex-wrap gap-y-1">
          {STEPS.map((label, i) => (
            <li
              key={label}
              className={cn(
                "font-mono text-xs",
                i === step
                  ? "text-accent-text"
                  : i < step
                    ? "text-ink"
                    : "text-ink/60"
              )}
            >
              <span className="tracking-widest">{String(i + 1).padStart(2, "0")}</span> {label}
              {i < STEPS.length - 1 ? (
                <span aria-hidden className="mx-2 text-ink/20">/</span>
              ) : null}
            </li>
          ))}
        </ol>

        <form className="mt-8 space-y-5" onSubmit={(event) => {
          event.preventDefault();
          if (step === 0) void onSend();
          if (step === 1) void onVerify();
        }}>
          {step === 0 && (
            <>
              <HenuEmailField
                id="recover-email"
                value={localPart}
                onChange={(value) => {
                  setLocalPart(value);
                  if (cd > 0) setCd(0);
                }}
                showSendHint
                autoFocus
              />
              {error ? (
                <p className="font-mono text-xs text-accent-text">{error}</p>
              ) : null}
              <Button
                type="submit"
                className="w-full"
                disabled={pending || cd > 0}
              >
                {cd > 0 ? `${cd}s 后重发` : pending ? "发送中…" : "发送验证码"}
              </Button>
            </>
          )}

          {step === 1 && (
            <>
              <p className="font-mono text-xs text-ink/60">
                已发送至 <span className="text-ink">{fullEmail}</span>
              </p>
              <Button type="button" variant="outline" size="sm" disabled={pending} onClick={() => {
                setCode("");
                setPassword("");
                setPasswordConfirm("");
                setError("");
                setStep(0);
              }}>
                返回修改邮箱
              </Button>
              <div>
                <Label htmlFor="recover-code">6 位验证码</Label>
                <div className="flex flex-col items-stretch gap-2 sm:flex-row sm:items-end sm:gap-3">
                  <Input
                    id="recover-code"
                    inputMode="numeric"
                    maxLength={6}
                    value={code}
                    onChange={(e) =>
                      setCode(e.target.value.replace(/\D/g, "").slice(0, 6))
                    }
                    className="tracking-[0.35em]"
                  />
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={cd > 0 || pending}
                    onClick={() => void onSend()}
                    className="w-full sm:w-auto"
                  >
                    {cd > 0 ? `${cd}s` : "重发"}
                  </Button>
                </div>
              </div>
              <div>
                <Label htmlFor="recover-password">新密码</Label>
                <Input
                  id="recover-password"
                  type="password"
                  autoComplete="new-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder="至少 10 个字符"
                />
              </div>
              <div>
                <Label htmlFor="recover-password-confirm">确认新密码</Label>
                <Input
                  id="recover-password-confirm"
                  type="password"
                  autoComplete="new-password"
                  value={passwordConfirm}
                  onChange={(e) => setPasswordConfirm(e.target.value)}
                />
              </div>
              {error ? (
                <p className="font-mono text-xs text-accent-text">{error}</p>
              ) : null}
              <Button
                type="submit"
                className="w-full"
                disabled={pending}
              >
                {pending ? "重置中…" : "重置密码并登录"}
              </Button>
            </>
          )}

          {step === 2 && (
            <div className="space-y-3">
              <p className="font-mono text-sm text-ink">
                验证成功，正在进入账号…
              </p>
              <Button
                type="button"
                className="w-full"
                onClick={() => window.location.assign(returnTo)}
              >
                继续 →
              </Button>
            </div>
          )}
        </form>
      </div>
    </main>
  );
}
