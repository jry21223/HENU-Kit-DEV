import SwiftUI

struct Home: View {
    @Environment(Kit.self) var kit
    @AppStorage("last") var last = 2
    private let titles = ["", "资料库", "在线刷题", "期末范围墙", "更新日志"]
    private let icons = ["", "books.vertical", "pencil.and.outline", "square.grid.2x2", "newspaper"]
    var body: some View {
        ScrollView {
            VStack(spacing: 10) {
                HStack {
                    Text("HENU KIT").font(.system(size: 23, weight: .black)).tracking(-1)
                    Circle().fill(Color.signal).frame(width: 10, height: 10)
                    Spacer()
                    Text(Date.now, format: .dateTime.year().month(.twoDigits).day()).mono()
                }
                Rule(heavy: true)
                ZStack(alignment: .leading) {
                    Mesh().frame(width: 204, height: 204).frame(maxWidth: .infinity, alignment: .trailing)
                        .offset(x: 12)
                    VStack(alignment: .leading, spacing: 9) {
                        Text("学习工作台").mono().foregroundStyle(Color.spice)
                        Text("河大\n工具箱").font(.system(size: 46, weight: .heavy)).tracking(-2)
                        Button {
                            kit.tab = last
                        } label: {
                            Text("继续" + (last == 2 ? "刷题" : titles[last]) + " →").font(.subheadline.bold())
                                .padding(11).background(Color.signal).foregroundStyle(.black)
                        }
                    }
                }.background {
                    Canvas { c, size in
                        for y in stride(from: 0.0, to: size.height, by: 16) {
                            for x in stride(from: 0.0, to: size.width, by: 16) {
                                c.fill(
                                    Path(ellipseIn: CGRect(x: x, y: y, width: 1.2, height: 1.2)),
                                    with: .color(.hair))
                            }
                        }
                    }
                }
                HStack(spacing: 0) {
                    count(kit.materials.count, "学习资料")
                    Divider()
                    count(kit.banks.count, "题库")
                    Divider()
                    count(kit.banks.reduce(0) { $0 + $1.question_count }, "试题")
                }.padding(.vertical, 14).background(Color.linen)
                if !kit.libNote.isEmpty || !kit.bankNote.isEmpty { Notice("部分数据未更新，请下拉重试。") }
                LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible())], spacing: 8) {
                    ForEach(1...4, id: \.self) { i in
                        Button {
                            if i == 4 { kit.extra = .log } else { kit.tab = i }
                        } label: {
                            VStack(alignment: .leading, spacing: 14) {
                                HStack {
                                    Text("NO.0" + String(i)).mono().foregroundStyle(Color.spice)
                                    Spacer()
                                    Image(systemName: icons[i])
                                }
                                HStack {
                                    Text(titles[i]).font(.headline)
                                    Spacer()
                                    Image(systemName: "arrow.up.right").font(.footnote)
                                }
                            }.tile()
                        }.buttonStyle(.plain).arrive(i)
                    }
                }
                Button {
                    kit.extra = .assistant
                } label: {
                    HStack {
                        Image(systemName: "sparkles")
                        Text("河大助手与 MCP")
                        Spacer()
                        Image(systemName: "arrow.up.right")
                    }.font(.subheadline.bold()).frame(minHeight: 44)
                }
                OrangeRun()
                Text("学生自主运营 · 非河南大学官方项目").font(.caption).foregroundStyle(Color.ash)
            }.padding(.horizontal, 20).padding(.vertical, 12)
        }.background(Color.paper).refreshable { await kit.refresh() }
    }
    func count(_ value: Int, _ label: String) -> some View {
        VStack(spacing: 5) {
            Text(value > 0 ? String(value) : "—").mono(24)
            Text(label).font(.caption).foregroundStyle(Color.ash)
        }.frame(maxWidth: .infinity)
    }
}
