import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { QQ_GROUP_QR_DARK_SRC, QQ_GROUP_QR_SRC } from "./qq-group-dialog";

const PUBLIC_DIR = path.resolve(__dirname, "../../public");

function extractModulePath(svg: string): string {
  const match = /<path id="qr-modules" d="([^"]+)"/.exec(svg);
  if (!match) throw new Error("Missing #qr-modules path in QR SVG");
  return match[1];
}

describe("HENU Kit dual-state QQ group QR SVGs", () => {
  const lightSvg = readFileSync(path.join(PUBLIC_DIR, QQ_GROUP_QR_SRC.replace(/^\//, "")), "utf8");
  const darkSvg = readFileSync(path.join(PUBLIC_DIR, QQ_GROUP_QR_DARK_SRC.replace(/^\//, "")), "utf8");

  it("share identical V1 QR module geometry and international orange accent", () => {
    expect(lightSvg).toContain('viewBox="0 0 410 410"');
    expect(darkSvg).toContain('viewBox="0 0 410 410"');
    expect(extractModulePath(lightSvg)).toBe(extractModulePath(darkSvg));
    expect(lightSvg).toContain('fill="#FF4500"');
    expect(darkSvg).toContain('fill="#FF4500"');
  });

  it("use symmetric warm-paper and ink polarity between light and dark states", () => {
    expect(lightSvg).toContain('<rect width="410" height="410" fill="#F2F0EA"');
    expect(lightSvg).toContain('<path id="qr-modules" d="');
    expect(lightSvg).toContain('" fill="#161513"');

    expect(darkSvg).toContain('<rect width="410" height="410" fill="#161513"');
    expect(darkSvg).toContain('" fill="#F2F0EA"');
    expect(darkSvg).toContain('<rect x="152" y="186" width="106" height="38" fill="#161513" stroke="#F2F0EA" stroke-width="1.5"');
  });
});
