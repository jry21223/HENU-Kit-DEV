import SwiftUI

enum Mode: String, CaseIterable {
    case sequential = "顺序练习"
    case chapter = "章节新题优先"
    case random = "随机新题优先"
    case exam = "模拟测验"
    case wrong = "错题重练"
    case favorites = "收藏夹"
    case difficult = "挑战难题"
    var personal: Bool { self == .wrong || self == .favorites }
    var explanation: String {
        switch self {
        case .sequential: "按题库章节顺序排列，同章保留本组出题顺序。"
        case .chapter: "先抽取所选章节尚未作答的题。"
        case .random: "先抽取未答题目，不足时加入已答题。"
        case .exam: "逐题提交，完成整组后统一查看成绩和解析。"
        case .wrong: "从当前题库匹配仍可练习的错题。"
        case .favorites: "从你收藏的可用题目中开始练习。"
        case .difficult: "优先练习历史答错率较高的题。"
        }
    }
}

extension Kit {
    func reviews(_ bank: Bank, _ mode: Mode, offset: Int = 0) async throws -> ReviewList {
        let source = mode == .wrong ? "wrong" : "favorites"
        return try await api.read(
            "practice/review-questions?source=\(source)&bank_id=\(bank.id)&limit=50&offset=\(offset)",
            ReviewList.self)
    }
    func start(_ bank: Bank, _ mode: Mode, _ chapter: String?, _ count: Int, _ key: String) async throws
        -> Play
    {
        var route = "practice/sessions"
        var request = [String: Any]()
        var wrong = Set<String>()
        if mode == .wrong {
            var offset = 0
            repeat {
                let page = try await reviews(bank, mode, offset: offset)
                wrong.formUnion(page.items.map(\.id))
                guard let next = page.next_offset, next > offset else { break }
                offset = next
            } while wrong.count < bank.question_count
            guard !wrong.isEmpty else { throw EmptyPractice() }
        }
        if mode == .favorites {
            route = "practice/banks/\(bank.id)/favorites/practice-sessions"
        } else {
            request = [
                "bank_id": bank.id, "bank_version_id": bank.bank_version_id,
                "mode": mode == .chapter ? "chapter" : mode == .difficult ? "difficult" : "random",
                "question_count": mode == .wrong ? min(500, bank.question_count) : count,
            ]
            if mode == .chapter, let chapter { request["chapter_id"] = chapter }
        }
        var round = try await api.read(
            route, Round.self, "POST",
            try JSONSerialization.data(withJSONObject: request, options: .sortedKeys), key: key)
        guard round.bank_id == bank.id, round.bank_version_id == bank.bank_version_id else {
            throw KitError.invalid
        }
        if mode == .wrong { round.questions.removeAll { !wrong.contains($0.id) } }
        if mode == .sequential {
            let names = bank.chapters.map(\.id)
            round.questions.sort {
                (names.firstIndex(of: $0.chapter_id ?? "") ?? Int.max)
                    < (names.firstIndex(of: $1.chapter_id ?? "") ?? Int.max)
            }
        }
        round.questions = Array(round.questions.prefix(count))
        guard !round.questions.isEmpty else { throw EmptyPractice() }
        return Play(bank: bank, round: round, mode: mode)
    }
}
struct EmptyPractice: LocalizedError { var errorDescription: String? { "暂无可练习的题目，请换一个模式。" } }

struct Practice: View {
    @Environment(Kit.self) var kit
    @State var board = false
    @State var stats = false
    var mastery: Double? {
        guard let m = kit.statistics?.mastery, !m.isEmpty else { return nil }
        return Double(m.reduce(0) { $0 + $1.correct_questions })
            / Double(max(m.reduce(0) { $0 + $1.total_questions }, 1))
    }
    var body: some View {
        @Bindable var kit = kit
        let list = kit.banks.filter {
            kit.findBank.trim.isEmpty || $0.name.localizedCaseInsensitiveContains(kit.findBank.trim)
        }
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 12) {
                Heading("在线刷题", "02   /   PRACTICE")
                Rule(heavy: true)
                HStack(spacing: 0) {
                    VStack(alignment: .leading, spacing: 8) {
                        Text("已练题库掌握度").note()
                        Text(mastery.map { Int($0 * 100).description + "%" } ?? "— %").mono(38)
                        Button(kit.account == nil ? "登录查看 →" : "学习统计 →") {
                            if kit.account == nil { kit.showLogin = true } else { stats = true }
                        }.font(.subheadline.bold()).frame(minHeight: 44)
                    }.fixedSize()
                    Mesh(globe: true, mastery: mastery ?? 0).frame(maxWidth: .infinity).frame(height: 180)
                }.padding(.leading, 16).background(Color.linen)
                HStack {
                    Button("刷题榜", systemImage: "trophy") { board = true }
                    Spacer()
                    Button("错题本", systemImage: "bookmark") {
                        kit.selected = list.first
                        mode = .wrong
                    }
                    Spacer()
                    Button("收藏夹", systemImage: "star") {
                        kit.selected = list.first
                        mode = .favorites
                    }
                }.font(.subheadline.bold()).frame(minHeight: 44)
                Search(text: $kit.findBank, hint: "搜索题库")
                Notice(kit.bankNote)
                HStack {
                    Text("题库目录").font(.headline)
                    Spacer()
                    Text("\(list.count) 科").mono()
                }
                if list.isEmpty {
                    if kit.loading { ProgressView() } else { Text("没有匹配的题库，请更换关键词或下拉刷新。").note() }
                }
                ForEach(Array(list.enumerated()), id: \.element.id) { i, bank in
                    Button {
                        mode = .random
                        kit.selected = bank
                    } label: {
                        HStack(spacing: 14) {
                            Text(String(format: "%02d", i + 1)).mono().foregroundStyle(Color.spice)
                            VStack(alignment: .leading, spacing: 7) {
                                Text(bank.name).font(.headline)
                                Text("\(bank.question_count) 题   /   \(bank.chapters.count) 章").mono()
                                    .foregroundStyle(Color.ash)
                            }
                            Spacer()
                            Image(systemName: "arrow.up.right")
                        }.tile()
                    }.buttonStyle(.plain).arrive(i)
                }
            }.padding(20)
        }.background(Color.paper).scrollDismissesKeyboard(.interactively).refreshable { await kit.refresh() }
            .sheet(isPresented: $board) { SheetFrame("刷题榜") { RankingView() } }
            .sheet(isPresented: $stats) { SheetFrame("学习统计") { Statistics() } }
    }
    var mode: Mode {
        get { kit.mode }
        nonmutating set { kit.mode = newValue }
    }
}
struct RankingView: View {
    @Environment(Kit.self) var kit
    @State var period = "weekly"
    @State var items = [Rankings.Row]()
    @State var note = ""
    var body: some View {
        Strip(pairs: [("weekly", "本周"), ("lifetime", "总榜")], selection: $period)
        Notice(note)
        if items.isEmpty && note.isEmpty { ProgressView() }
        ForEach(Array(items.enumerated()), id: \.offset) { _, row in
            HStack {
                Text(String(format: "%02d", row.rank)).mono(16).foregroundStyle(Color.spice)
                Text(row.nickname)
                Spacer()
                Text("答对 \(row.correct_answer_count) 题").note()
            }
            Rule()
        }
        Color.clear.frame(height: 1).task(id: period) {
            items = []
            note = ""
            do {
                let data = try await kit.api.read("rankings/overall?period=" + period, Rankings.self)
                try Task.checkCancellation()
                items = data.entries
                if items.isEmpty { note = "暂无排名。" }
            } catch { if !Task.isCancelled { note = "排名加载失败，请稍后重试。" } }
        }
    }
}
struct Statistics: View {
    @Environment(Kit.self) var kit
    var body: some View {
        if let s = kit.statistics {
            Heading("\(s.accuracy.formatted())%", "答题正确率")
            Text("共作答 \(s.total_answers) 题，答对 \(s.correct_answers) 题，连续练习 \(s.streak_days) 天。")
            Rule(heavy: true)
            Text("掌握度按至少答对过一次的题目占比计算。").note()
            ForEach(s.mastery, id: \.bank_id) { m in
                LabeledContent(m.label, value: "\(m.correct_questions) / \(m.total_questions)")
                ProgressView(value: min(max(m.value, 0), 100), total: 100)
            }
        } else {
            Text("暂无学习统计，请检查登录状态后再试。").note()
        }
    }
}
struct Setup: View {
    @Environment(Kit.self) var kit
    @Environment(\.dismiss) var dismiss
    let bank: Bank
    @Namespace private var selectedMode
    @Environment(\.kitReduce) private var reduce
    @State var chapter = ""
    @State var count = 10
    @State var busy = false
    @State var note = ""
    @State var key = UUID().uuidString
    @State var reviews = [Question]()
    @State var offset: Int?
    @State var chosen = ""
    private var current: Bank { kit.banks.first { $0.id == chosen } ?? bank }
    var body: some View {
        @Bindable var kit = kit
        Heading(current.name, "共 \(current.question_count) 题")
        if kit.mode.personal {
            Picker("切换题库", selection: $chosen) { ForEach(kit.banks) { Text($0.name).tag($0.id) } }.disabled(
                busy
            ).onAppear { if chosen.isEmpty { chosen = bank.id } }
        }
        LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible())], spacing: 8) {
            ForEach(Mode.allCases, id: \.self) { option in
                let picked = kit.mode == option
                Button {
                    withAnimation(reduce ? nil : .snappy) { kit.mode = option }
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: picked ? "checkmark.circle.fill" : "circle")
                            .foregroundStyle(picked ? Color.signal : Color.ash)
                        Text(option.rawValue).font(.subheadline.bold()).fixedSize(
                            horizontal: false, vertical: true)
                        Spacer(minLength: 0)
                    }.padding(.horizontal, 10).frame(maxWidth: .infinity, minHeight: 48)
                        .foregroundStyle(picked ? Color.paper : Color.ink)
                        .background {
                            if picked {
                                Rectangle().fill(Color.ink).matchedGeometryEffect(
                                    id: "mode", in: selectedMode)
                            } else {
                                Rectangle().fill(Color.linen)
                            }
                        }
                }.buttonStyle(.plain).accessibilityAddTraits(picked ? .isSelected : [])
            }
        }.disabled(busy)
        Text(kit.mode.explanation).note()
        if kit.mode == .chapter {
            Picker("章节", selection: $chapter) {
                Text("请选择章节").tag("")
                ForEach(current.chapters) { Text($0.name).tag($0.id) }
            }.disabled(busy)
        }
        Stepper("练习 \(count) 题", value: $count, in: 1...max(1, min(current.question_count, 500))).disabled(
            busy)
        Notice(note)
        if kit.mode.personal && kit.account == nil {
            Button("登录后查看") {
                dismiss()
                Task {
                    try? await Task.sleep(for: .milliseconds(400))
                    kit.showLogin = true
                }
            }.buttonStyle(ActionStyle())
        } else {
            Button(busy ? "正在组题…" : "开始练习 →") { begin() }.buttonStyle(ActionStyle()).disabled(
                busy || (kit.mode == .chapter && chapter.isEmpty)
            ).interactiveDismissDisabled(busy)
        }
        if kit.mode.personal {
            ForEach(reviews) { q in
                DisclosureGroup {
                    RichText("参考答案  " + (q.answer?.label ?? "未提供"))
                    RichText(q.analysis ?? "")
                } label: {
                    RichText(q.content)
                }.tile()
            }
            if let offset { Button("查看更多") { Task { await load(offset) } } }
        }
        Color.clear.frame(height: 1).task(id: current.id + kit.mode.rawValue) {
            reviews = []
            note = ""
            offset = nil
            key = UUID().uuidString
            chapter = ""
            count = min(count, current.question_count)
            if kit.mode.personal && kit.account != nil { await load(0) }
        }.onChange(of: chapter) { key = UUID().uuidString }.onChange(of: count) { key = UUID().uuidString }
    }
    func load(_ n: Int) async {
        do {
            let page = try await kit.reviews(current, kit.mode, offset: n)
            try Task.checkCancellation()
            reviews += page.items
            offset = page.next_offset
            if reviews.isEmpty { note = "本题库暂无记录。" }
        } catch { if !Task.isCancelled { note = "无法读取记录，请检查登录状态后重试。" } }
    }
    func begin() {
        busy = true
        note = ""
        Task {
            defer { busy = false }
            do {
                let play = try await kit.start(current, kit.mode, chapter, count, key)
                dismiss()
                try await Task.sleep(for: .milliseconds(420))
                kit.active = play
            } catch { note = (error as? LocalizedError)?.errorDescription ?? "组题失败，请检查网络后重试。" }
        }
    }
}
