import SwiftUI

struct ExamWall: View {
    @Environment(Kit.self) var kit
    @State var filter = ""
    @State var text = ""
    @State var preset: Course?
    var body: some View {
        @Bindable var kit = kit
        let list = kit.courses.filter {
            (filter.isEmpty || $0.status == filter)
                && (text.isEmpty || $0.course_name.localizedCaseInsensitiveContains(text)
                    || $0.college.contains(text))
        }
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 12) {
                HStack {
                    Heading("期末范围墙", "03   /   EXAM SCOPE")
                    Button("投稿范围", systemImage: "plus") {
                        preset = nil
                        kit.submit = true
                    }.font(.subheadline.bold()).fixedSize().frame(minHeight: 44)
                }
                Rule(heavy: true)
                Search(text: $text, hint: "查找课程或学院")
                Strip(
                    pairs: [("", "全部"), ("verified", "已核实"), ("needs_review", "待复核"), ("updating", "征集中")],
                    selection: $filter)
                if kit.fallback { Text("2026 冬 · 离线收录 \(kit.courses.count) 科，以任课教师通知为准。").note() }
                if list.isEmpty { Text("没有符合条件的课程，请调整筛选。").note() }
                ForEach(Array(list.enumerated()), id: \.element.id) { i, c in
                    ScopeCard(course: c, index: i, total: list.count) {
                        preset = c
                        kit.submit = true
                    }.arrive(i)
                }
            }.padding(20)
        }.background(Color.paper).refreshable { await kit.refresh() }.scrollDismissesKeyboard(.interactively)
            .sheet(isPresented: $kit.submit) {
                SheetFrame(preset == nil ? "投稿范围" : "补充本课") { Submission(course: preset) }
            }
    }
}
struct ScopeCard: View {
    @Environment(Kit.self) var kit
    let course: Course, index: Int, total: Int, submit: () -> Void
    @State var expanded = false
    let colors: [Color] = [.ink, .signal, .ash, .pair(0xd3a043, 0xd3a043), .success]
    var body: some View {
        let c = course
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text(String(format: "%02d / %02d", index + 1, total)).mono()
                Spacer()
                Text(c.verification).font(.caption.bold()).foregroundStyle(
                    c.status == "verified" ? Color.success : Color.spice
                ).padding(7).background(Color.linen)
            }
            Text(c.course_name).font(.title.bold())
            Text(c.college + "  ·  " + c.season + "  ·  " + c.updated_at.prefix(10)).note()
            Text(c.summary).lineSpacing(4)
            if let scores = c.question_types, !scores.isEmpty {
                let sum = max(1, scores.reduce(0) { $0 + max(0, $1.points) })
                GeometryReader { geo in
                    HStack(spacing: 0) {
                        ForEach(scores.indices, id: \.self) { i in
                            Rectangle().fill(colors[i % colors.count]).frame(
                                width: geo.size.width * max(0, scores[i].points) / sum)
                        }
                    }
                }.frame(height: 15)
                ForEach(scores.indices, id: \.self) { i in
                    let s = scores[i]
                    HStack {
                        Rectangle().fill(colors[i % colors.count]).frame(width: 8, height: 8)
                        Text(s.type).font(.subheadline.bold())
                        Spacer()
                        Text(s.detail ?? "").font(.caption).foregroundStyle(Color.ash)
                        Text((s.approximate == true ? "约 " : "") + s.points.formatted() + " 分").mono(14)
                    }
                }
            }
            HStack {
                Button("查资料 →") { kit.openLibrary(c.subject) }.buttonStyle(ActionStyle(primary: false))
                Button("去刷题 →") { kit.practice(c) }.buttonStyle(ActionStyle())
            }
            DisclosureGroup("重点章节与口径说明", isExpanded: $expanded) {
                VStack(alignment: .leading, spacing: 10) {
                    if let note = c.score_note { Text(note).note() }
                    sections("重点章节", c.key_chapters)
                    sections("高频考点", c.high_freq_points)
                    if let excluded = c.excluded_topics, !excluded.isEmpty {
                        sections("已确认不考", excluded).tile(.linen)
                    }
                    sections("口径差异", c.discrepancy_notes)
                    sections("复习建议", c.study_tips)
                    ForEach(c.question_types ?? [], id: \.type) { item in
                        if let note = item.note { Text(item.type + " · " + note).note() }
                    }
                }.padding(.vertical, 12)
            }
            Rule()
            Button("补充本课", systemImage: "square.and.pencil", action: submit).frame(minHeight: 44)
        }.tile()
    }
    @ViewBuilder func sections(_ title: String, _ items: [String]?) -> some View {
        if let items, !items.isEmpty {
            Text(title).font(.headline)
            ForEach(items, id: \.self) { Text("· " + $0).note() }
        }
    }
}
struct Submission: View {
    let course: Course?
    @Environment(Kit.self) var kit
    @State var name = ""
    @State var college = ""
    @State var term = "2026-winter"
    @State var source = "teacher_lecture"
    @State var pattern = ""
    @State var detail = ""
    @State var author = ""
    @State var status = ""
    @State var busy = false
    @State var sent = false
    let sources = [
        "teacher_lecture": "任课教师课堂说明", "class_announcement": "课程通知或课件整理", "syllabus_slides": "教学大纲与复习提纲",
        "peer_cross_check": "同课同学交叉核对",
    ]
    var draft: String {
        [
            "【期末范围投稿草稿】", "学期 " + term, "学院 " + college, "课程 " + name, "来源 " + (sources[source] ?? ""),
            "题型与分值 " + pattern, "复习范围 " + detail, "署名 " + (author.trim.isEmpty ? "匿名同学" : author), "待人工核实",
        ].joined(separator: "\n")
    }
    var warning: String {
        if Privacy.contains(draft) { return "请移除电话、邮箱、社交账号、学号或身份证号后继续。" }
        if !(2...40).contains(name.trim.count) || college.trim.isEmpty { return "请填写学院和 2 至 40 字的课程名。" }
        if !(10...1200).contains(detail.trim.count) { return "复习范围需要 10 至 1200 字。" }
        if pattern.count > 300 || author.count > 24 { return "题型说明限 300 字，署名限 24 字。" }
        return ""
    }
    var body: some View {
        Group {
            Picker("学期", selection: $term) {
                Text("2026 冬").tag("2026-winter")
                Text("2027 春").tag("2027-spring")
            }.disabled(course != nil)
            TextField("学院或课程归属", text: $college).tile()
            TextField("课程名称", text: $name).tile().disabled(course != nil)
            Picker("来源", selection: $source) {
                ForEach(sources.keys.sorted(), id: \.self) { k in Text(sources[k] ?? "").tag(k) }
            }
            TextField("题型与分值（选填）", text: $pattern, axis: .vertical).tile()
            TextField("重点章节、考点与不考内容", text: $detail, axis: .vertical).lineLimit(4...12).tile()
            TextField("公开署名（不填则匿名）", text: $author).tile()
            Text("投稿经人工核实后才会公开。请勿填写个人信息或群号。").note()
        }.disabled(busy || sent)
        Notice(warning)
        Notice(status)
        Button(sent ? "已提交审核" : busy ? "提交中…" : "提交审核") { send() }.buttonStyle(ActionStyle()).disabled(
            !warning.isEmpty || busy || sent)
        CopyButton(label: "复制备用草稿", value: draft).disabled(!warning.isEmpty || busy)
            .onAppear {
                name = course?.course_name ?? ""
                college = course?.college ?? ""
                term = course?.term ?? term
            }
    }
    func send() {
        guard warning.isEmpty, !busy, !sent else { return }
        busy = true
        Task {
            defer { busy = false }
            struct Receipt: Decodable { let submission_id, status: String }
            var payload = [
                "course_name": name.trim, "college": college.trim, "term": term, "summary": detail.trim,
                "source_type": source, "source_note": sources[source] ?? "",
            ]
            payload["target_slug"] = course?.slug
            if !pattern.trim.isEmpty { payload["question_types_note"] = pattern.trim }
            if !author.trim.isEmpty { payload["contributor_label"] = author.trim }
            do {
                let r = try await kit.api.read(
                    "exam-scopes/submissions", Receipt.self, "POST", try JSONEncoder().encode(payload))
                guard !r.submission_id.isEmpty, r.status == "pending" else { throw KitError.invalid }
                sent = true
                status = "已收到投稿，等待人工核实。"
            } catch { status = "未收到投稿回执，请复制草稿留存，稍后再核对。" }
        }
    }
}
