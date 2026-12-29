import SwiftUI

struct ExamWall: View {
    @Environment(Kit.self) var kit
    @Environment(\.kitReduce) var reduce
    @Environment(\.dynamicTypeSize) var size
    @State var filter = ""
    @State var text = ""
    @State var college: String?
    @State var slug: String?
    @State var preset: Course?
    @State var suggested = ""
    private var groups: [College] { College.groups(kit.courses) }
    private var selected: College? { groups.first { $0.id == college } }
    private var current: Course? { selected?.courses.first { $0.id == slug } }
    private var transition: AnyTransition { reduce ? .identity : .opacity.combined(with: .offset(x: 22)) }
    private var animation: Animation? { reduce ? nil : .spring(duration: 0.38, bounce: 0.08) }
    var body: some View {
        @Bindable var kit = kit
        ZStack(alignment: .topLeading) {
            if let group = selected {
                if let course = current {
                    ScrollView {
                        VStack(alignment: .leading, spacing: 16) {
                            HStack {
                                back(group.id) { slug = nil }
                                Spacer()
                                Button("补充本课") { contribute(course, group.id) }.buttonStyle(TouchStyle())
                                    .foregroundStyle(Color.spice).font(
                                        .subheadline.weight(.medium))
                            }
                            ScopeDetail(course: course)
                        }.padding(.horizontal, 24).padding(.vertical, 12).padding(.bottom, 20)
                    }.transition(transition)
                } else {
                    ScrollView {
                        VStack(alignment: .leading, spacing: 0) {
                            back("范围墙") {
                                college = nil
                                filter = ""
                            }
                            Heading(group.id).padding(.vertical, 15)
                            Strip(
                                pairs: [
                                    ("", "全部"), ("verified", "已核实"), ("needs_review", "待复核"),
                                    ("updating", "征集中"),
                                ], selection: $filter)
                            Rule()
                            let courses = group.courses.filter { filter.isEmpty || $0.status == filter }
                            if courses.isEmpty { Text("暂无这个状态的课程。").note().padding(.vertical, 24) }
                            ForEach(courses) { course in courseLink(course) }
                            Button("补充课程", systemImage: "plus") { contribute(nil, group.id) }.buttonStyle(
                                TouchStyle()
                            ).foregroundStyle(Color.spice).font(
                                .subheadline.weight(.medium)
                            ).padding(.top, 24)
                        }.padding(.horizontal, 24).padding(.vertical, 12)
                    }.transition(transition)
                }
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 22) {
                        HStack {
                            Heading("期末范围墙")
                            Button("投稿范围", systemImage: "plus") { contribute(nil, "") }.font(
                                .subheadline.weight(.medium)
                            ).fixedSize().foregroundStyle(Color.spice).buttonStyle(TouchStyle())
                        }
                        Search(text: $text, hint: "搜索学院或课程")
                        if kit.fallback { Text("当前显示 2026 冬离线资料，下拉可刷新。").note() }
                        if text.trim.isEmpty {
                            let available = groups.filter { !$0.courses.isEmpty }
                            grid(available)
                            VStack(alignment: .leading, spacing: 8) {
                                Text("更多学院").font(.headline)
                                Text("如果你有课程范围，欢迎在这里分享。").note()
                            }.padding(.top, 12)
                            grid(groups.filter { $0.courses.isEmpty })
                        } else {
                            let results = kit.courses.filter {
                                $0.college.contains(text.trim)
                                    || $0.course_name.localizedCaseInsensitiveContains(text.trim)
                            }
                            if results.isEmpty { Text("没有匹配的课程，试试其他关键词。").note() }
                            VStack(spacing: 0) { ForEach(results) { course in courseLink(course) } }
                        }
                    }.padding(24)
                }.refreshable { await kit.refresh() }.scrollDismissesKeyboard(.interactively).transition(
                    transition)
            }
        }.frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading).background {
            Cotton().ignoresSafeArea()
        }
        .clipped()
        .sheet(isPresented: $kit.submit) {
            SheetFrame(preset == nil ? "投稿范围" : "补充本课") {
                Submission(course: preset, suggested: suggested)
            }
        }
    }
    func grid(_ colleges: [College]) -> some View {
        LazyVGrid(
            columns: Array(
                repeating: GridItem(.flexible(), spacing: 14), count: size.isAccessibilitySize ? 1 : 2),
            spacing: 14
        ) {
            ForEach(colleges) { group in
                let empty = group.courses.isEmpty
                Button {
                    if empty {
                        contribute(nil, group.id == "其他学院" ? "" : group.id)
                    } else {
                        withAnimation(animation) {
                            college = group.id
                            filter = ""
                        }
                    }
                } label: {
                    VStack(alignment: .leading, spacing: 12) {
                        HStack(alignment: .top, spacing: 6) {
                            Text(group.id).font(empty ? .body.weight(.medium) : .title3.bold()).tracking(-0.4)
                                .foregroundStyle(empty ? Color.printBody : Color.ink)
                                .fixedSize(horizontal: false, vertical: true)
                            Spacer(minLength: 0)
                            if !empty {
                                StatusLight(verified: group.fullyVerified).padding(.top, 6)
                            }
                        }
                        Spacer(minLength: 0)
                        HStack(alignment: .lastTextBaseline, spacing: 6) {
                            if empty {
                                Text("待补充").font(.subheadline).foregroundStyle(Color.ash)
                            } else {
                                Text(group.courses.count.printed).font(
                                    .system(size: 28, weight: .semibold, design: .serif)
                                ).monospacedDigit()
                                Text("门课").font(.subheadline).foregroundStyle(Color.ash)
                            }
                            Spacer()
                            Image(systemName: empty ? "plus" : "chevron.right").font(
                                .caption.weight(.semibold)
                            )
                            .foregroundStyle(empty ? Color.ash : Color.spice)
                        }
                    }.padding(18).frame(
                        maxWidth: .infinity, minHeight: empty ? 110 : 132, alignment: .topLeading
                    )
                    .background { Surface(finish: empty ? .invitation : .card) }
                }.buttonStyle(PlateStyle()).accessibilityLabel(group.id).accessibilityValue(
                    empty ? "待补充" : "\(group.courses.count.printed) 门课，\(group.verifiedCount.printed) 门已核实")
            }
        }
    }
    func courseLink(_ course: Course) -> some View {
        Button {
            withAnimation(animation) {
                college = course.college
                slug = course.id
            }
        } label: {
            StudyRow(title: course.course_name, summary: course.examSummary) {
                Text(course.verification).font(.caption.weight(.medium)).foregroundStyle(
                    course.status == "verified" ? Color.success : Color.ash)
            }
        }.buttonStyle(PlateStyle(row: true)).accessibilityLabel(course.course_name).accessibilityValue(
            course.examSummary + "，" + course.verification)
    }
    func back(_ name: String, _ action: @escaping () -> Void) -> some View {
        Button {
            withAnimation(animation) { action() }
        } label: {
            Label(name, systemImage: "chevron.left").font(.subheadline).frame(minHeight: 44)
        }
        .accessibilityIdentifier("scope.back")
    }
    func contribute(_ course: Course?, _ college: String) {
        preset = course
        suggested = college
        kit.submit = true
    }
}

private struct ScopeDetail: View {
    @Environment(Kit.self) var kit
    let course: Course
    var body: some View {
        let c = course
        VStack(alignment: .leading, spacing: 8) {
            Heading(c.course_name)
            Text(c.season + " · " + c.verification + " · " + String(c.updated_at.prefix(10)) + " 更新").note()
        }
        VStack(alignment: .leading, spacing: 10) {
            if c.times.count > 1 {
                Text("同一课程分院排考，请核对所在学院。").font(.subheadline.bold()).foregroundStyle(Color.spice)
            }
            ForEach(c.times, id: \.date) { slot in
                Text(slot.audienceLabel).note()
                Text(slot.date + "   " + slot.timeRange).font(.headline).monospacedDigit()
            }
            Text("考试时间、考场和座号以教务系统为准。").note()
        }.tile()
        HStack(spacing: 12) {
            Button("查资料") { kit.openLibrary(c.subject) }.buttonStyle(ActionStyle(primary: false))
            Button("去刷题") { kit.practice(c) }.buttonStyle(ActionStyle())
        }
        Text(c.summary).foregroundStyle(Color.printBody).lineSpacing(5).fixedSize(
            horizontal: false, vertical: true)
        if let scores = c.question_types, !scores.isEmpty {
            let scale = ScoreScale(scores.map(\.points))
            Text("题型与分值").font(.title3.bold())
            VStack(alignment: .leading, spacing: 8) {
                ForEach(scores.indices, id: \.self) { i in
                    let s = scores[i]
                    HStack {
                        Text(s.type).font(.subheadline.weight(.semibold))
                        Text(s.detail ?? "").monospacedDigit().font(.caption).foregroundStyle(Color.ash)
                        Spacer()
                        Text((s.approximate == true ? "约 " : "") + s.points.formatted() + " 分").font(
                            .subheadline.weight(.medium)
                        ).monospacedDigit().foregroundStyle(
                            scale.highlights(s.points) ? Color.spice : Color.ink
                        )
                        .frame(minWidth: 50, alignment: .trailing).fixedSize()
                    }
                    ProportionRuler(share: scale.share(s.points), highlight: scale.highlights(s.points))
                        .frame(height: 5).accessibilityHidden(true)
                    if let note = s.note { Text(note).note() }
                }
            }
        }
        if let note = c.score_note, !note.isEmpty { Text(note).note() }
        sections("重点章节", c.key_chapters)
        sections("高频考点", c.high_freq_points)
        sections("已确认不考", c.excluded_topics)
        sections("口径差异", c.discrepancy_notes)
        sections("复习建议", c.study_tips)
    }
    @ViewBuilder func sections(_ title: String, _ items: [String]?) -> some View {
        if let items, !items.isEmpty {
            Rule().padding(.top, 6)
            Text(title).font(.title3.bold())
            ForEach(items, id: \.self) {
                Text($0).foregroundStyle(Color.printBody).lineSpacing(5).fixedSize(
                    horizontal: false, vertical: true)
            }
        }
    }
}
private struct StatusLight: View {
    let verified: Bool
    var body: some View {
        let color: Color = verified ? .pair(0x4e805a, 0x86b994) : .pair(0xb58744, 0xd6aa62)
        Circle().fill(
            LinearGradient(colors: [color.opacity(0.72), color], startPoint: .top, endPoint: .bottom)
        )
        .frame(width: 7, height: 7)
        .overlay(alignment: .topLeading) {
            Circle().fill(.white.opacity(0.64)).frame(width: 2, height: 2).padding(1)
        }
        .shadow(color: color.opacity(0.5), radius: 3)
        .padding(2).background(Color.linen, in: Circle()).accessibilityHidden(true)
    }
}

private struct ProportionRuler: View {
    let share: Double, highlight: Bool
    var body: some View {
        Canvas { context, size in
            let y = size.height / 2
            let width = size.width * share
            let tone = highlight ? Color.signal : Color.printBody
            context.fill(
                Path(CGRect(x: 0, y: y - 0.35, width: size.width, height: 0.7)), with: .color(Color.hair))
            context.fill(Path(CGRect(x: 0, y: y - 1, width: width, height: 2)), with: .color(tone))
            for i in 0...20 {
                let x = Double(i) * size.width / 20
                let h: CGFloat = i % 5 == 0 ? 5 : 3
                context.fill(
                    Path(CGRect(x: x - 0.35, y: y - h / 2, width: 0.7, height: h)),
                    with: .color(x <= width ? tone : Color.ash.opacity(0.45)))
            }
        }
    }
}
struct Submission: View {
    let course: Course?
    let suggested: String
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
                college = course?.college ?? suggested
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
