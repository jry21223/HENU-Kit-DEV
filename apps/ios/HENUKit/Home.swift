import SwiftUI

struct Home: View {
    @Environment(Kit.self) var kit
    @AppStorage("last") var last = 2
    @Environment(\.dynamicTypeSize) var type
    private let titles = ["资料库", "在线刷题", "期末范围墙", "更新日志"]
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 24) {
                HStack(spacing: 7) {
                    Text("HENU Kit").font(.system(size: 21, weight: .bold)).tracking(-0.65)
                    Circle().fill(Color.signal).frame(width: 7, height: 7)
                }
                HStack(spacing: 0) {
                    VStack(alignment: .leading, spacing: 18) {
                        Text("河大\n工具箱").font(.system(size: 46, weight: .heavy)).tracking(-1.5)
                        Button {
                            kit.tab = (1...3).contains(last) ? last : 2
                        } label: {
                            HStack(spacing: 7) {
                                Text(last == 1 ? "继续查资料" : last == 3 ? "查看范围" : "继续刷题")
                                Image(systemName: "arrow.right").font(.footnote.weight(.semibold))
                            }
                        }.buttonStyle(ActionStyle(compact: true))
                    }.layoutPriority(1)
                    Spacer(minLength: 0)
                    if !type.isAccessibilitySize { Mesh().frame(maxWidth: 166).frame(height: 172) }
                }.padding(.vertical, 5)
                HStack(spacing: 0) {
                    count(kit.materials.count, "资料")
                    Rectangle().fill(Color.hair).frame(width: 0.5, height: 34)
                    count(kit.banks.count, "题库")
                    Rectangle().fill(Color.hair).frame(width: 0.5, height: 34)
                    count(kit.banks.reduce(0) { $0 + $1.question_count }, "试题")
                }.padding(.vertical, 14)
                    .overlay(alignment: .top) { Rule() }
                    .overlay(alignment: .bottom) { Rule() }
                if !kit.libNote.isEmpty || !kit.bankNote.isEmpty { Notice("部分数据未更新，请下拉重试。") }
                LazyVGrid(
                    columns: Array(
                        repeating: GridItem(.flexible(), spacing: 14), count: type.isAccessibilitySize ? 1 : 2
                    ), spacing: 14
                ) {
                    ForEach(titles.indices, id: \.self) { i in
                        Button {
                            if i == 3 { kit.extra = .log } else { kit.tab = i + 1 }
                        } label: {
                            VStack(alignment: .leading, spacing: 17) {
                                EntryMark(index: i).frame(width: 36, height: 28)
                                Text(titles[i]).font(.headline).tracking(-0.35)
                            }.padding(4).tile()
                        }.buttonStyle(PlateStyle()).arrive(i)
                    }
                }
                Button("河大助手与 MCP", systemImage: "sparkles") { kit.extra = .assistant }
                    .font(.subheadline.weight(.medium)).foregroundStyle(Color.ash).frame(minHeight: 44)
                    .frame(maxWidth: .infinity)
                Text("HENU Kit 是由河南大学学生自主发起并维护的校园工具项目，非河南大学官方产品，不代表学校官方立场。")
                    .font(.caption).foregroundStyle(Color.ash).lineSpacing(4).padding(.top, 40)
            }.padding(.horizontal, 24).padding(.vertical, 22)
        }.background { Cotton().ignoresSafeArea() }.refreshable { await kit.refresh() }
    }
    func count(_ value: Int, _ label: String) -> some View {
        VStack(spacing: 4) {
            Text(value > 0 ? value.printed : "—").font(.system(size: 27, weight: .semibold, design: .serif))
                .monospacedDigit()
            Text(label).font(.caption.weight(.medium)).foregroundStyle(Color.ash)
        }.frame(maxWidth: .infinity)
    }
}

// A shared 36 × 28 drawing grid keeps the four small catalogue marks optically aligned.
private struct EntryMark: View {
    let index: Int
    var body: some View {
        Canvas { c, _ in
            func line(_ points: [CGPoint], _ color: Color = .ink, _ width: CGFloat = 1.55) {
                var p = Path()
                p.addLines(points)
                c.stroke(
                    p, with: .color(color),
                    style: StrokeStyle(lineWidth: width, lineCap: .round, lineJoin: .round))
            }
            func block(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat, _ color: Color = .ink) {
                c.fill(
                    Path(roundedRect: CGRect(x: x, y: y, width: w, height: h), cornerRadius: 1.15),
                    with: .color(color))
            }
            let ember = Color.signal
            switch index {
            case 0:
                block(1, 4, 6, 22)
                block(9, 1, 6, 25)
                block(17, 6, 4, 20, ember)
                line([CGPoint(x: 24, y: 5), CGPoint(x: 30, y: 24)], .ink, 5)
                for x: CGFloat in [4, 12] {
                    block(x - 2, 20, 4, 1.1, .card)
                }
                block(10, 5, 4, 1.1, .card)
            case 1:
                line([
                    .init(x: 19, y: 3), .init(x: 2, y: 3), .init(x: 2, y: 26), .init(x: 23, y: 26),
                    .init(x: 23, y: 18),
                ])
                block(6, 8, 10, 1.6)
                block(6, 13, 6, 1.6)
                line([.init(x: 15, y: 19), .init(x: 29, y: 5)], ember, 4.4)
                line([.init(x: 12, y: 22), .init(x: 12.8, y: 21.2)], .ink, 1.8)
                line([.init(x: 25, y: 6), .init(x: 28, y: 9)], .card, 1.4)
            case 2:
                block(1, 3, 13, 10)
                block(16, 3, 14, 10, ember)
                block(1, 15, 8, 10)
                block(11, 15, 9, 10)
                block(22, 15, 8, 10)
                block(21, 7, 4, 1.6, .card)
            default:
                line([
                    .init(x: 3, y: 2), .init(x: 28, y: 2), .init(x: 28, y: 25), .init(x: 3, y: 25),
                    .init(x: 3, y: 2),
                ])
                block(6, 5, 19, 3)
                block(6, 11, 8, 10, ember)
                for y: CGFloat in [11, 15, 19] { block(16, y, 9, 1.5) }
            }
        }.accessibilityHidden(true)
    }
}
