import Foundation

struct Materials: Decodable { let materials: [Material] }
struct Material: Decodable, Identifiable {
    let id, type, subject, title, author, intro: String
    let tags: [String]?
    let fileSize: Int64
    let fileFormat: String?
    let downloads: Int
    let downloadAvailable: Bool
    var pdf: Bool { fileFormat?.lowercased() == "pdf" }
    var size: String { ByteCountFormatter.string(fromByteCount: fileSize, countStyle: .file) }
    var display: String {
        var parts = title.components(separatedBy: "_")
        if parts.count > 2 && [category, "真题", "笔记", "题库", "课件", "讲义", "教材"].contains(parts[1]) {
            parts.remove(at: 1)
        }
        return parts.joined(separator: " · ")
    }
    static let types = [
        "exam": "往年真题", "note": "复习笔记", "slides": "课件", "exercise": "题库练习", "textbook": "教材", "handout": "讲义",
        "answer": "参考答案",
    ]
    var category: String { Self.types[type] ?? "其他资料" }
    var search: String { ([title, subject, author, intro] + (tags ?? [])).joined(separator: " ") }
}
struct Board: Decodable {
    struct Entry: Decodable {
        let display_name: String
        let is_anonymous: Bool
        let count: Int
    }
    struct Row {
        let name: String
        var count: Int
    }
    let contributors, all_time_rankings: [Entry]?
    static func canonical(_ raw: String) -> String {
        let parts = raw.trim.replacingOccurrences(of: "（", with: "(").replacingOccurrences(of: "）", with: ")")
            .split(separator: "(")
        for part in parts {
            let key = part.lowercased().filter { $0.isLetter }
            if ["陈梓俊", "codertaylor"].contains(key) { return "程芷嘉" }
        }
        if parts.count == 2, parts[1].last == ")" { return String(parts[1].dropLast()).trim }
        return raw.trim
    }
    var rows: [Row] {
        var named = [String: Int]()
        var anon = [Row]()
        for e in contributors ?? all_time_rankings ?? [] where e.count > 0 && !e.display_name.trim.isEmpty {
            if e.is_anonymous {
                anon.append(Row(name: e.display_name, count: e.count))
            } else {
                named[Self.canonical(e.display_name), default: 0] += e.count
            }
        }
        return (anon + named.map { Row(name: $0.key, count: $0.value) }).sorted {
            $0.count == $1.count ? $0.name < $1.name : $0.count > $1.count
        }
    }
}
