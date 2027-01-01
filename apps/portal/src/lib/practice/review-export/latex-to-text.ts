/**
 * Converts common LaTeX math expressions (digital logic, probability, calculus,
 * linear algebra) into clean, readable Unicode text for Word (.docx) export.
 * Never outputs raw HTML tags or unbalanced LaTeX command noise.
 */

const SUPERSCRIPTS: Record<string, string> = {
  "0": "⁰",
  "1": "¹",
  "2": "²",
  "3": "³",
  "4": "⁴",
  "5": "⁵",
  "6": "⁶",
  "7": "⁷",
  "8": "⁸",
  "9": "⁹",
  "+": "⁺",
  "-": "⁻",
  "=": "⁼",
  "(": "⁽",
  ")": "⁾",
  n: "ⁿ",
  i: "ⁱ",
};

const SUBSCRIPTS: Record<string, string> = {
  "0": "₀",
  "1": "₁",
  "2": "₂",
  "3": "₃",
  "4": "₄",
  "5": "₅",
  "6": "₆",
  "7": "₇",
  "8": "₈",
  "9": "₉",
  "+": "₊",
  "-": "₋",
  "=": "₌",
  "(": "₍",
  ")": "₎",
  a: "ₐ",
  e: "ₑ",
  h: "ₕ",
  i: "ᵢ",
  j: "ⱼ",
  k: "ₖ",
  l: "ₗ",
  m: "ₘ",
  n: "ₙ",
  o: "ₒ",
  p: "ₚ",
  r: "ᵣ",
  s: "ₛ",
  t: "ₜ",
  u: "ᵤ",
  v: "ᵥ",
  x: "ₓ",
};

const SYMBOLS: Record<string, string> = {
  // Logic & boolean algebra
  oplus: "⊕",
  odot: "⊙",
  land: "∧",
  wedge: "∧",
  lor: "∨",
  vee: "∨",
  neg: "¬",
  lnot: "¬",
  cdot: "·",
  cdots: "…",
  ldots: "…",
  dots: "…",
  sim: "~",
  equiv: "≡",
  iff: "⇔",
  Leftrightarrow: "⇔",
  leftrightarrow: "↔",
  Rightarrow: "⇒",
  implies: "⇒",
  Leftarrow: "⇐",
  rightarrow: "→",
  to: "→",
  leftarrow: "←",
  mapsto: "↦",
  // Relations & arithmetic
  le: "≤",
  leq: "≤",
  leqslant: "≤",
  ge: "≥",
  geq: "≥",
  geqslant: "≥",
  ne: "≠",
  neq: "≠",
  approx: "≈",
  propto: "∝",
  pm: "±",
  mp: "∓",
  times: "×",
  div: "÷",
  ast: "∗",
  star: "★",
  circ: "∘",
  // Sets & calculus
  in: "∈",
  notin: "∉",
  ni: "∋",
  subset: "⊂",
  subseteq: "⊆",
  supset: "⊃",
  supseteq: "⊇",
  cup: "∪",
  cap: "∩",
  emptyset: "∅",
  varnothing: "∅",
  forall: "∀",
  exists: "∃",
  infty: "∞",
  sum: "∑",
  prod: "∏",
  int: "∫",
  iint: "∬",
  oint: "∮",
  partial: "∂",
  nabla: "∇",
  angle: "∠",
  perp: "⊥",
  parallel: "∥",
  therefore: "∴",
  because: "∵",
  // Greek lowercase
  alpha: "α",
  beta: "β",
  gamma: "γ",
  delta: "δ",
  epsilon: "ε",
  varepsilon: "ε",
  zeta: "ζ",
  eta: "η",
  theta: "θ",
  vartheta: "ϑ",
  iota: "ι",
  kappa: "κ",
  lambda: "λ",
  mu: "μ",
  nu: "ν",
  xi: "ξ",
  pi: "π",
  rho: "ρ",
  sigma: "σ",
  tau: "τ",
  upsilon: "υ",
  phi: "φ",
  varphi: "φ",
  chi: "χ",
  psi: "ψ",
  omega: "ω",
  // Greek uppercase
  Gamma: "Γ",
  Delta: "Δ",
  Theta: "Θ",
  Lambda: "Λ",
  Xi: "Ξ",
  Pi: "Π",
  Sigma: "Σ",
  Phi: "Φ",
  Psi: "Ψ",
  Omega: "Ω",
};

/** Reads one `{...}` group starting at `start`, returning its inner content and next index. */
function readBraceGroup(input: string, start: number): { value: string; nextIndex: number } | null {
  let i = start;
  while (i < input.length && /\s/.test(input[i])) i++;
  if (i >= input.length || input[i] !== "{") return null;
  let depth = 0;
  let content = "";
  for (let pos = i; pos < input.length; pos++) {
    const ch = input[pos];
    if (ch === "\\" && pos + 1 < input.length) {
      content += ch + input[pos + 1];
      pos++;
      continue;
    }
    if (ch === "{") {
      if (depth > 0) content += ch;
      depth++;
    } else if (ch === "}") {
      depth--;
      if (depth === 0) {
        return { value: content, nextIndex: pos + 1 };
      }
      content += ch;
    } else {
      content += ch;
    }
  }
  return null;
}

/** Reads an optional `[...]` bracket group (e.g. `\sqrt[3]{x}`). */
function readBracketGroup(input: string, start: number): { value: string; nextIndex: number } | null {
  let i = start;
  while (i < input.length && /\s/.test(input[i])) i++;
  if (i >= input.length || input[i] !== "[") return null;
  const end = input.indexOf("]", i + 1);
  if (end < 0) return null;
  return { value: input.slice(i + 1, end), nextIndex: end + 1 };
}

function isSimpleAtom(text: string): boolean {
  return /^[A-Za-z0-9α-ωΑ-Ωπ∞]+$/.test(text.trim());
}

function formatOverline(inner: string): string {
  const formatted = formatLatexForWord(inner).trim();
  if (!formatted) return "";
  if (formatted.length === 1) {
    return `${formatted}\u0304`;
  }
  return `¬(${formatted})`;
}

function mapScript(raw: string, table: Record<string, string>, fallbackPrefix: string): string {
  const formatted = formatLatexForWord(raw).trim();
  if (!formatted) return "";
  const chars = [...formatted];
  if (chars.every((ch) => ch in table)) {
    return chars.map((ch) => table[ch]).join("");
  }
  return isSimpleAtom(formatted) ? `${fallbackPrefix}${formatted}` : `${fallbackPrefix}(${formatted})`;
}

function formatCasesBody(body: string): string {
  const rows = body
    .split(/\\\\/)
    .map((row) => row.trim())
    .filter(Boolean)
    .map((row) => {
      const cells = row
        .split("&")
        .map((cell) => formatLatexForWord(cell).trim())
        .filter(Boolean);
      return cells.join("，");
    });
  if (rows.length === 0) return "";
  return `{ ${rows.join("； ")} }`;
}

/**
 * Transforms a raw LaTeX math string (without outer `$` / `$$`) into clean
 * Unicode math text suitable for Word documents.
 */
export function formatLatexForWord(raw: string): string {
  let input = raw.trim();
  if (!input) return "";

  // Strip any accidental HTML tags so raw markup never enters Word text.
  input = input.replace(/<\/?[a-zA-Z][^>]*>/g, "");

  // Handle \begin{cases} ... \end{cases} piecewise functions first.
  input = input.replace(/\\begin\{cases\}([\s\S]*?)\\end\{cases\}/g, (_m, body: string) =>
    formatCasesBody(body)
  );

  // Strip common sizing/delimiters and spacing directives.
  input = input
    .replace(/\\(?:left|right|big|Big|bigg|Bigg)\b/g, "")
    .replace(/\\(?:quad|qquad)/g, " ")
    .replace(/\\[,;:! ]/g, " ")
    .replace(/\\\{/g, "{")
    .replace(/\\\}/g, "}")
    .replace(/\\%/g, "%")
    .replace(/\\_/g, "_");

  let out = "";
  let i = 0;

  while (i < input.length) {
    const ch = input[i];

    if (ch === "\\") {
      // Read LaTeX command name.
      let j = i + 1;
      while (j < input.length && /[A-Za-z]/.test(input[j])) j++;
      const cmd = input.slice(i + 1, j);

      if (!cmd) {
        // Escaped non-alpha character.
        if (j < input.length) {
          out += input[j];
          i = j + 1;
        } else {
          i++;
        }
        continue;
      }

      if (cmd === "frac" || cmd === "dfrac" || cmd === "tfrac") {
        const num = readBraceGroup(input, j);
        const den = num ? readBraceGroup(input, num.nextIndex) : null;
        if (num && den) {
          const n = formatLatexForWord(num.value).trim();
          const d = formatLatexForWord(den.value).trim();
          const nStr = isSimpleAtom(n) ? n : `(${n})`;
          const dStr = isSimpleAtom(d) ? d : `(${d})`;
          out += `${nStr}/${dStr}`;
          i = den.nextIndex;
          continue;
        }
      }

      if (cmd === "overline" || cmd === "bar") {
        const grp = readBraceGroup(input, j);
        if (grp) {
          out += formatOverline(grp.value);
          i = grp.nextIndex;
          continue;
        }
      }

      if (cmd === "sqrt") {
        const root = readBracketGroup(input, j);
        const arg = readBraceGroup(input, root ? root.nextIndex : j);
        if (arg) {
          const inner = formatLatexForWord(arg.value).trim();
          const rootPrefix = root ? mapScript(root.value, SUPERSCRIPTS, "^") : "";
          out += `${rootPrefix}√${isSimpleAtom(inner) ? inner : `(${inner})`}`;
          i = arg.nextIndex;
          continue;
        }
      }

      if (
        cmd === "text" ||
        cmd === "mathrm" ||
        cmd === "mathbf" ||
        cmd === "mathit" ||
        cmd === "mathcal" ||
        cmd === "mathbb" ||
        cmd === "operatorname" ||
        cmd === "boldsymbol"
      ) {
        const grp = readBraceGroup(input, j);
        if (grp) {
          out += formatLatexForWord(grp.value);
          i = grp.nextIndex;
          continue;
        }
      }

      if (cmd === "begin" || cmd === "end") {
        const grp = readBraceGroup(input, j);
        if (grp) {
          i = grp.nextIndex;
          continue;
        }
      }

      if (cmd in SYMBOLS) {
        out += SYMBOLS[cmd];
        i = j;
        continue;
      }

      // Common named functions like sin, cos, log, ln, lim, max, min, exp, P, E.
      if (/^(?:sin|cos|tan|cot|sec|csc|arcsin|arccos|arctan|sinh|cosh|tanh|log|ln|lg|exp|lim|max|min|sup|inf|det|dim|gcd|mod|Pr|Var|Cov)$/.test(cmd)) {
        out += cmd;
        i = j;
        continue;
      }

      // Fallback: emit command name cleanly without backslash.
      out += cmd;
      i = j;
      continue;
    }

    if (ch === "^" || ch === "_") {
      const table = ch === "^" ? SUPERSCRIPTS : SUBSCRIPTS;
      const grp = readBraceGroup(input, i + 1);
      if (grp) {
        out += mapScript(grp.value, table, ch);
        i = grp.nextIndex;
        continue;
      }
      if (i + 1 < input.length) {
        out += mapScript(input[i + 1], table, ch);
        i += 2;
        continue;
      }
    }

    if (ch === "{" || ch === "}") {
      i++;
      continue;
    }

    out += ch;
    i++;
  }

  return out.replace(/[ \t]{2,}/g, " ").trim();
}
