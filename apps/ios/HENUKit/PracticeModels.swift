import Foundation

struct Round: Decodable {
    let session_id, bank_id, bank_version_id: String
    let repeat_notice: String?
    var questions: [Question]
}
struct Question: Decodable, Identifiable {
    let question_id, question_version_id, type, content, chapter: String
    let options: [String]?
    let blank_count: Int?
    let answer: Answer?
    let analysis: String?
    var id: String { question_id }
    var label: String {
        ["single": "单选题", "multi": "多选题", "judge": "判断题", "blank": "填空题", "short": "简答题", "essay": "简答题"][
            type] ?? "问答题"
    }
    let chapter_id: String?
    var scorable: Bool { ["single", "multi", "judge", "blank"].contains(type) }
    static func stem(_ raw: String, slots: Int) -> String {
        guard slots > 1 else { return raw }
        return raw.replacingOccurrences(
            of:
                #"\s*(?:注[：:]\s*)?(?:请)?(?:按空格(?:编号)?顺序作答[，,、]?\s*)?(?:各(?:空)?答案之间)?(?:请)?用(?:英文)?分号\s*[（(]\s*[;；]\s*[）)]\s*分隔[。.]?\s*$"#,
            with: "", options: .regularExpression
        ).trim
    }
    var stem: String { Self.stem(content, slots: slots) }
    var slots: Int {
        if let blank_count, blank_count > 0 { return min(blank_count, 50) }
        return content.matches(of: /[【\[]填空\s*(\d+)[】\]]/).compactMap { Int($0.1) }.filter {
            (1...50).contains($0)
        }.max() ?? 1
    }
    var choices: [String] { type == "judge" ? ["正确", "错误"] : (options ?? []) }
}

enum Answer: Codable, Equatable {
    case index(Int)
    case indexes([Int])
    case judge(Bool)
    case text(String)
    case texts([String])
    static func draft(_ q: Question, _ selected: Set<Int>, _ values: [String]) -> Answer? {
        if q.choices.isEmpty {
            guard values.contains(where: { !$0.trim.isEmpty }) else { return nil }
            return values.count > 1 ? .texts(values) : .text(values[0])
        }
        guard let first = selected.min() else { return nil }
        if q.type == "judge" { return .judge(first == 0) }
        return q.type == "multi" ? .indexes(selected.sorted()) : .index(first)
    }
    init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if let v = try? c.decode(Int.self) {
            self = .index(v)
        } else if let v = try? c.decode(Bool.self) {
            self = .judge(v)
        } else if let v = try? c.decode([Int].self) {
            self = .indexes(v)
        } else if let v = try? c.decode([String].self) {
            self = .texts(v)
        } else {
            self = .text(try c.decode(String.self))
        }
    }
    func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .index(let x): try c.encode(x)
        case .indexes(let x): try c.encode(x)
        case .judge(let x): try c.encode(x)
        case .text(let x): try c.encode(x)
        case .texts(let x): try c.encode(x)
        }
    }
    var label: String {
        switch self {
        case .index(let i): Self.letter(i)
        case .indexes(let indices): indices.map(Self.letter).joined(separator: "、")
        case .judge(let yes): yes ? "正确" : "错误"
        case .text(let s): s
        case .texts(let v): v.joined(separator: "；")
        }
    }
    static func letter(_ i: Int) -> String {
        (0..<26).contains(i) ? String(UnicodeScalar(i + 65)!) : String(i)
    }
}
struct Verdict: Decodable {
    struct Slot: Decodable {
        let index: Int
        let correct: Bool
        let expected_value: String
    }
    let question_id, question_version_id, analysis: String
    let correct: Bool
    let blank_results: [Slot]?
    let expected_answer: Answer?
    func matches(_ q: Question) -> Bool {
        question_id == q.id && question_version_id == q.question_version_id
    }
}
struct ReviewList: Decodable {
    let items: [Question]
    let next_offset: Int?
}
struct Stats: Decodable {
    struct Mastery: Decodable {
        let bank_id, label: String
        let value: Double
        let total_questions, correct_questions: Int
    }
    let total_answers, correct_answers, streak_days: Int
    let accuracy: Double
    let mastery: [Mastery]
}
struct Rankings: Decodable {
    struct Row: Decodable {
        let rank, correct_answer_count: Int
        let nickname: String
    }
    let entries: [Row]
}
struct Favorite: Decodable { let question_id: String }
