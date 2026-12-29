import Foundation

struct Payload<T: Decodable & Sendable>: Decodable, Sendable { let data: T }
struct Catalog: Decodable {
    let banks: [Bank]
    var total: Int { banks.reduce(0) { $0 + $1.question_count } }
}
struct Bank: Decodable, Identifiable {
    struct Chapter: Decodable, Identifiable { let id, name: String }
    let bank_id, bank_version_id, name: String
    let available: Bool
    let question_count: Int
    let chapters: [Chapter]
    var id: String { bank_id }
}

func bundled<T: Decodable>(_ type: T.Type, _ name: String) throws -> T {
    guard let url = Bundle.main.url(forResource: name, withExtension: "json") else {
        throw CocoaError(.fileNoSuchFile)
    }
    return try JSONDecoder().decode(type, from: Data(contentsOf: url))
}

struct Issue: Decodable {
    struct Entry: Decodable { let kind, text: String }
    let issue, date, label, title, summary: String
    let stats: [String]
    let items: [Entry]
}
struct Wall: Decodable { let items: [Course] }
struct Course: Decodable, Identifiable {
    struct Score: Decodable {
        let type: String
        let detail, note: String?
        let points: Double
        let approximate: Bool?
    }
    let slug, course_name, term, college, status, summary, updated_at: String
    let question_types: [Score]?
    let score_note, linked_library_subject, linked_practice_bank, term_label: String?
    let key_chapters, high_freq_points, excluded_topics, study_tips, discrepancy_notes: [String]?
    var id: String { term + slug }
    var subject: String { linked_library_subject ?? course_name }
    var bankName: String { slug == "marxism-principles" ? "马克思主义基本原理" : course_name }
    var season: String {
        term_label
            ?? term.replacingOccurrences(of: "-winter", with: " 冬").replacingOccurrences(
                of: "-spring", with: " 春")
    }
    var verification: String { status == "verified" ? "已核实" : status == "updating" ? "征集中" : "待复核" }
    static func resolve(_ live: [Course]?, _ fallback: [Course]) -> [Course] {
        guard let live, !live.isEmpty else { return fallback }
        return live
    }
}

enum Privacy {
    static let patterns = [
        #"(?<!\d)1[3-9]\d{9}(?!\d)"#, #"[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}"#,
        #"(?:qq\s*群?号?|扣扣\s*群?号?|群号)\s*[:：#]?\s*\d{5,12}"#,
        #"(?:微信|wxid|wechat|v信|vx|wx)\s*(?:号|id)?\s*[:：#_ -]?\s*[a-z0-9][a-z0-9_-]{5,19}"#,
        #"(?<!\d)[1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dx](?![\dx])"#,
        #"(?<!\d)\d{10}(?!\d)"#,
    ]
    static func contains(_ text: String) -> Bool {
        patterns.contains { text.range(of: $0, options: [.regularExpression, .caseInsensitive]) != nil }
    }
}

enum KitError: LocalizedError {
    case invalid, login, limited, unavailable, stream, storage
    var errorDescription: String? {
        switch self {
        case .invalid: "收到的内容不完整，请刷新重试。"
        case .login: "请先在「我的」登录，再试一次。"
        case .limited: "操作过于频繁，请稍后重试。"
        case .unavailable: "服务暂不可用，请稍后重试。"
        case .stream: "回答中断，请重试或复制提示词。"
        case .storage: "无法安全保存登录，请解锁设备后重试。"
        }
    }
}
struct Events {
    private var event = ""
    private(set) var finished = false
    private struct Chunk: Decodable { let content: String? }
    mutating func read(_ line: String) throws -> String? {
        if line.isEmpty {
            event = ""
            return nil
        }
        if line.hasPrefix("event:") {
            event = String(line.dropFirst(6)).trim
            return nil
        }
        guard line.hasPrefix("data:") else { return nil }
        let json = String(line.dropFirst(5)).trim
        if event == "error" { throw KitError.stream }
        if event == "done" || json == "[DONE]" {
            finished = true
            return nil
        }
        if event == "meta" || json.isEmpty { return nil }
        return try JSONDecoder().decode(Chunk.self, from: Data(json.utf8)).content
    }
}
extension String {
    var trim: String { trimmingCharacters(in: .whitespacesAndNewlines) }
}

struct College: Identifiable {
    var verifiedCount: Int { courses.filter { $0.status == "verified" }.count }
    var fullyVerified: Bool { !courses.isEmpty && verifiedCount == courses.count }
    let id: String
    let courses: [Course]
    // Use Portal's submission suggestions for the empty invitations.
    static func groups(_ courses: [Course]) -> [College] {
        let grouped = Dictionary(grouping: courses, by: \.college)
        let known = ["软件学院", "公共基础课", "计算机与信息工程学院", "人工智能学院", "数学与统计学院", "其他学院"]
        let names = known + grouped.keys.filter { !known.contains($0) }.sorted()
        return names.map { College(id: $0, courses: grouped[$0] ?? []) }
    }
}

struct ExamTime: Decodable {
    let scopeSlug, date, timeRange, department, status: String
    let audience, campus: String?
    let isPrimaryCardBadge: Bool
    static let schedule = (try? bundled([ExamTime].self, "ExamTimes")) ?? []
    static func forCourse(_ slug: String, term: String) -> [ExamTime] {
        guard term == "2026-winter" else { return [] }
        return schedule.filter { $0.scopeSlug == slug }.sorted {
            $0.isPrimaryCardBadge && !$1.isPrimaryCardBadge
        }
    }
    var day: String { String(date.suffix(5)).replacingOccurrences(of: "-", with: "/") }
    var audienceLabel: String {
        [department, audience, campus, status == "public_pending" ? "公开汇总，待核实" : nil].compactMap { $0 }
            .joined(separator: " · ")
    }
}
extension Course {
    var times: [ExamTime] { ExamTime.forCourse(slug, term: term) }
    var examSummary: String {
        if times.count > 1 { return times.map(\.day).joined(separator: "、") + " · 分院排考" }
        guard let t = times.first else { return season + " · 时间待定" }
        return t.day + "  " + t.timeRange + (t.status == "public_pending" ? " · 待核实" : "")
    }
}

extension Int {
    var printed: String { formatted(.number.grouping(.automatic).locale(Locale(identifier: "en_US"))) }
}

struct ScoreScale {
    private let total, peak: Double
    init(_ points: [Double]) {
        total = points.reduce(0) { $0 + max(0, $1) }
        peak = points.max() ?? 0
    }
    func share(_ points: Double) -> Double { total > 0 ? max(0, min(points / total, 1)) : 0 }
    func highlights(_ points: Double) -> Bool { points > 0 && points == peak }
}
