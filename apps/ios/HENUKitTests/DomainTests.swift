import Foundation
import Testing

@testable import HENUKit

@Test func catalogContract() throws {
    let raw =
        #"{"banks":[{"bank_id":"b","bank_version_id":"v","name":"数字逻辑","available":true,"question_count":60,"chapters":[]}]}"#
    let catalog = try JSONDecoder().decode(Catalog.self, from: Data(raw.utf8))
    #expect(catalog.banks.first?.bank_version_id == "v")
    #expect(catalog.total == 60)
}

@Test func scopeFallbackAndRouting() throws {
    let local = try bundled([Course].self, "Scopes")
    #expect(local.count == 6)
    #expect(Course.resolve([], local).count == 6)
    #expect(Course.resolve(nil, local).first?.subject == "数据结构")
    #expect(Course.resolve([local[4]], local).map(\.bankName) == ["马克思主义基本原理"])
    #expect(try bundled([HENUKit.Issue].self, "Issues").first?.issue == "NO.07")
}

@Test(arguments: [
    "13812345678", "x@henu.edu.cn", "QQ群：123456", "QQ号 321654", "微信号 abc123", "wxid_test123",
    "41010120010203321X", "1234567890", "群号 12345",
])
func preventDisclosure(_ sample: String) {
    #expect(Privacy.contains("请联系" + sample))
    #expect(!Privacy.contains("满分 100，前 6 章"))
}

@Test func streamUsesContentAndRejectsErrors() throws {
    var s = Events()
    #expect(try s.read("event: meta") == nil)
    #expect(try s.read(#"data: {"mode":"hint"}"#) == nil)
    _ = try s.read("event: delta")
    #expect(try s.read(#"data: {"content":"先看分母"}"#) == "先看分母")
    #expect(!s.finished)
    #expect(try s.read("data: [DONE]") == nil)
    #expect(s.finished)
    _ = try s.read("event: error")
    #expect(throws: KitError.self) { try s.read(#"data: {"error":"failed"}"#) }
}

@Test func preserveSlotsAndServerVerdict() throws {
    let q = try JSONDecoder().decode(
        Question.self,
        from: Data(
            #"{"question_id":"q","question_version_id":"v","type":"blank","content":"【填空1】与【填空2】","chapter":"函数"}"#
                .utf8))
    #expect(q.slots == 2)
    #expect(Answer.draft(q, [], ["x", ""]) == .texts(["x", ""]))
    let grade = try JSONDecoder().decode(
        Verdict.self,
        from: Data(
            #"{"question_id":"q","question_version_id":"v","correct":false,"analysis":"说明","expected_answer":["x","2"],"blank_results":[{"index":1,"correct":true,"expected_value":"x"},{"index":2,"correct":false,"expected_value":"2"}]}"#
                .utf8))
    #expect(grade.matches(q))
    #expect(grade.blank_results?.map(\.correct) == [true, false])
    #expect(!grade.correct)
}
@Test func answerWireTypes() throws {
    for (answer, wire) in [
        (Answer.index(0), "0"), (.indexes([0, 2]), "[0,2]"), (.judge(false), "false"),
        (.texts(["a", "b"]), "[\"a\",\"b\"]"), (.text("42"), "\"42\""),
    ] {
        #expect(String(decoding: try JSONEncoder().encode(answer), as: UTF8.self) == wire)
    }
}

@Test func mathLayout() {
    let tree = Formula.parse(#"$$\frac{x_1^2}{\sqrt{\alpha}}+\sum \int$$"#)
    #expect(tree.plain == "(x₍1₎^(2))/(√(α))+∑∫")
    #expect(!Formula.parse(#"$\beta_{3}$"#).plain.contains("$"))
}

@Test func publicCacheKeepsLastGoodResponse() async throws {
    let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    defer { try? FileManager.default.removeItem(at: root) }
    let disk = Shelf(root: root)
    let live = try await disk.load(Catalog.self, key: "catalog") { Data(#"{"banks":[]}"#.utf8) }
    #expect(!live.cached)
    let corrupt = try await disk.load(Catalog.self, key: "catalog") { Data("oops".utf8) }
    #expect(corrupt.cached)
    let saved = try await disk.load(Catalog.self, key: "catalog") { throw URLError(.notConnectedToInternet) }
    #expect(saved.cached && saved.value.total == 0)
}

@Test func contributorsCombineOnlyNamedAliases() throws {
    let json =
        #"{"contributors":[{"display_name":"Coder-Taylor","count":2,"is_anonymous":false},{"display_name":"陈梓俊","count":3,"is_anonymous":false},{"display_name":"匿名","count":1,"is_anonymous":true},{"display_name":"匿名","count":1,"is_anonymous":true}]}"#
    let board = try JSONDecoder().decode(Board.self, from: Data(json.utf8))
    #expect(board.rows.map(\.count) == [5, 1, 1])
    #expect(board.rows.first?.name == "程芷嘉")
}

@Test func emailAndSessionBoundary() {
    #expect(Account.email(" A+2 ") == "a+2@henu.edu.cn")
    #expect(Account.email("a@other.com") == nil)
    #expect(Account.email("a@henu.edu.cn@henu.edu.cn") == nil)
    #expect(Account.email("a@henu.edu.cn") == "a@henu.edu.cn")
    #expect(!Gateway.trusted(URL(string: "https://henukit.cn.other.org")!))
    #expect(!Gateway.trusted(URL(string: "http://henukit.cn")!))
}

@Test func probabilityNotation() {
    #expect(Formula.parse(#"\overline{AB}\cup C"#).plain == "A̅B̅∪C")
    #expect(Formula.parse(#"\binom{3}{2}"#).plain == "(3 choose 2)")
}

@Test func piecewiseAndLegacyHint() {
    let math = Formula.parse(#"f(x)=\begin{cases}x^2,&x>0\\0,&\text{其他}\end{cases}"#)
    #expect(math.plain == "f(x)={x^(2), x>0；0, 其他}")
    #expect(Question.stem("请填写【填空1】和【填空2】。\n请按空格编号顺序作答，各答案之间用英文分号 (;) 分隔。", slots: 2) == "请填写【填空1】和【填空2】。")
    #expect(Question.stem("请使用分号编写代码。", slots: 2) == "请使用分号编写代码。")
}

@Test func assistantMarkdownWithMath() {
    let line = InlineText("1. **求 $f_X(x)$ 的边际密度**")
    #expect(line.items.map(\.text).joined() == "1. 求 f_X(x) 的边际密度")
    #expect(line.items.filter(\.math).map(\.text) == ["f_X(x)"])
    #expect(line.items.last?.bold == true)
}

@Test func probabilityMatrixAndTable() {
    let math = Formula.parse(#"X\sim\begin{pmatrix}-1&0&1\\1/4&1/2&1/4\end{pmatrix}"#)
    #expect(math.plain == "X∼(-1,0,1；1/4,1/2,1/4)")
    #expect(Formula.parse(#"X_2\backslash X_1"#).plain == "X₍2₎∖X₍1₎")
    #expect(StudyTable.cells("| :---: | :---: |") == [])
    #expect(StudyTable.cells("| 0 | a | b |") == ["0", "a", "b"])
}

@MainActor @Test func onlyMatchingVerdictsCountAndRetriesReuseKey() async throws {
    let round = try JSONDecoder().decode(
        Round.self,
        from: Data(
            #"{"session_id":"s","bank_id":"b","bank_version_id":"v","questions":[{"question_id":"q","question_version_id":"v","type":"judge","content":"命题","chapter":"一"}]}"#
                .utf8))
    let bank = Bank(
        bank_id: "b", bank_version_id: "v", name: "逻辑", available: true, question_count: 1, chapters: [])
    let play = Play(bank: bank, round: round, mode: .exam)
    play.choices["q"] = [1]
    var observed = [String]()
    await play.submit { path, data, key in
        observed.append(key)
        #expect(path == "practice/sessions/s/answers")
        let payload = try JSONSerialization.jsonObject(with: data) as? [String: Any]
        #expect(payload?["answer"] as? Bool == false)
        return Verdict(
            question_id: "q", question_version_id: "stale", analysis: "", correct: true, blank_results: nil,
            expected_answer: .judge(false))
    }
    #expect(play.locked && play.results.isEmpty)
    await play.submit { _, _, key in
        observed.append(key)
        return Verdict(
            question_id: "q", question_version_id: "v", analysis: "", correct: false, blank_results: nil,
            expected_answer: .judge(true))
    }
    #expect(observed.count == 2 && observed[0] == observed[1])
    #expect(play.visible == nil)
    play.completed = true
    #expect(play.visible?.correct == false)
}

@Test func bareEquationsAreNotCode() {
    #expect(Formula.normalize("X = (X_1 + X_2)^2") == "$X = (X_1 + X_2)^2$")
    #expect(Formula.normalize("int x_2 = 5;") == "int x_2 = 5;")
    #expect(Formula.normalize("$$x^2$$") == "$x^2$")
}

@Test func probabilityEventBraces() {
    #expect(Formula.parse(#"P\left\{X\le Y\right\}"#).plain == "P{X≤Y}")
}

@Test func pdfCacheOnlyStoresPDFAndCanBeCleared() async throws {
    let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    defer { try? FileManager.default.removeItem(at: root) }
    try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    let disk = Shelf(root: root)
    let id = UUID().uuidString
    let incoming = root.appendingPathComponent("input")
    try Data("<html>".utf8).write(to: incoming)
    await #expect(throws: KitError.self) { try await disk.pdf(id) { incoming } }
    #expect(await disk.size() == 0)
    try Data("%PDF-1.7".utf8).write(to: incoming)
    let local = try await disk.pdf(id) { incoming }
    let offline = try await disk.pdf(id) { throw URLError(.notConnectedToInternet) }
    #expect(offline == local)
    #expect(await disk.size() == 8)
    try await disk.clear()
    #expect(await disk.saved(id) == nil)
}

@Test func strictUnansweredMode() throws {
    let bank = Bank(
        bank_id: "b", bank_version_id: "v", name: "测试", available: true, question_count: 18, chapters: [])
    let strict = Mode.unanswered.sessionFields(bank, chapter: "ignored", count: 10)
    #expect(strict["unanswered_only"] as? Bool == true)
    #expect(strict["mode"] as? String == "random")
    #expect(strict["chapter_id"] == nil)
    #expect(Mode.unanswered.requiresLogin)
    #expect(Mode.random.sessionFields(bank, chapter: nil, count: 10)["unanswered_only"] == nil)
    #expect(Mode.chapter.sessionFields(bank, chapter: "c", count: 2)["chapter_id"] as? String == "c")
    #expect(Gateway.noUnanswered(409, Data(#"{"error":"no_unanswered_questions"}"#.utf8)))
    #expect(!Gateway.noUnanswered(409, Data(#"{"error":"version_conflict"}"#.utf8)))
}

@Test func collegeWallAndSchedule() throws {
    let courses = try bundled([Course].self, "Scopes")
    let groups = College.groups(courses)
    #expect(groups.filter { !$0.courses.isEmpty }.map { $0.courses.count } == [4, 2])
    #expect(groups.first { $0.id == "人工智能学院" }?.courses.isEmpty == true)
    let probability = ExamTime.forCourse("probability-statistics-a", term: "2026-winter")
    #expect(probability.map(\.date) == ["2027-01-10", "2027-01-05"])
    #expect(probability.map(\.department) == ["软件学院", "数学与统计学院"])
    #expect(ExamTime.forCourse("data-structures", term: "2027-spring").isEmpty)
}

@Test func printCountsGroupEvenFourDigits() {
    #expect(636.printed == "636")
    #expect(5465.printed == "5,465")
    #expect(1_234_567.printed == "1,234,567")
    #expect(0.printed == "0")
}

@Test func wireDepthControlsInkAndStroke() {
    let far = WireDepth(z: -1)
    let middle = WireDepth(z: 0)
    let near = WireDepth(z: 1)
    #expect(far.opacity < middle.opacity && middle.opacity < near.opacity)
    #expect(far.width < middle.width && middle.width < near.width)
    #expect(WireDepth(z: 2).opacity <= 1)
    #expect(WireDepth(z: -2).width > 0)
}

@Test func paperGrainIsStaticAndBalanced() {
    let bytes = PaperGrain.makePixels(side: 128)
    #expect(bytes.count == 128 * 128)
    #expect(bytes == PaperGrain.makePixels(side: 128))
    #expect(Set(bytes).count > 180)
    let mean = bytes.reduce(0) { $0 + Int($1) } / bytes.count
    #expect((121...134).contains(mean))
}

@Test func scoreRulerHighlightsLargestShare() {
    let scale = ScoreScale([10, 50, 20, 20])
    #expect(scale.share(50) == 0.5)
    #expect(scale.highlights(50))
    #expect(!scale.highlights(10))
    #expect(ScoreScale([0, -1]).share(0) == 0)
    #expect(!ScoreScale([0]).highlights(0))
}

@Test func verificationLightsDoNotOverstateCoverage() throws {
    let courses = try bundled([Course].self, "Scopes")
    let software = try #require(College.groups(courses).first { $0.id == "软件学院" })
    #expect(software.verifiedCount == 1)
    #expect(!software.fullyVerified)
    #expect(College(id: "全核实", courses: courses.filter { $0.status == "verified" }).fullyVerified)
    #expect(!College(id: "空", courses: []).fullyVerified)
}
