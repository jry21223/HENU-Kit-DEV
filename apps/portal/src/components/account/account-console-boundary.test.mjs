import assert from "node:assert/strict";
import { readdir, readFile } from "node:fs/promises";
import test from "node:test";

const accountConsole = new URL("../../app/account/(console)/", import.meta.url);

async function readConsoleSource(name) {
  return readFile(new URL(name, accountConsole), "utf8");
}

test("account console keeps browser identity on the real Portal Session boundary", async () => {
  const [layout, overview, wallet, membership, notifications, tickets, security, sessionBoundary] = await Promise.all([
    readConsoleSource("layout.tsx"),
    readConsoleSource("page.tsx"),
    readConsoleSource("wallet/page.tsx"),
    readConsoleSource("membership/page.tsx"),
    readConsoleSource("notifications/page.tsx"),
    readConsoleSource("tickets/page.tsx"),
    readConsoleSource("security/page.tsx"),
    readFile(new URL("./account-console-session.tsx", import.meta.url), "utf8"),
  ]);

  for (const source of [layout, overview, wallet, membership, notifications, tickets, security, sessionBoundary]) {
    assert.doesNotMatch(source, /@\/lib\/auth\/store|\bauthStore\b/);
    assert.doesNotMatch(source, /\blocalStorage\b|\bsessionStorage\b/);
    assert.doesNotMatch(source, /\bmockAllowed\b|\bisMockAuthEnabled\b/);
    assert.doesNotMatch(source, /@\/lib\/auth\/mock|\baccountStore\b/);
  }

  assert.match(layout, /fetchSession/);
  assert.match(layout, /AccountConsoleSessionProvider/);
  assert.match(layout, /requireLogin/);
  assert.match(layout, /clearCachedSession\(\)/);
  assert.match(layout, /const requireLogin =[^]*?clearCachedSession\(\);\s*redirectToAccountLogin\(\);/);
  assert.match(layout, /await logout\(\);\s*requestVersion\.current \+= 1;\s*clearCachedSession\(\);\s*router\.replace/);
  assert.doesNotMatch(layout, /\bAccountEntry\b/);
  assert.match(overview, /useAccountConsoleSession/);
  for (const source of [overview, wallet, membership, notifications, tickets]) {
    assert.match(source, /useAccountConsoleUnauthorizedHandler/);
  }
});

test("account navigation exposes delivered account capabilities", async () => {
  const layout = await readConsoleSource("layout.tsx");

  assert.match(layout, /href: "\/account\/membership"/);
  assert.match(layout, /href: "\/account\/mcp", index: "A-09", label: "外部接入"/);
  // /account/posts (我的投稿, Food Post owner, ADR-0032) is delivered;
  // /account/deals (campus marketplace) is not.
  assert.doesNotMatch(layout, /href: "\/account\/deals"/);
});

test("auth helpers retain no account dashboard fixtures", async () => {
  const authHelpers = new URL("../../lib/auth/", import.meta.url);
  const helpers = (await readdir(authHelpers, { recursive: true })).filter(
    (name) => /\.[cm]?[jt]sx?$/.test(name) && !/\.test\.[cm]?[jt]sx?$/.test(name)
  );
  assert.ok(helpers.length > 0);

  for (const name of helpers) {
    assert.doesNotMatch(
      await readFile(new URL(name, authHelpers), "utf8"),
      /\b(accountStore|AccountData|MEMBERSHIP_PLANS|FREE_MEMBERSHIP|TicketMsg|unreadNotices)\b/,
      name
    );
  }
});
