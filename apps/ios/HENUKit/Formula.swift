import SwiftUI

indirect enum Formula {
    case matrix([[Formula]])
    case cases([Formula])
    case bar(Formula)
    case binomial(Formula, Formula)
    case row([Formula])
    case text(String)
    case fraction(Formula, Formula)
    case root(Formula)
    case script(Formula, Bool)
    static func normalize(_ source: String) -> String {
        let value = source.replacingOccurrences(
            of: #"\\[\[\]\(\)]|\${2}"#, with: "$", options: .regularExpression)
        var fence = false
        return value.components(separatedBy: "\n").map { line in
            if line.trim.hasPrefix("```") { fence.toggle() }
            guard !fence, !line.contains("$"), line.contains("="), line.contains("^"), line.contains("_"),
                line.trim.wholeMatch(of: /[a-zA-Z0-9\s\+\-\*\/\(\)=\^_\.,]+/) != nil
            else { return line }
            return "$" + line + "$"
        }.joined(separator: "\n")
    }
    static func parse(_ raw: String) -> Formula {
        let expression = String(raw.replacingOccurrences(of: "$", with: "").prefix(4000))
        for environment in ["pmatrix", "bmatrix", "matrix"] {
            let begin = "\\begin{" + environment + "}"
            let end = "\\end{" + environment + "}"
            if expression.contains(begin) {
                let groups = expression.components(separatedBy: begin)
                var nodes = [parse(groups[0])]
                for group in groups.dropFirst() {
                    let bounds = group.components(separatedBy: end)
                    let rows = bounds[0].components(separatedBy: #"\\"#).map {
                        $0.components(separatedBy: "&").map(parse)
                    }
                    nodes.append(.matrix(rows))
                    if bounds.count > 1 { nodes.append(parse(bounds[1])) }
                }
                return .row(nodes)
            }
        }
        let split = expression.components(separatedBy: #"\begin{cases}"#)
        if split.count > 1 {
            var pieces = [Formula.parse(split[0])]
            for group in split.dropFirst() {
                let bounds = group.components(separatedBy: #"\end{cases}"#)
                let lines = bounds[0].components(separatedBy: #"\\"#).map {
                    Formula.parse($0.replacingOccurrences(of: "&", with: #"\quad "#))
                }
                pieces.append(.cases(lines))
                if bounds.count > 1 { pieces.append(.parse(bounds[1])) }
            }
            return .row(pieces)
        }
        var reader = Reader(input: ArraySlice(expression))
        return reader.row(0)
    }
    var plain: String {
        switch self {
        case .matrix(let rows):
            "(" + rows.map { $0.map(\.plain).joined(separator: ",") }.joined(separator: "；") + ")"
        case .cases(let rows): "{" + rows.map(\.plain).joined(separator: "；") + "}"
        case .bar(let x): x.plain.map { String($0) + "\u{0305}" }.joined()
        case .binomial(let x, let y): "(" + x.plain + " choose " + y.plain + ")"
        case .row(let parts): parts.map(\.plain).joined()
        case .text(let s): s
        case .fraction(let n, let d): "(\(n.plain))/(\(d.plain))"
        case .root(let x): "√(\(x.plain))"
        case .script(let x, let up): up ? "^(\(x.plain))" : "₍\(x.plain)₎"
        }
    }
    private struct Reader {
        var input: ArraySlice<Character>
        static let symbols = [
            "sim": "∼", "backslash": "∖", "mid": "∣", "vert": "|", "leqslant": "≤", "geqslant": "≥",
            "cdots": "⋯", "ldots": "…", "dots": "…", "log": "log", "ln": "ln", "sin": "sin", "cos": "cos",
            "tan": "tan", "exp": "exp", "mathbb": "", "mathbf": "", "Big": "", "big": "", "qquad": "   ",
            "limits": "", "lim": "lim", "forall": "∀", "exists": "∃", "perp": "⊥", "subset": "⊂",
            "subseteq": "⊆", "emptyset": "∅", "Rightarrow": "⇒", "Leftrightarrow": "⇔", "equiv": "≡",
            "lbrace": "{", "rbrace": "}", "alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "Delta": "Δ",
            "epsilon": "ε", "varepsilon": "ε", "theta": "θ", "lambda": "λ", "mu": "μ", "sigma": "σ",
            "Sigma": "Σ", "rho": "ρ", "phi": "φ", "varphi": "φ", "pi": "π", "omega": "ω", "Omega": "Ω",
            "tau": "τ", "chi": "χ", "eta": "η", "xi": "ξ", "psi": "ψ", "nu": "ν", "zeta": "ζ", "kappa": "κ",
            "Gamma": "Γ", "Phi": "Φ", "times": "×", "div": "÷", "cdot": "·", "le": "≤", "leq": "≤", "ge": "≥",
            "geq": "≥", "ne": "≠", "neq": "≠", "infty": "∞", "to": "→", "rightarrow": "→", "sum": "∑",
            "prod": "∏", "int": "∫", "iint": "∬", "partial": "∂", "approx": "≈", "in": "∈", "cup": "∪",
            "cap": "∩", "pm": "±", "left": "", "right": "", "quad": " ", "mathrm": "", "text": "",
            "displaystyle": "",
        ]
        mutating func row(_ depth: Int) -> Formula {
            var parts = [Formula]()
            while let first = input.first {
                if first == "}" {
                    input.removeFirst()
                    if depth > 0 { break }
                    continue
                }
                if first.isWhitespace {
                    input.removeFirst()
                    continue
                }
                parts.append(atom(depth + 1))
            }
            return .row(parts)
        }
        mutating func atom(_ depth: Int) -> Formula {
            guard depth < 32, let c = input.popFirst() else {
                input = []
                return .text("")
            }
            switch c {
            case "{": return row(depth)
            case "^", "_": return .script(atom(depth + 1), c == "^")
            case "\\":
                let name = String(input.prefix(while: { $0.isASCII && $0.isLetter }))
                input = input.dropFirst(name.count)
                if name.isEmpty, let escaped = input.popFirst() {
                    return .text(",;:!".contains(escaped) ? " " : String(escaped))
                }
                while input.first == " " { input.removeFirst() }
                if ["frac", "dfrac", "tfrac"].contains(name) {
                    let n = atom(depth + 1)
                    return .fraction(n, atom(depth + 1))
                }
                if ["bar", "overline"].contains(name) { return .bar(atom(depth + 1)) }
                if name == "binom" {
                    let x = atom(depth + 1)
                    return .binomial(x, atom(depth + 1))
                }
                if name == "sqrt" { return .root(atom(depth + 1)) }
                return .text(Self.symbols[name] ?? name)
            default: return .text(String(c))
            }
        }
    }
    @MainActor func render(_ size: CGFloat) -> AnyView {
        let sub = max(11, size * 0.77)
        switch self {
        case .text(let s): return AnyView(Text(verbatim: s).font(.system(size: size, design: .serif)))
        case .matrix(let rows):
            return AnyView(
                HStack(spacing: 2) {
                    Text("(").font(.system(size: size * 1.8, design: .serif))
                    Grid(horizontalSpacing: 9, verticalSpacing: 3) {
                        ForEach(rows.indices, id: \.self) { i in
                            GridRow { ForEach(rows[i].indices, id: \.self) { j in rows[i][j].render(sub) } }
                        }
                    }
                    Text(")").font(.system(size: size * 1.8, design: .serif))
                })
        case .cases(let rows):
            return AnyView(
                HStack(spacing: 2) {
                    Text("{").font(.system(size: size * 1.6, design: .serif))
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(rows.indices, id: \.self) { i in rows[i].render(size) }
                    }
                })
        case .bar(let x):
            return AnyView(
                x.render(size).padding(.top, 1).overlay(alignment: .top) { Rectangle().frame(height: 1) })
        case .binomial(let x, let y):
            return AnyView(
                HStack(spacing: 1) {
                    Text("(")
                    VStack(spacing: 1) {
                        x.render(sub)
                        y.render(sub)
                    }
                    Text(")")
                }.font(.system(size: size * 1.7, design: .serif)))
        case .row(let parts):
            return AnyView(
                HStack(spacing: 0.6) { ForEach(parts.indices, id: \.self) { i in parts[i].render(size) } })
        case .root(let x):
            return AnyView(
                HStack(spacing: 0) {
                    Text("√").font(.system(size: size * 1.3))
                    x.render(size).padding(2).overlay(alignment: .top) { Rectangle().frame(height: 1) }
                })
        case .fraction(let n, let d):
            return AnyView(
                VStack(spacing: 3) {
                    n.render(sub)
                    Rectangle().frame(height: 1)
                    d.render(sub)
                }.fixedSize().padding(.horizontal, 4))
        case .script(let x, let up): return AnyView(x.render(sub).offset(y: size * (up ? -0.43 : 0.35)))
        }
    }
}

// Text and complete expressions share a line. Only oversized equations scroll.
private struct MathLine: Layout {
    struct Line {
        var elements = [(Int, CGSize)]()
        var width: CGFloat = 0
        var height: CGFloat = 0
    }
    func rows(_ maxWidth: CGFloat, _ views: Subviews) -> [Line] {
        var result = [Line]()
        var line = Line()
        for i in views.indices {
            let size = views[i].sizeThatFits(ProposedViewSize(width: maxWidth, height: nil))
            if !line.elements.isEmpty && line.width + size.width > maxWidth {
                result.append(line)
                line = Line()
            }
            line.elements.append((i, size))
            line.width += size.width
            line.height = max(line.height, size.height)
        }
        result.append(line)
        return result
    }
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? 320
        let lines = rows(width, subviews)
        return CGSize(width: width, height: lines.reduce(0) { $0 + $1.height + 5 })
    }
    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var y = bounds.minY
        for line in rows(bounds.width, subviews) {
            var x = bounds.minX
            for (i, size) in line.elements {
                subviews[i].place(
                    at: CGPoint(x: x, y: y + (line.height - size.height) / 2),
                    proposal: ProposedViewSize(size))
                x += size.width
            }
            y += line.height + 5
        }
    }
}

// Preserve emphasis across embedded equations, including partial streaming lines.
struct InlineText {
    struct Item {
        let text: String
        let math, bold, code: Bool
    }
    var items = [Item]()
    init(_ raw: String, markdown: Bool = true) {
        var bold = false
        var code = false
        let line =
            markdown
            ? raw.replacingOccurrences(of: #"^#{1,6} +"#, with: "", options: .regularExpression) : raw
        for (index, part) in line.components(separatedBy: "$").enumerated() {
            if index % 2 == 1 {
                if !part.trim.isEmpty { items.append(Item(text: part, math: true, bold: bold, code: false)) }
                continue
            }
            var rest = part[...]
            while !rest.isEmpty {
                if markdown && rest.hasPrefix("**") {
                    bold.toggle()
                    rest = rest.dropFirst(2)
                    continue
                }
                if markdown && rest.hasPrefix("`") {
                    code.toggle()
                    rest = rest.dropFirst()
                    continue
                }
                items.append(Item(text: String(rest.removeFirst()), math: false, bold: bold, code: code))
            }
        }
    }
}

enum StudyTable {
    static func cells(_ line: String) -> [String]? {
        let raw = line.trim
        guard raw.hasPrefix("|"), raw.hasSuffix("|"), raw.count > 2 else { return nil }
        let cells = raw.dropFirst().dropLast().components(separatedBy: "|").map(\.trim)
        if cells.allSatisfy({ $0.wholeMatch(of: /:?-+:?/) != nil }) { return [] }
        return cells
    }
}
struct RichText: View {
    let source: String
    let markdown: Bool
    init(_ source: String, markdown: Bool = false) {
        self.source = source
        self.markdown = markdown
    }
    @ScaledMetric private var size: CGFloat = 19
    var body: some View {
        let normalized = Formula.normalize(source)
        if normalized.contains("$") || normalized.contains("\n|") {
            let lines = normalized.components(separatedBy: "\n")
            VStack(alignment: .leading, spacing: 3) {
                ForEach(lines.indices, id: \.self) { i in
                    if let cells = StudyTable.cells(lines[i]) {
                        if !cells.isEmpty {
                            HStack(spacing: 0) {
                                ForEach(cells.indices, id: \.self) { k in
                                    let item = Formula.parse(cells[k])
                                    item.render(15).frame(maxWidth: .infinity, minHeight: 33)
                                        .background(k == 0 ? Color.linen : Color.card).foregroundStyle(
                                            Color.ink
                                        )
                                        .overlay { Rectangle().strokeBorder(Color.hair, lineWidth: 0.5) }
                                }
                            }
                        }
                    } else {
                        let parts = InlineText(lines[i], markdown: markdown).items
                        MathLine {
                            ForEach(parts.indices, id: \.self) { j in
                                let item = parts[j]
                                if !item.math {
                                    Text(verbatim: item.text).bold(item.bold).monospaced(item.code)
                                        .fixedSize()
                                } else {
                                    let node = Formula.parse(item.text)
                                    ViewThatFits(in: .horizontal) {
                                        node.render(size).fixedSize()
                                        ScrollView(.horizontal) { node.render(size).fixedSize() }
                                    }.padding(.horizontal, 3).padding(.vertical, 6).accessibilityElement(
                                        children: .ignore
                                    ).accessibilityLabel(node.plain)
                                }
                            }
                        }
                    }
                }
            }
        } else if markdown {
            Text(
                (try? AttributedString(
                    markdown: normalized, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
                    ?? AttributedString(normalized)
            ).lineSpacing(5).fixedSize(horizontal: false, vertical: true)
        } else {
            Text(verbatim: normalized).lineSpacing(5).fixedSize(horizontal: false, vertical: true)
        }
    }
}
