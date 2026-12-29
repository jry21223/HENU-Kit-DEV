import SwiftUI

struct Home: View {
    @Environment(Kit.self) var kit
    @AppStorage("last") var last = 2
    @Environment(\.dynamicTypeSize) var type
    private let titles = ["资料库", "在线刷题", "期末范围墙", "更新日志"]
    private let icons = ["books.vertical", "pencil.and.list.clipboard", "square.grid.2x2", "newspaper"]
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 30) {
                HStack(spacing: 7) {
                    Text("HENU Kit").font(.title3.bold()).tracking(-0.4)
                    Circle().fill(Color.signal).frame(width: 7, height: 7)
                }
                HStack(spacing: 0) {
                    VStack(alignment: .leading, spacing: 18) {
                        Text("河大\n工具箱").font(.system(size: 44, weight: .bold)).tracking(-1)
                        Button {
                            kit.tab = (1...3).contains(last) ? last : 2
                        } label: {
                            HStack(spacing: 7) {
                                Text(last == 1 ? "继续查资料" : last == 3 ? "查看范围" : "继续刷题")
                                Image(systemName: "arrow.right").font(.footnote.weight(.semibold))
                            }.font(.subheadline.weight(.semibold)).padding(.horizontal, 17).frame(
                                minHeight: 44
                            )
                            .foregroundStyle(Color.paper).background(Color.ink, in: Capsule())
                        }
                    }.layoutPriority(1)
                    Spacer(minLength: 0)
                    if !type.isAccessibilitySize { Mesh().frame(maxWidth: 155).frame(height: 155) }
                }.padding(.vertical, 5)
                HStack(spacing: 0) {
                    count(kit.materials.count, "资料")
                    count(kit.banks.count, "题库")
                    count(kit.banks.reduce(0) { $0 + $1.question_count }, "试题")
                }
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
                            VStack(alignment: .leading, spacing: 20) {
                                Image(systemName: icons[i]).font(.title3).foregroundStyle(Color.spice).frame(
                                    height: 24)
                                Text(titles[i]).font(.headline)
                            }.padding(4).tile()
                        }.buttonStyle(.plain).arrive(i)
                    }
                }
                Button("河大助手与 MCP", systemImage: "sparkles") { kit.extra = .assistant }
                    .font(.subheadline.weight(.medium)).foregroundStyle(Color.ash).frame(minHeight: 44)
                    .frame(maxWidth: .infinity)
                Text("HENU Kit 是由河南大学学生自主发起并维护的校园工具项目，非河南大学官方产品，不代表学校官方立场。")
                    .font(.caption).foregroundStyle(Color.ash).lineSpacing(4).padding(.top, 40)
            }.padding(.horizontal, 24).padding(.vertical, 22)
        }.background(Color.paper).refreshable { await kit.refresh() }
    }
    func count(_ value: Int, _ label: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(value > 0 ? String(value) : "—").font(.title2.weight(.semibold)).monospacedDigit()
            Text(label).font(.subheadline).foregroundStyle(Color.ash)
        }.frame(maxWidth: .infinity, alignment: .leading)
    }
}
