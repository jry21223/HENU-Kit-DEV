import SwiftUI

@main struct KitApp: App {
    @State private var kit = Kit()
    @AppStorage("appearance") var appearance = 0
    var body: some Scene {
        WindowGroup {
            Root().environment(kit)
                .preferredColorScheme(appearance == 0 ? nil : appearance == 1 ? .light : .dark)
                .modifier(MotionPreference())
                .foregroundStyle(Color.ink).monospacedDigit().tint(Color.spice)
        }
    }
}

private struct MotionPreference: ViewModifier {
    @AppStorage("lessMotion") private var less = false
    @Environment(\.accessibilityReduceMotion) private var reduce
    func body(content: Content) -> some View {
        // SwiftUI can evaluate a transaction on its asynchronous display link.
        let disabled = less || reduce
        return content.environment(\.kitReduce, disabled)
            .transaction { @Sendable transaction in
                if disabled {
                    transaction.animation = nil
                    transaction.disablesAnimations = true
                }
            }
    }
}

@MainActor @Observable final class Kit {
    let api = Gateway(),
        shelf = Shelf(
            root: URL.cachesDirectory.appendingPathComponent("HENUKit").appendingPathComponent(
                Gateway.host + "-" + String(Gateway.base.port ?? 443)))
    var tab = 0
    var query = ""
    var subject = ""
    var kind = ""
    var findBank = ""
    var selected: Bank?
    var mode = Mode.random
    private var target: Course?
    var materials = [Material]()
    var banks = [Bank]()
    var account: Account?
    var statistics: Stats?
    var courses = (try? bundled([Course].self, "Scopes")) ?? []
    var fallback = true
    var libNote = ""
    var bankNote = ""
    var loading = false
    var showLogin = false
    var extra: Extra?
    enum Extra: String, Identifiable {
        case log, assistant
        var id: String { rawValue }
    }
    var preview: Material?
    var active: Play?
    var submit = false
    var screen: String {
        #if DEBUG
            let args = ProcessInfo.processInfo.arguments
            if let i = args.firstIndex(of: "-UITestScreen"), args.indices.contains(i + 1) {
                return args[i + 1]
            }
        #endif
        return ""
    }
    func startup() async {
        if ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil { return }
        switch screen {
        case "library", "pdf": tab = 1
        case "practice", "quiz", "askai": tab = 2
        case "examscope", "submit":
            tab = 3
            submit = screen == "submit"
        case "more", "changelog":
            tab = 4
            if screen == "changelog" { extra = .log }
        default: break
        }
        await refresh()
        if screen == "pdf" {
            preview =
                materials.first {
                    $0.pdf && $0.downloadAvailable && $0.subject.contains("概率论") && $0.fileSize < 200_000
                } ?? materials.first { $0.pdf && $0.downloadAvailable && $0.fileSize < 2_000_000 }
        }
        if ["quiz", "askai"].contains(screen), let bank = banks.first(where: { $0.name.contains("概率论") }) {
            do {
                let play = try await start(
                    bank, .random, nil, min(bank.question_count, 41), UUID().uuidString)
                let questions = play.round.questions
                let double = questions.indices.filter {
                    questions[$0].slots == 2 && questions[$0].content.contains("$")
                }
                let blanks = double.isEmpty ? questions.indices.filter { questions[$0].slots > 1 } : double
                if let i = blanks.min(by: { questions[$0].content.count < questions[$1].content.count })
                    ?? questions.firstIndex(where: { $0.content.contains("$") && $0.content.count < 120 })
                {
                    play.index = i
                }
                active = play
            } catch { bankNote = "未能开始练习，请重新选择题库。" }
        }
    }
    func refresh() async {
        guard !loading else { return }
        loading = true
        defer { loading = false }
        async let a: Void = library()
        async let b: Void = catalog()
        async let c: Void = wall()
        async let d: Void = profile()
        _ = await (a, b, c, d)
    }
    private func library() async {
        do {
            let r = try await shelf.load(Materials.self, key: "library") { [api] in
                try await api.bytes("library/materials")
            }
            materials = r.value.materials
            libNote = r.cached ? "正在显示上次同步的资料。下拉重试。" : ""
        } catch { libNote = "资料暂时无法更新，请下拉重试。" }
    }
    private func catalog() async {
        do {
            let r = try await shelf.load(Catalog.self, key: "catalog") { [api] in
                try await api.bytes("practice/catalog")
            }
            banks = r.value.banks.filter(\.available)
            if tab == 2, let c = target { practice(c) }
            bankNote = r.cached ? "离线目录 · 连接网络后才能开始练习。" : ""
        } catch { bankNote = "题库暂时无法更新，请下拉重试。" }
    }
    private func wall() async {
        let live = try? await api.read("exam-scopes?limit=100", Wall.self).items
        fallback = live?.isEmpty != false
        courses = Course.resolve(live, (try? bundled([Course].self, "Scopes")) ?? [])
    }
    func profile() async {
        account = try? await api.account()
        await stats()
    }
    func stats() async {
        statistics = account == nil ? nil : try? await api.read("practice/stats", Stats.self)
    }
    func openLibrary(_ text: String) {
        subject = ""
        kind = ""
        query = text
        tab = 1
    }
    func practice(_ c: Course) {
        let bank = banks.first { $0.name == c.bankName || $0.id == c.linked_practice_bank }
        mode = .random
        target = bank == nil && loading ? c : nil
        findBank = bank?.name ?? c.bankName
        tab = 2
        selected = bank
    }
}

struct Root: View {
    @Environment(Kit.self) var kit
    @AppStorage("last") var last = 2
    var body: some View {
        @Bindable var kit = kit
        VStack(spacing: 0) {
            TabView(selection: $kit.tab) {
                Tab("首页", systemImage: "house", value: 0) { Home().toolbar(.hidden, for: .tabBar) }
                Tab("资料库", systemImage: "books.vertical", value: 1) {
                    Library().toolbar(.hidden, for: .tabBar)
                }
                Tab("刷题", systemImage: "pencil.and.list.clipboard", value: 2) {
                    Practice().toolbar(.hidden, for: .tabBar)
                }
                Tab("范围墙", systemImage: "square.grid.2x2", value: 3) {
                    ExamWall().toolbar(.hidden, for: .tabBar)
                }
                Tab("我的", systemImage: "person", value: 4) { More().toolbar(.hidden, for: .tabBar) }
            }.clipped()
                .overlay(alignment: .bottom) {
                    if [1, 2, 3].contains(kit.tab) {
                        LinearGradient(
                            colors: [Color.paper.opacity(0), .paper, .paper], startPoint: .top,
                            endPoint: .bottom
                        )
                        .frame(height: 16).allowsHitTesting(false).accessibilityHidden(true)
                    }
                }
            StudyNavigation(selection: $kit.tab)
        }.background { Cotton().ignoresSafeArea() }
            .onChange(of: kit.tab) { _, t in if (1...3).contains(t) { last = t } }
            .sheet(item: $kit.extra) { e in
                SheetFrame(e == .log ? "主站更新日志" : "河大助手") {
                    if e == .log { Changelog() } else { Assistant() }
                }
            }
            .sheet(isPresented: $kit.showLogin) { SheetFrame("邮箱登录") { Login() } }
            .sheet(item: $kit.selected) { bank in SheetFrame("练习设置") { Setup(bank: bank) } }
            .fullScreenCover(item: $kit.active, onDismiss: { Task { await kit.stats() } }) { play in
                Quiz(play: play)
            }
            .fullScreenCover(item: $kit.preview) { m in Reader(material: m) }
            .task { await kit.startup() }
    }
}
