import SwiftUI

struct More: View {
    @Environment(Kit.self) var kit
    @AppStorage("appearance") var appearance = 0
    @AppStorage("lessMotion") var less = false
    @AppStorage("haptics") var haptics = true
    @State var bytes: Int64 = 0
    @State var confirm = false
    @State var status = ""
    @State var loggingOut = false
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                Heading("我的", "04   /   ACCOUNT")
                Rule(heavy: true)
                HStack(spacing: 16) {
                    Image(systemName: "person.crop.circle").font(.system(size: 42)).foregroundStyle(
                        Color.spice)
                    if let user = kit.account {
                        Text(user.display_name ?? "已登录").font(.headline)
                        Spacer()
                        Button("退出登录") {
                            loggingOut = true
                            Task {
                                do {
                                    try await kit.api.logout()
                                    kit.account = nil
                                    kit.statistics = nil
                                } catch { status = "无法清除会话，请解锁设备后重试。" }
                                loggingOut = false
                            }
                        }.disabled(loggingOut)
                    } else {
                        Button {
                            kit.showLogin = true
                        } label: {
                            HStack {
                                Text("使用学校邮箱登录")
                                Spacer()
                                Image(systemName: "arrow.up.right")
                            }.frame(minHeight: 44)
                        }
                    }
                }.tile()
                VStack(spacing: 4) {
                    Button {
                        kit.extra = .log
                    } label: {
                        row("更新日志", "newspaper")
                    }
                    Rule()
                    Button {
                        kit.extra = .assistant
                    } label: {
                        row("河大助手与 MCP", "sparkles")
                    }
                }.tile().buttonStyle(.plain)
                Text("阅读偏好").font(.headline)
                VStack(spacing: 12) {
                    Picker("外观", selection: $appearance) {
                        Text("跟随系统").tag(0)
                        Text("暖纸浅色").tag(1)
                        Text("暖炭深色").tag(2)
                    }.pickerStyle(.segmented)
                    Toggle("触觉反馈", isOn: $haptics)
                    Toggle("减少动态效果", isOn: $less)
                }.tile()
                HStack {
                    Text("离线 PDF")
                    Spacer()
                    Text(ByteCountFormatter.string(fromByteCount: bytes, countStyle: .file)).note()
                    Button("清理") { confirm = true }.disabled(bytes == 0).frame(minHeight: 44)
                }.tile()
                Notice(status)
                Text("学生自主运营 · 非河南大学官方项目").note()
            }.padding(20)
        }.background(Color.paper).refreshable {
            await kit.profile()
            bytes = await kit.shelf.size()
        }
        .task { bytes = await kit.shelf.size() }
        .confirmationDialog("清理本机缓存后，需要联网重新打开文档。", isPresented: $confirm, titleVisibility: .visible) {
            Button("清理 PDF 缓存", role: .destructive) {
                Task {
                    do {
                        try await kit.shelf.clear()
                        bytes = await kit.shelf.size()
                        status = "已清理缓存。"
                    } catch { status = "清理失败，请稍后重试。" }
                }
            }
        }
    }
    func row(_ title: String, _ icon: String) -> some View {
        HStack {
            Label(title, systemImage: icon)
            Spacer()
            Image(systemName: "arrow.up.right").foregroundStyle(Color.spice)
        }.frame(minHeight: 46).contentShape(Rectangle())
    }
}

struct Login: View {
    @Environment(Kit.self) var kit
    @Environment(\.dismiss) var dismiss
    @State var email = ""
    @State var code = ""
    @State var token = ""
    @State var notice = ""
    @State var busy = false
    @State var wait = 0
    var body: some View {
        Heading("欢迎回来", "HENU KIT   /   账号")
        Text("学校邮箱验证码登录后，可查看学习统计、错题和收藏。").note()
        HStack {
            TextField("邮箱前缀", text: $email).keyboardType(.emailAddress).textContentType(.username)
                .autocorrectionDisabled().textInputAutocapitalization(.never)
            if !email.contains("@") { Text("@henu.edu.cn").note() }
        }.tile().disabled(busy)
            .onChange(of: email) {
                token = ""
                code = ""
                notice = ""
            }
        HStack {
            TextField("6 位验证码", text: $code).textContentType(.oneTimeCode).keyboardType(.numberPad).disabled(
                busy)
            Button(wait > 0 ? "\(wait) 秒后重发" : "获取验证码") { perform(false) }.disabled(
                wait > 0 || busy || Account.email(email) == nil)
        }.tile()
        Notice(notice)
        Button(busy ? "请稍候…" : "登录 →") { perform(true) }.buttonStyle(ActionStyle()).disabled(
            busy || token.isEmpty || code.wholeMatch(of: /[0-9]{6}/) == nil)
        Text("学生自主运营 · 非河南大学官方项目").note()
            .task(id: wait) {
                if wait > 0 {
                    do {
                        try await Task.sleep(for: .seconds(1))
                        wait -= 1
                    } catch {}
                }
            }
    }
    func perform(_ verify: Bool) {
        guard let address = Account.email(email), !busy else { return }
        busy = true
        notice = ""
        Task {
            defer { busy = false }
            do {
                if verify {
                    kit.account = try await kit.api.verify(address, code, token)
                    dismiss()
                    await kit.stats()
                } else {
                    token = try await kit.api.sendCode(address)
                    wait = 60
                    notice = "验证码已发送，请查收学校邮箱。"
                }
            } catch KitError.limited { notice = "操作过于频繁，请稍后再试。" } catch {
                notice = verify ? "登录未完成，请核对验证码或重新获取。" : "暂时无法发送，请检查学校邮箱和网络再试。"
            }
        }
    }
}
struct Assistant: View {
    var body: some View {
        Heading("河大助手", "HENU KIT   /   MCP")
        Link("打开河大助手 ↗", destination: URL(string: Gateway.origin + "/assistant/")!).buttonStyle(ActionStyle())
        CopyButton(label: "复制助手地址", value: Gateway.origin + "/assistant/")
        Text("在支持 MCP 的客户端添加远程服务器，选择 Streamable HTTP，粘贴下方地址。").note()
        ForEach(["personal", "library"], id: \.self) { name in
            let url = Gateway.origin + "/mcp/" + name
            VStack(alignment: .leading, spacing: 12) {
                Text(name == "personal" ? "个人服务" : "公开资料库").font(.headline)
                Text(name == "personal" ? "按提示完成个人授权，仅在可信客户端连接。" : "只读查询公开资料、课程和贡献榜。").note()
                Text(url).mono().textSelection(.enabled)
                CopyButton(label: "复制地址", value: url)
            }.tile()
        }
    }
}
struct Changelog: View {
    @Environment(\.kitReduce) var reduce
    let issues = (try? bundled([Issue].self, "Issues")) ?? []
    @State var selection = "NO.05"
    var body: some View {
        Heading("版本年表", "HENU KIT   /   EDITIONS")
        Strip(pairs: issues.map { ($0.issue, $0.issue) }, selection: $selection)
        Rule(heavy: true)
        if let item = issues.first(where: { $0.issue == selection }) {
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 9) {
                    Text(item.issue).mono(17).foregroundStyle(Color.spice)
                    Text(String(item.date.suffix(5)).replacingOccurrences(of: "-", with: ".")).mono(18)
                    Text(item.label).font(.caption)
                }.frame(width: 68, alignment: .leading)
                Divider()
                VStack(alignment: .leading, spacing: 15) {
                    Text(item.title).font(.title2.bold()).fixedSize(horizontal: false, vertical: true)
                    Text(item.summary).note()
                    ForEach(Array(item.items.enumerated()), id: \.offset) { i, entry in
                        Rule()
                        Text(["new": "新增", "improved": "改进", "fixed": "修正"][entry.kind] ?? "更新").mono()
                            .foregroundStyle(Color.spice)
                        Text(entry.text).lineSpacing(5).fixedSize(horizontal: false, vertical: true).arrive(i)
                    }
                }
            }.id(selection).transition(reduce ? .identity : .opacity.combined(with: .offset(y: 8)))
        }
    }
}
