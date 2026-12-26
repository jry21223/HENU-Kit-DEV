import SwiftUI

struct Tutor: View {
    @Environment(Kit.self) var kit
    @Environment(\.kitReduce) var reduce
    let play: Play
    @State private var mode = "hint"
    @State private var input = ""
    @State private var output = ""
    @State private var error = ""
    @State private var history = [[String: String]]()
    @State private var active: Task<Void, Never>?
    @State private var last = ""
    var question: Question { play.current }
    var prompts: [(String, String)] {
        play.visible == nil
            ? [("hint", "思路提示"), ("direct_answer", "直接解答")] : [("explain", "深入讲解"), ("hint", "举一反三")]
    }
    var hint: String {
        switch mode {
        case "hint": "给我一个解题提示，先不说答案。"
        case "direct_answer": "请给出答案并说明推导过程。"
        default: "请逐步解释这道题，并指出容易出错的地方。"
        }
    }
    var message: String { input.trim.isEmpty ? hint : input.trim }
    var prompt: String {
        [
            play.bank.name, question.stem,
            question.choices.enumerated().map { Answer.letter($0.offset) + ". " + $0.element }.joined(
                separator: "\n"), play.answer.map { "我的答案 " + $0.label } ?? "",
            play.visible?.expected_answer.map { "参考答案 " + $0.label } ?? "", play.visible?.analysis ?? "",
            input.isEmpty && !last.isEmpty ? last : message,
        ].filter { !$0.isEmpty }.joined(separator: "\n")
    }
    var body: some View {
        Heading("一起拆解这道题", "AI   /   " + question.label)
        Strip(pairs: prompts, selection: $mode)
        if output.isEmpty && last.isEmpty {
            Text("将附上当前题目和选项，判分后还会附上参考答案与解析。").note()
        } else {
            Text(last).font(.headline)
            if !output.isEmpty {
                RichText(output, markdown: true).textSelection(.enabled).accessibilityElement(
                    children: .contain
                ).accessibilityIdentifier("tutorReply")
            }
        }
        TextField(hint, text: $input, axis: .vertical).lineLimit(2...5).tile().disabled(active != nil)
        if active == nil {
            Button("发送问题", systemImage: "paperplane") { send() }.buttonStyle(ActionStyle()).disabled(
                input.count > 2500 || !question.scorable)
        } else {
            Button("停止回答") { active?.cancel() }.buttonStyle(ActionStyle(primary: false))
        }
        if !question.scorable { Text("这类题目暂不支持在线提问，请复制提示词。").note() }
        Notice(error)
        CopyButton(label: "复制提示词", value: prompt)
        Text("AI 可能出错，请结合教材核对。").note()
        Color.clear.frame(height: 1).onAppear { if play.visible != nil { mode = "explain" } }.onDisappear {
            active?.cancel()
        }
    }
    func request(_ text: String) throws -> Data {
        var q: [String: Any] = [
            "bank_name": String(play.bank.name.prefix(120)), "chapter": String(question.chapter.prefix(160)),
            "question_type": question.type, "stem": String(question.stem.prefix(4000)),
            "submitted": play.visible != nil,
        ]
        if !question.choices.isEmpty {
            q["options"] = question.choices.prefix(12).map { String($0.prefix(1000)) }
        }
        if let answer = play.answer { q["user_answer"] = String(answer.label.prefix(1000)) }
        if let result = play.visible {
            q["correct"] = result.correct
            q["expected_answer"] = result.expected_answer.map { String($0.label.prefix(1000)) }
            q["analysis"] = String(result.analysis.prefix(3000))
        }
        let messages = Array(history.suffix(10)) + [["role": "user", "content": text]]
        return try JSONSerialization.data(withJSONObject: [
            "question": q, "mode": mode, "messages": messages, "stream": true,
        ])
    }
    func send() {
        let text = message
        output = ""
        last = text
        error = ""
        input = ""
        active = Task {
            defer { active = nil }
            do {
                let data = try request(text)
                try await kit.api.ask(data) { chunk in
                    if reduce {
                        output += chunk
                        return
                    }
                    var rest = chunk[...]
                    while !rest.isEmpty && !Task.isCancelled {
                        let part = rest.prefix(rest.count > 100 ? 10 : 1)
                        output += part
                        rest = rest.dropFirst(part.count)
                        try? await Task.sleep(for: .milliseconds(14))
                    }
                }
                try Task.checkCancellation()
                history += [
                    ["role": "user", "content": text],
                    ["role": "assistant", "content": String(output.prefix(2500))],
                ]
            } catch {
                if !Task.isCancelled {
                    self.error = "暂时无法获取回答，请检查网络和登录状态，或复制提示词。"
                    input = text
                }
            }
        }
    }
}
