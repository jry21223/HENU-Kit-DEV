import SwiftUI

extension Color {
    static func pair(_ light: Int, _ dark: Int) -> Color {
        Color(
            uiColor: UIColor { trait in
                let n = trait.userInterfaceStyle == .dark ? dark : light
                return UIColor(
                    red: CGFloat(n >> 16) / 255, green: CGFloat(n >> 8 & 255) / 255,
                    blue: CGFloat(n & 255) / 255, alpha: 1)
            })
    }
    static let paper = pair(0xf9f8f4, 0x191815), card = pair(0xffffff, 0x24231f),
        linen = pair(0xf2efe9, 0x302e29)
    static let ink = pair(0x111111, 0xf9f8f4), ash = pair(0x6e6b63, 0xc5bfb4),
        spice = pair(0xbb3800, 0xff9369)
    static let signal = pair(0xff4d00, 0xff753e), success = pair(0x316b44, 0x89d59b)
    static let hair = ink.opacity(0.21)
}
extension View {
    func mono(_ size: CGFloat = 12) -> some View {
        font(.system(size: size, weight: .semibold, design: .monospaced))
    }
    func tile(_ fill: Color = .card) -> some View {
        padding(16).frame(maxWidth: .infinity, alignment: .leading).background(fill).overlay {
            Rectangle().strokeBorder(Color.hair, lineWidth: 0.65)
        }
    }
    func note() -> some View {
        font(.subheadline).foregroundStyle(Color.ash).lineSpacing(4).fixedSize(
            horizontal: false, vertical: true)
    }
    func arrive(_ n: Int) -> some View { modifier(Appear(index: n)) }
}
private struct Appear: ViewModifier {
    let index: Int
    @Environment(\.kitReduce) var reduce
    @State var ready = false
    func body(content: Content) -> some View {
        content.opacity(ready || reduce ? 1 : 0).offset(y: ready || reduce ? 0 : 10)
            .onAppear {
                withAnimation(reduce ? nil : .smooth(duration: 0.36).delay(Double(min(index, 6)) * 0.045)) {
                    ready = true
                }
            }
    }
}
struct Rule: View {
    var heavy = false
    var body: some View { Rectangle().fill(heavy ? Color.ink : Color.hair).frame(height: heavy ? 1.6 : 0.65) }
}
struct Heading: View {
    let title, tag: String
    init(_ title: String, _ tag: String) {
        self.title = title
        self.tag = tag
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(tag).mono().tracking(1.4).foregroundStyle(Color.spice)
            Text(title).font(.system(size: 34, weight: .heavy)).tracking(-1.3)
        }.frame(maxWidth: .infinity, alignment: .leading)
    }
}
struct ActionStyle: ButtonStyle {
    var primary = true
    @Environment(\.isEnabled) var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(.headline).padding(.horizontal, 12).frame(maxWidth: .infinity, minHeight: 48)
            .foregroundStyle(primary ? Color.paper : Color.ink).background(primary ? Color.ink : Color.linen)
            .opacity(!enabled ? 0.38 : configuration.isPressed ? 0.65 : 1)
    }
}
struct Search: View {
    @Binding var text: String
    let hint: String
    var body: some View {
        HStack {
            Image(systemName: "magnifyingglass")
            TextField(hint, text: $text).autocorrectionDisabled()
            if !text.isEmpty {
                Button("清除", systemImage: "xmark.circle.fill") { text = "" }.labelStyle(.iconOnly)
            }
        }.padding(.horizontal, 14).frame(minHeight: 46).background(Color.linen)
    }
}
struct Strip: View {
    let pairs: [(String, String)]
    @Binding var selection: String
    @Namespace var marker
    @Environment(\.kitReduce) var reduce
    var body: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 4) {
                ForEach(pairs, id: \.0) { key, title in
                    Button {
                        withAnimation(reduce ? nil : .snappy) { selection = key }
                    } label: {
                        Text(title).font(.subheadline.weight(.semibold)).foregroundStyle(
                            selection == key ? Color.paper : Color.ink
                        ).padding(.horizontal, 9).frame(height: 38).background {
                            if selection == key {
                                Rectangle().fill(Color.ink).matchedGeometryEffect(id: "pick", in: marker)
                            }
                        }.frame(minHeight: 44).contentShape(Rectangle())
                    }.buttonStyle(.plain).accessibilityAddTraits(selection == key ? .isSelected : [])
                }
            }
        }.scrollIndicators(.hidden)
    }
}
struct SheetFrame<Content: View>: View {
    @Environment(\.dismiss) var dismiss
    let title: String, content: Content
    init(_ title: String, @ViewBuilder content: () -> Content) {
        self.title = title
        self.content = content()
    }
    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) { content }.frame(
                    maxWidth: .infinity, alignment: .leading
                ).padding(20)
            }
            .scrollDismissesKeyboard(.interactively).background(Color.paper).navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭", systemImage: "xmark") { dismiss() }
                }
            }
        }.tint(Color.spice).foregroundStyle(Color.ink)
    }
}
struct CopyButton: View {
    let label, value: String
    @State private var copied = false
    var body: some View {
        Button(copied ? "已复制" : label, systemImage: copied ? "checkmark" : "doc.on.doc") {
            UIPasteboard.general.string = value
            copied = true
        }.task(id: copied) {
            if copied {
                try? await Task.sleep(for: .seconds(2))
                copied = false
            }
        }
    }
}
struct Notice: View {
    let message: String
    init(_ message: String) { self.message = message }
    var body: some View {
        if !message.isEmpty {
            Text(message).font(.subheadline).foregroundStyle(Color.spice).fixedSize(
                horizontal: false, vertical: true)
        }
    }
}
extension EnvironmentValues { @Entry var kitReduce = false }
