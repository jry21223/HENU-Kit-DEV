"use client";
import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";
import { useEffect, useSyncExternalStore, type ReactNode } from "react";
import * as Dialog from "@radix-ui/react-dialog";
import { authStore } from "@/lib/auth/store";
import { currentModule, modules, rememberModule } from "./modules";

const mobile = "(width < 48rem)";
function subscribe(fn: () => void) {
  const media = matchMedia(mobile);
  media.addEventListener("change", fn);
  return () => media.removeEventListener("change", fn);
}
export function useMobile() {
  return useSyncExternalStore<boolean | null>(
    subscribe,
    () => matchMedia(mobile).matches,
    () => null,
  );
}

const icons = [
  "M2 9.6 10 2.4 18 9.6 M4 8V18.4H16V8",
  "M2.4 2.4H17.6V17.6H2.4Z M6.8 10H13.2 M10 6.8V16",
  "M10 1.6 18.4 10 10 18.4 1.6 10Z",
  "M2.4 10a7.6 7.6 0 1 0 15.2 0 7.6 7.6 0 1 0-15.2 0",
];
function Tab({ index }: { index: number }) {
  return (
    <>
      <svg
        width="20"
        height="28"
        viewBox="0 0 20 20"
        aria-hidden
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="square"
      >
        <path d={icons[index]} />
      </svg>
      {["首页", "学习", "校园", "我的"][index]}
    </>
  );
}
function Sheet({
  title,
  description,
  children,
  trigger,
}: {
  title: string;
  description: string;
  children: ReactNode;
  trigger: ReactNode;
}) {
  return (
    <Dialog.Root>
      <Dialog.Trigger asChild>{trigger}</Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-50 bg-ink/50" />
        <Dialog.Content className="kit-sheet">
          <div className="kit-code mb-2" aria-hidden>
            {title === "学习"
              ? "LEARNING"
              : title === "校园"
                ? "CAMPUS"
                : "ACCOUNT"}
          </div>
          <div className="flex justify-between items-center">
            <Dialog.Title>{title}</Dialog.Title>
            <Dialog.Close className="size-11 text-xl" aria-label="关闭">
              ×
            </Dialog.Close>
          </div>
          <Dialog.Description className="text-sm text-ink/70 mb-4">
            {description}
          </Dialog.Description>
          {children}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
function Hub({ learning, active }: { learning: boolean; active: boolean }) {
  return (
    <Sheet
      title={learning ? "学习" : "校园"}
      description={
        learning
          ? "把资料和练习放在同一个入口。"
          : "从校园生活中找到有用的信息。"
      }
      trigger={
        <button type="button" aria-current={active ? "true" : undefined}>
          <Tab index={learning ? 1 : 2} />
        </button>
      }
    >
      {modules
        .filter((item) => item.code.startsWith(learning ? "L" : "C"))
        .map(({ title, code, href, mark, description }, i) => (
          <Dialog.Close asChild key={href}>
            <Link
              href={href}
              className="kit-hub"
              style={{ animationDelay: 80 + i * 50 + "ms" }}
            >
              <span className="kit-mark" aria-hidden>
                {mark}
              </span>
              <span className="kit-code" aria-hidden>
                {code}
              </span>
              <strong>{title}</strong>
              <span className="text-[13px] text-ink/70">{description}</span>
              <span className="kit-band">
                进入模块　/　OPEN <span aria-hidden>→</span>
              </span>
            </Link>
          </Dialog.Close>
        ))}
    </Sheet>
  );
}
function AccountCard() {
  const { user } = useSyncExternalStore(
    authStore.subscribe,
    authStore.get,
    authStore.getServer,
  );
  return (
    <div className="kit-user">
      <div className="kit-code mb-3" aria-hidden>
        ACCOUNT / WEB SESSION
      </div>
      <strong className="block break-all text-[22px]">
        {user?.name ?? "登录 / 注册"}
      </strong>
      <p className="mt-1 mb-4 text-[13px] text-ink/70">
        {user
          ? "查看个人资料、消息和工单。"
          : "使用 HENU Kit 账户登录，继续访问各个模块。"}
      </p>
      <Dialog.Close asChild>
        <Link
          href={user ? "/account" : "/account/login"}
          className="flex min-h-11 items-center justify-center bg-ink text-paper"
          aria-label={user ? user.name + "的账户概览" : undefined}
        >
          {user ? "打开账户中心" : "打开登录入口"}
        </Link>
      </Dialog.Close>
    </div>
  );
}
export function MyPanel({
  menu = false,
  active = false,
}: {
  menu?: boolean;
  active?: boolean;
}) {
  return (
    <Sheet
      title="我的"
      description="登录后，各个模块共用同一个 HENU Kit 账户。"
      trigger={
        menu ? (
          <button type="button" aria-label="打开我的">☰</button>
        ) : (
          <button type="button" aria-current={active ? "true" : undefined}>
            <Tab index={3} />
          </button>
        )
      }
    >
      <AccountCard />
      <div className="kit-code mt-7 mb-2" aria-hidden>
        SETTINGS
      </div>
      <Dialog.Close asChild>
        <Link href="/account" className="kit-setting">
          账户中心 <span>查看账户和消息　→</span>
        </Link>
      </Dialog.Close>
      <Dialog.Close asChild>
        <Link href="/account/security" className="kit-setting">
          设置 <span>账户安全　→</span>
        </Link>
      </Dialog.Close>
      <Sheet
        title="Android 客户端下载"
        description="同学自研开源客户端（非官方）"
        trigger={
          <button type="button" className="kit-setting">
            Android 客户端下载 <span>同学自研开源客户端（非官方）　→</span>
          </button>
        }
      >
        <p className="mb-4 text-sm">
          由陈梓俊（风荷）独立开发和维护。前往发布页选择
          APK，安装前请确认来源和所需权限。
        </p>
        <a
          className="kit-setting"
          href="https://gitee.com/taylorchengitee/Android-exam-solving-assistant/releases"
          target="_blank"
          rel="noopener noreferrer"
        >
          前往 Gitee 下载 APK ↗
        </a>
        <a
          className="kit-setting"
          href="https://github.com/Coder-Taylor/Henu-Kit-App"
          target="_blank"
          rel="noopener noreferrer"
        >
          在 GitHub 查看源码 ↗
        </a>
      </Sheet>
      <a
        className="kit-setting"
        href="/landmarks/LICENSE.txt"
        target="_blank"
        rel="noopener noreferrer"
      >
        关于移动工作台 <span>致谢 Taylor Chen · MIT 许可 ↗</span>
      </a>
    </Sheet>
  );
}
export function MobileNavigation() {
  const path = usePathname();
  const narrow = useMobile();
  const client = useSearchParams().get("client");
  useEffect(() => {
    if (client === "android" || client === "web") {
      const app =
        client === "android" || /HENU-Kit-Android/i.test(navigator.userAgent);
      if (app) document.documentElement.dataset.android = "true";
      else delete document.documentElement.dataset.android;
      try {
        if (app) sessionStorage.setItem("henukit.android", "1");
        else sessionStorage.removeItem("henukit.android");
      } catch {
        /* Keep the document flag when tab storage is unavailable. */
      }
    }
    if (narrow) rememberModule(path);
  }, [path, narrow, client]);
  if (!narrow) return null;
  const section = currentModule(path)?.code[0];
  const index =
    section === "L"
      ? 1
      : section === "C"
        ? 2
        : path.startsWith("/account")
          ? 3
          : 0;
  return (
    <nav
      key={path}
      className="kit-dock"
      aria-label="底部导航"
      data-active={index}
    >
      <Link aria-current={index === 0 ? "page" : undefined} href="/">
        <Tab index={0} />
      </Link>
      <Hub learning active={index === 1} />
      <Hub learning={false} active={index === 2} />
      <MyPanel active={index === 3} />
    </nav>
  );
}
