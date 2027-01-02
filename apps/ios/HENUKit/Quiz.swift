import SwiftUI

@MainActor @Observable final class Play: Identifiable {
    let bank: Bank, round: Round, mode: Mode
    var index = 0
    var results = [String: Verdict]()
    var choices = [String: Set<Int>]()
    var blanks = [String: [String]]()
    var keys = [String: String]()
    var favorites = Set<String>()
    var busy = false
    var note = ""
    var completed = false
    var current: Question { round.questions[index] }
    var verdict: Verdict? { results[current.id] }
    var visible: Verdict? { mode == .exam && !completed ? nil : verdict }
    var locked: Bool { keys[current.id] != nil }
    var inputs: [String] { blanks[current.id] ?? Array(repeating: "", count: current.slots) }
    var answer: Answer? { Answer.draft(current, choices[current.id] ?? [], inputs) }
    init(bank: Bank, round: Round, mode: Mode) {
        self.bank = bank
        self.round = round
        self.mode = mode
    }
    func submit(_ api: Gateway) async {
        await submit { route, data, key in try await api.read(route, Verdict.self, "POST", data, key: key) }
    }
    func submit(_ score: @MainActor (String, Data, String) async throws -> Verdict) async {
        struct Submission: Encodable {
            let question_id, question_version_id: String
            let answer: Answer
        }
        guard !busy, current.scorable, let answer, verdict == nil else { return }
        let q = current
        busy = true
        note = ""
        defer { busy = false }
        let key = keys[q.id] ?? UUID().uuidString
        keys[q.id] = key
        do {
            let body = try JSONEncoder().encode(
                Submission(question_id: q.id, question_version_id: q.question_version_id, answer: answer))
            let result = try await score("practice/sessions/\(round.session_id)/answers", body, key)
            guard result.matches(q) else { throw KitError.invalid }
            results[q.id] = result
        } catch { note = "尚未收到判分结果。已保留本次答案，请重试提交。" }
    }
    func move(_ delta: Int) {
        guard !busy else { return }
        if round.questions.indices.contains(index + delta) {
            index += delta
            note = ""
        }
    }
}
struct Quiz: View {
    @Environment(Kit.self) var kit
    @Environment(\.dismiss) var dismiss
    @Environment(\.kitReduce) var reduce
    @AppStorage("haptics") var haptics = true
    @Bindable var play: Play
    @State var ai = false
    @State var exit = false
    @State var expand = true
    @State var summary = false
    @State var writing = false
    @State var rating = 0
    @State var feedback = ""
    @FocusState var focus: Int?
    var q: Question { play.current }
    var star: Bool { play.favorites.contains(q.id) }
    var body: some View {
        VStack(spacing: 12) {
            HStack {
                Button("退出", systemImage: "xmark") { exit = true }.labelStyle(.iconOnly).frame(
                    width: 44, height: 44)
                Spacer()
                Text(play.bank.name).font(.subheadline.bold())
                Spacer()
                Button(star ? "取消收藏" : "收藏", systemImage: star ? "star.fill" : "star") { favorite() }
                    .labelStyle(.iconOnly).frame(width: 44, height: 44)
                    .symbolEffect(.bounce, options: .nonRepeating, value: star && !reduce).disabled(writing)
            }
            ProgressView(value: Double(play.index + 1), total: Double(play.round.questions.count)).tint(
                Color.signal)
            ScrollView {
                VStack(alignment: .leading, spacing: 13) {
                    HStack {
                        Text(String(format: "%02d / %02d", play.index + 1, play.round.questions.count)).mono(
                            16)
                        Spacer()
                        Text(q.label).font(.caption.bold()).foregroundStyle(Color.spice).padding(8)
                            .background(
                                Color.linen, in: RoundedRectangle(cornerRadius: 6, style: .continuous))
                    }
                    Text(q.chapter).note()
                    if let repeatNote = play.round.repeat_notice, !repeatNote.isEmpty {
                        Text(repeatNote).note()
                    }
                    RichText(q.stem).font(.title3.weight(.semibold))
                    if q.choices.isEmpty { inputs } else { options }
                    if !q.scorable { Text("本题仅可在本次练习中暂存，暂不支持正式判分。").note() }
                    Notice(play.note)
                    if let v = play.visible { result(v) }
                    if play.verdict != nil && play.visible == nil { Text("已提交，完成整组后显示结果。").note() }
                    Notice(feedback)
                }.frame(maxWidth: .infinity, alignment: .leading).padding(.bottom, 12)
            }.id(q.id).scrollDismissesKeyboard(.interactively)
                .simultaneousGesture(
                    DragGesture(minimumDistance: 45).onEnded { g in
                        if abs(g.translation.width) > 100 && abs(g.translation.height) < 45
                            && !q.content.contains("$")
                        {
                            move(g.translation.width < 0 ? 1 : -1)
                        }
                    })
            HStack {
                Spacer()
                Button("问 AI", systemImage: "sparkles") {
                    focus = nil
                    ai = true
                }.font(.headline).padding(13).background { Surface(radius: 10) }.buttonStyle(PlateStyle())
            }
            HStack {
                Button("上一题") { move(-1) }.buttonStyle(ActionStyle(primary: false)).disabled(
                    play.index == 0 || play.busy)
                if !q.scorable {
                    Button("暂存并继续") { next() }.buttonStyle(ActionStyle())
                } else if play.verdict == nil {
                    Button(play.busy ? "提交中…" : play.locked ? "重试提交" : "提交答案") {
                        focus = nil
                        Task { await play.submit(kit.api) }
                    }.buttonStyle(ActionStyle()).disabled(play.answer == nil || play.busy)
                } else {
                    Button(play.index == play.round.questions.count - 1 ? "查看小结" : "下一题 →") { next() }
                        .buttonStyle(ActionStyle())
                }
            }
        }.padding(.horizontal, 20).padding(.bottom, 10).background { Cotton().ignoresSafeArea() }
            .sensoryFeedback(trigger: play.results.count) { _, _ in
                guard haptics, let v = play.visible else { return nil }
                return v.correct ? .success : .error
            }
            .confirmationDialog("离开练习？已判分的答案会保留，未提交的输入将丢失。", isPresented: $exit, titleVisibility: .visible) {
                Button("离开练习", role: .destructive) { dismiss() }
                Button("继续答题", role: .cancel) {}
            }
            .sheet(isPresented: $ai) {
                SheetFrame("问 AI") { Tutor(play: play) }.presentationDetents([.fraction(0.72), .large])
                    .presentationDragIndicator(.visible)
            }
            .sheet(isPresented: $summary) { SheetFrame("练习小结") { recap } }
            .task {
                if kit.screen == "askai" { ai = true }
                if kit.account != nil,
                    let rows = try? await kit.api.read(
                        "practice/banks/\(play.bank.id)/favorites", [Favorite].self)
                {
                    play.favorites = Set(rows.map(\.question_id))
                }
            }
    }
    var inputs: some View {
        ForEach(0..<q.slots, id: \.self) { i in
            VStack(alignment: .leading, spacing: 6) {
                Text(q.type == "blank" ? "第 \(i+1) 空" : "你的回答").mono()
                TextField(
                    "输入答案",
                    text: Binding(
                        get: { play.inputs.indices.contains(i) ? play.inputs[i] : "" },
                        set: { v in
                            var fields = play.inputs
                            guard fields.indices.contains(i) else { return }
                            let parts = v.components(separatedBy: CharacterSet(charactersIn: ";；\n"))
                            if fields.count > 1 && parts.count > 1 {
                                for (j, s) in parts.prefix(fields.count - i).enumerated() {
                                    fields[i + j] = s.trim
                                }
                            } else {
                                fields[i] = v
                            }
                            play.blanks[q.id] = fields
                        }), axis: .vertical
                ).autocorrectionDisabled().textInputAutocapitalization(.never).focused($focus, equals: i)
                    .disabled(play.locked).tile()
                if let slots = play.visible?.blank_results, slots.indices.contains(i) {
                    Text(slots[i].correct ? "✓ 正确" : "✕ 参考答案  " + slots[i].expected_value).font(.subheadline)
                        .foregroundStyle(slots[i].correct ? Color.success : Color.spice)
                }
            }
        }
    }
    var options: some View {
        ForEach(Array(q.choices.enumerated()), id: \.offset) { i, option in
            let selected = play.choices[q.id]?.contains(i) == true
            Button {
                var set = play.choices[q.id] ?? []
                if q.type == "multi" { if !set.insert(i).inserted { set.remove(i) } } else { set = [i] }
                play.choices[q.id] = set
            } label: {
                HStack(spacing: 14) {
                    Text(Answer.letter(i)).mono(16).foregroundStyle(selected ? Color.paper : Color.spice)
                    RichText(option)
                    Spacer(minLength: 0)
                    if selected { Image(systemName: "checkmark") }
                }.tile(selected ? .ink : .card).foregroundStyle(selected ? Color.paper : Color.ink)
            }.buttonStyle(.plain).disabled(play.locked)
        }
    }
    func result(_ v: Verdict) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            Label(v.correct ? "回答正确" : "回答有误", systemImage: v.correct ? "checkmark.circle" : "xmark.circle")
                .foregroundStyle(v.correct ? Color.success : Color.spice).font(.headline)
            if let answer = v.expected_answer { RichText("参考答案  " + answer.label) }
            DisclosureGroup("查看解析", isExpanded: $expand) {
                RichText(v.analysis.trim.isEmpty ? "本题暂无解析。" : v.analysis).padding(.vertical, 10)
            }
            Rule()
            HStack {
                Text("题库难度").font(.subheadline.bold())
                Spacer()
                ForEach(1...3, id: \.self) { n in
                    Button {
                        rate(n)
                    } label: {
                        Image(systemName: n <= rating ? "star.fill" : "star").frame(width: 44, height: 44)
                    }.accessibilityLabel(["简单", "适中", "困难"][n - 1]).disabled(writing)
                }
            }
        }.tile()
    }
    @ViewBuilder var recap: some View {
        Heading("\(play.results.values.filter(\.correct).count) / \(play.results.count)", "答对题数")
        Button("结束练习") {
            summary = false
            kit.active = nil
        }.buttonStyle(ActionStyle())
        ForEach(Array(play.round.questions.enumerated()), id: \.element.id) { i, item in
            Button {
                play.index = i
                summary = false
            } label: {
                HStack {
                    Text("第 \(i+1) 题")
                    Spacer()
                    Text(!item.scorable ? "暂存" : play.results[item.id]?.correct == true ? "正确" : "查看解析 →")
                }.tile()
            }
        }
    }
    func next() {
        if play.index < play.round.questions.count - 1 {
            move(1)
        } else if let index = play.round.questions.firstIndex(where: {
            $0.scorable && play.results[$0.id] == nil
        }) {
            move(index - play.index)
        } else {
            play.completed = true
            summary = true
        }
    }
    func move(_ delta: Int) {
        focus = nil
        feedback = ""
        withAnimation(reduce ? nil : .snappy) { play.move(delta) }
    }
    func favorite() {
        guard kit.account != nil else {
            feedback = "请先在「我的」登录，再收藏题目。"
            return
        }
        let id = q.id
        let remove = star
        writing = true
        Task {
            defer { writing = false }
            do {
                _ = try await kit.api.bytes(
                    "practice/banks/\(play.bank.id)/favorites/\(id)", remove ? "DELETE" : "PUT",
                    Data("{}".utf8), key: UUID().uuidString)
                if remove { play.favorites.remove(id) } else { play.favorites.insert(id) }
                feedback = ""
            } catch { feedback = "收藏未确认，请稍后重试。" }
        }
    }
    func rate(_ value: Int) {
        guard kit.account != nil else {
            feedback = "请先登录再评价题库。"
            return
        }
        writing = true
        Task {
            defer { writing = false }
            do {
                _ = try await kit.api.bytes(
                    "practice/banks/\(play.bank.id)/difficulty-rating", "PUT",
                    try JSONEncoder().encode(["rating": value]), key: UUID().uuidString)
                rating = value
                feedback = "已记录难度评价。"
            } catch { feedback = "未能保存评价，请完成一组练习或累计作答 10 次后再试。" }
        }
    }
}
