"use client";

import React from "react";

interface TorusBlueprintSvgProps {
  className?: string;
  theme?: "dark" | "light";
}

/**
 * Geometric torus-ring Swiss architectural wireframe SVG inspired by HENU Kit's
 * signature blueprint motif. Pure deterministic math (fixed precision) so SSR
 * and client output match byte-for-byte.
 */
export default function TorusBlueprintSvg({
  className = "",
  theme = "dark",
}: TorusBlueprintSvgProps) {
  const strokePrimary = theme === "dark" ? "rgba(242,240,234,0.28)" : "rgba(22,21,19,0.24)";
  const strokeSoft = theme === "dark" ? "rgba(242,240,234,0.12)" : "rgba(22,21,19,0.11)";
  const strokeAccent = "#FF4D00";

  // 24 rotated ellipses forming an architectural wireframe torus around (220, 220)
  const ringCount = 24;
  const cx = 220;
  const cy = 220;
  const majorR = 112;
  const rx = 56;
  const ry = 26;

  const ellipses = Array.from({ length: ringCount }, (_, index) => {
    const angleDeg = (index * 360) / ringCount;
    const rad = (angleDeg * Math.PI) / 180;
    const ex = Number((cx + Math.cos(rad) * majorR).toFixed(2));
    const ey = Number((cy + Math.sin(rad) * majorR).toFixed(2));
    const isAccent = index % 6 === 0;
    return {
      key: index,
      ex,
      ey,
      angleDeg: Number((angleDeg + 90).toFixed(1)),
      isAccent,
    };
  });

  return (
    <svg
      viewBox="0 0 440 440"
      fill="none"
      aria-hidden="true"
      className={className}
    >
      {/* Outer coordinate frame */}
      <circle cx={cx} cy={cy} r="196" stroke={strokeSoft} strokeWidth="1" strokeDasharray="3 7" />
      <circle cx={cx} cy={cy} r="168" stroke={strokeSoft} strokeWidth="1" />
      <circle cx={cx} cy={cy} r="56" stroke={strokePrimary} strokeWidth="1" strokeDasharray="4 4" />

      {/* Cardinal calibration axes */}
      <line x1="20" y1={cy} x2="420" y2={cy} stroke={strokeSoft} strokeWidth="1" strokeDasharray="2 6" />
      <line x1={cx} y1="20" x2={cx} y2="420" stroke={strokeSoft} strokeWidth="1" strokeDasharray="2 6" />

      {/* Registration tick marks */}
      <rect x="44" y="44" width="352" height="352" stroke={strokeSoft} strokeWidth="1" />
      <path d="M44 58V44H58M396 58V44H382M44 382V396H58M396 382V396H382" stroke={strokeAccent} strokeWidth="1.5" />

      {/* Wireframe torus rings */}
      <g>
        {ellipses.map((item) => (
          <ellipse
            key={item.key}
            cx={item.ex}
            cy={item.ey}
            rx={rx}
            ry={ry}
            transform={`rotate(${item.angleDeg} ${item.ex} ${item.ey})`}
            stroke={item.isAccent ? strokeAccent : strokePrimary}
            strokeWidth={item.isAccent ? "1.35" : "0.9"}
            strokeOpacity={item.isAccent ? "0.9" : "0.85"}
          />
        ))}
      </g>

      {/* Core datum dot + orbital nodes */}
      <circle cx={cx} cy={cy} r="4.5" fill={strokeAccent} />
      <circle cx="220" cy="52" r="4" fill={strokeAccent} />
      <circle cx="388" cy="220" r="4" fill={strokeAccent} />
      <circle cx="101" cy="339" r="3.5" fill={theme === "dark" ? "#F2F0EA" : "#161513"} />
    </svg>
  );
}
