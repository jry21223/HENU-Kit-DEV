import { describe, expect, it } from "vitest";
import { nextPortalTheme, THEME_STORAGE_KEY } from "./theme-toggle";

describe("Portal theme toggle", () => {
  it("uses a stable storage key and toggles between the two themes", () => {
    expect(THEME_STORAGE_KEY).toBe("henukit:theme");
    expect(nextPortalTheme("light")).toBe("dark");
    expect(nextPortalTheme("dark")).toBe("light");
  });
});
