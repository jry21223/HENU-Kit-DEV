import { describe, expect, it } from "vitest";
import { nextPortalTheme, THEME_COOKIE_KEY } from "./theme-toggle";

describe("Portal theme toggle", () => {
  it("uses a stable storage key and toggles between the two themes", () => {
    expect(THEME_COOKIE_KEY).toBe("henukit_theme");
    expect(nextPortalTheme("light")).toBe("dark");
    expect(nextPortalTheme("dark")).toBe("light");
  });
});
