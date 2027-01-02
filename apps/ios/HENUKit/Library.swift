import PDFKit
import SwiftUI

struct Library: View {
    @Environment(Kit.self) var kit
    @Environment(\.kitReduce) var reduce
    @State var sort = 0
    @State var leaders = false
    @State var detail: Material?
    var results: [Material] {
        let items = kit.materials.filter { item in
            (kit.kind.isEmpty || item.type == kit.kind)
                && (kit.subject.isEmpty || kit.subject == item.subject)
                && (kit.query.trim.isEmpty || item.search.localizedCaseInsensitiveContains(kit.query.trim))
        }
        if sort == 1 { return items.sorted { $0.downloads > $1.downloads } }
        if sort == 2 { return items.sorted { $0.fileSize < $1.fileSize } }
        return items
    }
    var body: some View {
        @Bindable var kit = kit
        let list = results
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                HStack {
                    Heading("资料库")
                    Button("贡献榜", systemImage: "trophy") { leaders = true }.font(.subheadline.bold())
                        .fixedSize().buttonStyle(TouchStyle())
                }
                .padding(.bottom, 19)
                Search(text: $kit.query, hint: "搜索课程、资料或知识点").padding(.bottom, 8)
                Strip(
                    pairs: [("", "全部")]
                        + ["exam", "note", "slides", "exercise"].map { ($0, Material.types[$0]!) },
                    selection: $kit.kind)
                HStack {
                    Menu {
                        Picker("所有资料类型", selection: $kit.kind) {
                            Text("全部").tag("")
                            ForEach(Material.types.keys.sorted(), id: \.self) {
                                Text(Material.types[$0] ?? "").tag($0)
                            }
                        }
                        Picker("选择课程", selection: $kit.subject) {
                            Text("全部课程").tag("")
                            ForEach(Set(kit.materials.map(\.subject)).sorted(), id: \.self) {
                                Text($0).tag($0)
                            }
                        }
                    } label: {
                        Label(
                            kit.subject.isEmpty
                                ? (["handout", "textbook", "answer"].contains(kit.kind)
                                    ? Material.types[kit.kind] ?? "全部课程" : "全部课程") : kit.subject,
                            systemImage: "line.3.horizontal.decrease")
                    }
                    Spacer()
                    Text("\(list.count.printed) 份").font(.caption).foregroundStyle(Color.ash)
                    Picker("排序", selection: $sort) {
                        Text("默认排序").tag(0)
                        Text("下载最多").tag(1)
                        Text("文件最小").tag(2)
                    }
                }.font(.subheadline).frame(minHeight: 54).tint(Color.ash)
                Rule()
                if !kit.kind.isEmpty || !kit.subject.isEmpty {
                    Button("清除筛选", systemImage: "xmark.circle") {
                        kit.subject = ""
                        kit.kind = ""
                    }.font(.footnote)
                }
                Notice(kit.libNote)
                if list.isEmpty {
                    if kit.loading {
                        ProgressView()
                    } else {
                        ContentUnavailableView(
                            "没找到资料", systemImage: "doc.text.magnifyingglass",
                            description: Text("试试其他关键词或清除筛选。"))
                        Button("清除筛选") { kit.openLibrary("") }
                    }
                }
                ForEach(Array(list.enumerated()), id: \.element.id) { i, item in
                    Button {
                        withAnimation(reduce ? nil : .spring(response: 0.36, dampingFraction: 0.84)) {
                            detail = item
                        }
                    } label: {
                        StudyRow(
                            title: item.display,
                            summary: "\(item.category) · \(item.size) · \(item.downloads.printed) 下载"
                        ) {
                            FormatBadge(format: item.fileFormat ?? "文档")
                        }
                    }.buttonStyle(PlateStyle(row: true)).arrive(i)
                }
            }.padding(24).padding(.bottom, 20)
        }.scrollDismissesKeyboard(.interactively).background { Cotton().ignoresSafeArea() }.refreshable {
            await kit.refresh()
        }
        .sheet(item: $detail) { m in SheetFrame("资料详情") { MaterialDetail(material: m) } }
        .sheet(isPresented: $leaders) { SheetFrame("贡献榜") { Contributors() } }
    }
}

struct Contributors: View {
    @Environment(Kit.self) var kit
    @State var rows = [Board.Row]()
    @State var note = ""
    var body: some View {
        Heading("共同编写的人")
        Notice(note)
        if rows.isEmpty && note.isEmpty { ProgressView() }
        ForEach(Array(rows.enumerated()), id: \.offset) { i, row in
            HStack {
                Text(String(format: "%02d", i + 1)).mono(16).foregroundStyle(Color.spice)
                Text(row.name).font(.headline)
                Spacer()
                Text("\(row.count.printed) 份").mono(14)
            }
            Rule()
        }
        Color.clear.frame(height: 1).task {
            do {
                rows = try await kit.api.read("library/leaderboard", Board.self).rows
                if rows.isEmpty { note = "暂无公开贡献记录。" }
            } catch { note = "贡献榜暂时无法加载，请稍后重新打开。" }
        }
    }
}

struct MaterialDetail: View {
    @Environment(Kit.self) var kit
    let material: Material
    @State private var pages: Int?
    @State var showing = false
    @State var confirm = false
    var body: some View {
        let m = material
        Text(m.category + "   /   " + m.subject).mono().foregroundStyle(Color.spice)
        Text(m.display).font(.title2.bold())
        Rule(heavy: true)
        Text(m.intro).foregroundStyle(Color.printBody).lineSpacing(6)
        Text((m.tags ?? []).map { "#" + $0 }.joined(separator: "  ")).note()
        LabeledContent("贡献者", value: m.author)
        LabeledContent("文件", value: (m.fileFormat?.uppercased() ?? "文档") + "  ·  " + m.size)
        if let pages { LabeledContent("页数", value: "\(pages.printed) 页") }
        if m.pdf && m.downloadAvailable {
            Button("在线预览", systemImage: "doc.text.magnifyingglass") {
                if m.fileSize > 15_000_000 { confirm = true } else { showing = true }
            }.buttonStyle(ActionStyle())
                .confirmationDialog(
                    "文件约 " + m.size + "，建议使用无线网络。", isPresented: $confirm, titleVisibility: .visible
                ) { Button("继续预览") { showing = true } }
                .fullScreenCover(isPresented: $showing) { Reader(material: m) }.task(id: showing) {
                    if !showing, let url = await kit.shelf.saved(m.id) {
                        pages = PDFDocument(url: url)?.pageCount
                    }
                }
        } else {
            Text("仅支持在线预览公开 PDF 文件。").note()
        }
        if m.downloadAvailable {
            Link("下载原文件 ↗", destination: Gateway.url("library/materials/" + m.id + "/download"))
        }
    }
}

struct Reader: View {
    @Environment(Kit.self) var kit
    @Environment(\.dismiss) var dismiss
    let material: Material
    @State private var view = PDFView()
    @State private var document: PDFDocument?
    @State private var local: URL?
    @State private var page = 1
    @State var jump = ""
    @State var error = ""
    @State var retry = 0
    var body: some View {
        VStack(spacing: 12) {
            HStack {
                Button("关闭", systemImage: "xmark") { dismiss() }.labelStyle(.iconOnly).frame(
                    width: 44, height: 44)
                Text(material.display).font(.subheadline.bold()).fixedSize(horizontal: false, vertical: true)
                Spacer()
                if let local { ShareLink(item: local).labelStyle(.iconOnly).frame(width: 44, height: 44) }
            }.padding(.horizontal, 10)
            if let doc = document {
                NativePDF(view: view, document: doc).onReceive(
                    NotificationCenter.default.publisher(for: .PDFViewPageChanged, object: view)
                ) { _ in
                    if let p = view.currentPage {
                        let i = doc.index(for: p)
                        if i < doc.pageCount { page = i + 1 }
                    }
                }
                ScrollViewReader { proxy in
                    ScrollView(.horizontal) {
                        LazyHStack(spacing: 10) {
                            ForEach(1...doc.pageCount, id: \.self) { n in
                                Button {
                                    go(n)
                                } label: {
                                    if let p = doc.page(at: n - 1) {
                                        Image(
                                            uiImage: p.thumbnail(
                                                of: CGSize(width: 90, height: 120), for: .cropBox)
                                        ).resizable().scaledToFit().frame(width: 49, height: 65).overlay {
                                            Rectangle().strokeBorder(
                                                n == page ? Color.signal : Color.hair,
                                                lineWidth: n == page ? 2 : 0.5)
                                        }
                                    }
                                }.id(n).accessibilityLabel("第 \(n) 页")
                            }
                        }.padding(.horizontal, 16)
                    }.frame(height: 70).onChange(of: page) { _, v in proxy.scrollTo(v, anchor: .center) }
                }
                HStack {
                    Button("上一页", systemImage: "chevron.left") { go(page - 1) }.disabled(page <= 1)
                    Spacer()
                    Text("\(page.printed) / \(doc.pageCount.printed)").mono(16)
                    TextField("页码", text: $jump).keyboardType(.numberPad).frame(width: 64).textFieldStyle(
                        .roundedBorder)
                    Button("跳转") {
                        go(Int(jump) ?? 0)
                        jump = ""
                        UIApplication.shared.sendAction(
                            #selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
                    }.labelStyle(.automatic)
                    Spacer()
                    Button("下一页", systemImage: "chevron.right") { go(page + 1) }.disabled(
                        page >= doc.pageCount)
                }.labelStyle(.iconOnly).padding(.horizontal, 22).frame(minHeight: 46)
            } else {
                Spacer()
                if error.isEmpty {
                    ProgressView("正在打开文档…")
                } else {
                    Notice(error)
                    Button("重试") { retry += 1 }
                    Link("下载原文件", destination: Gateway.url("library/materials/" + material.id + "/download"))
                }
                Spacer()
            }
        }.background { Cotton().ignoresSafeArea() }.task(id: retry) {
            error = ""
            do {
                let id = material.id
                let url = try await kit.shelf.pdf(id) { [api = kit.api] in try await api.preview(id) }
                guard let pdf = PDFDocument(url: url), pdf.pageCount > 0, !pdf.isLocked else {
                    throw KitError.invalid
                }
                local = url
                document = pdf
            } catch { self.error = "无法打开文档，请检查网络或下载原文件。" }
        }
    }
    func go(_ n: Int) {
        if let doc = document, n >= 1, n <= doc.pageCount, let p = doc.page(at: n - 1) {
            view.go(to: p)
            page = n
        }
    }
}
private struct NativePDF: UIViewRepresentable {
    let view: PDFView, document: PDFDocument
    func makeUIView(context: Context) -> PDFView {
        view.displayMode = .singlePageContinuous
        view.displayDirection = .vertical
        view.backgroundColor = UIColor(Color.linen)
        view.document = document
        view.autoScales = true
        return view
    }
    func updateUIView(_ uiView: PDFView, context: Context) {}
}

private struct FormatBadge: View {
    let format: String
    var body: some View {
        let tone: Color =
            switch format.lowercased() {
            case "pdf": .pair(0x9b401f, 0xf7a17a)
            case "md", "doc", "docx": .pair(0x385d70, 0x92c7db)
            default: .pair(0x536251, 0xb8cba6)
            }
        Text(format.uppercased()).mono(12).tracking(0.3).foregroundStyle(tone)
            .padding(.horizontal, 7).padding(.vertical, 5)
            .background(tone.opacity(0.095), in: RoundedRectangle(cornerRadius: 6, style: .continuous))
            .overlay {
                RoundedRectangle(cornerRadius: 6, style: .continuous).strokeBorder(
                    tone.opacity(0.18), lineWidth: 0.5)
            }
    }
}
