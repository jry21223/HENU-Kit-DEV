import SwiftUI

extension Color {
    static func pair(_ light: Int, _ dark: Int) -> Color {
        Color(
            uiColor: UIColor { trait in
                let n =
                    trait.userInterfaceStyle == .dark
                    ? dark : (light == 0x78716a && trait.accessibilityContrast == .high ? 0x514b43 : light)
                return UIColor(
                    red: CGFloat(n >> 16) / 255, green: CGFloat(n >> 8 & 255) / 255,
                    blue: CGFloat(n & 255) / 255, alpha: 1)
            })
    }
    static let paper = pair(0xf3efe6, 0x12100e), card = pair(0xfcfbf7, 0x1c1916),
        linen = pair(0xeae4d8, 0x26221e)
    static let ink = pair(0x1a1714, 0xfbf2e5), printBody = pair(0x3a3530, 0xe2d7c8)
    static let ash = pair(0x78716a, 0xbdb1a2), spice = pair(0xab3b12, 0xff9268)
    static let signal = pair(0xff4d00, 0xf05a28), success = pair(0x3a6a4a, 0x95c7a4)
    static let hair = ink.opacity(0.14)
}
extension View {
    func mono(_ size: CGFloat = 12) -> some View {
        font(.system(size: size, weight: .semibold, design: .monospaced))
    }
    func tile(_ fill: Color = .card) -> some View {
        padding(16).frame(maxWidth: .infinity, alignment: .leading).background { Surface(tint: fill) }
    }
    func note() -> some View {
        font(.subheadline).monospacedDigit().foregroundStyle(Color.ash).lineSpacing(4).fixedSize(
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
    var body: some View { Rectangle().fill(heavy ? Color.ink : Color.hair).frame(height: heavy ? 1 : 0.5) }
}
struct Heading: View {
    let title, tag: String
    init(_ title: String, _ tag: String = "") {
        self.title = title
        self.tag = tag
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if !tag.isEmpty { Text(tag).font(.subheadline).foregroundStyle(Color.ash) }
            Text(title).font(.largeTitle.weight(.heavy)).tracking(-1.1).foregroundStyle(Color.ink)
                .accessibilityAddTraits(.isHeader)
        }.frame(maxWidth: .infinity, alignment: .leading)
    }
}
struct ActionStyle: ButtonStyle {
    var primary = true
    var compact = false
    @Environment(\.isEnabled) var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(compact ? .subheadline.weight(.semibold) : .headline)
            .padding(.horizontal, compact ? 17 : 12).frame(
                maxWidth: compact ? nil : .infinity, minHeight: compact ? 44 : 48
            )
            .foregroundStyle(primary ? Color(red: 0.99, green: 0.97, blue: 0.93) : Color.ink)
            .background { Surface(finish: primary ? .button : .well, radius: 10) }
            .opacity(!enabled ? 0.4 : configuration.isPressed ? 0.88 : 1)
            .modifier(PaperPress(pressed: configuration.isPressed))
    }
}
struct Search: View {
    @Binding var text: String
    let hint: String
    var body: some View {
        HStack {
            Image(systemName: "magnifyingglass")
            TextField(hint, text: $text, prompt: Text(hint).foregroundStyle(Color.pair(0x655d55, 0xbdb1a2)))
                .autocorrectionDisabled()
            if !text.isEmpty {
                Button("清除", systemImage: "xmark.circle.fill") { text = "" }.labelStyle(.iconOnly)
            }
        }.padding(.horizontal, 14).frame(minHeight: 46).foregroundStyle(Color.printBody).background {
            Surface(finish: .well, radius: 11)
        }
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
                        Text(title).font(.subheadline.weight(selection == key ? .semibold : .regular))
                            .foregroundStyle(selection == key ? Color.ink : Color.ash)
                            .padding(.horizontal, 7).frame(minHeight: 44)
                            .overlay(alignment: .bottom) {
                                if selection == key {
                                    Capsule().fill(Color.signal).frame(height: 2).matchedGeometryEffect(
                                        id: "pick", in: marker)
                                }
                            }
                            .contentShape(Rectangle())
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
            .scrollDismissesKeyboard(.interactively).background { Cotton().ignoresSafeArea() }
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭", systemImage: "xmark") { dismiss() }
                }
            }
        }.tint(Color.spice).foregroundStyle(Color.ink).monospacedDigit()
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

// Keep the scroll viewport and navigation in separate, non-overlapping regions.
struct StudyNavigation: View {
    @Binding var selection: Int
    @Environment(\.kitReduce) var reduce
    @Namespace private var cursor
    @AppStorage("haptics") var haptics = true
    private let tabs = [
        ("首页", "house"), ("资料库", "books.vertical"), ("刷题", "pencil.and.list.clipboard"),
        ("范围墙", "square.grid.2x2"), ("我的", "person"),
    ]
    var body: some View {
        HStack(spacing: 0) {
            ForEach(tabs.indices, id: \.self) { i in
                let active = selection == i
                Button {
                    selection = i
                } label: {
                    VStack(spacing: 5) {
                        Image(systemName: tabs[i].1).symbolVariant(active ? .fill : .none).font(
                            .system(size: 21, weight: .medium)
                        ).frame(height: 24)
                        Text(tabs[i].0).font(.caption.weight(active ? .semibold : .regular))
                    }.frame(maxWidth: .infinity, minHeight: 58).contentShape(Rectangle())
                        .foregroundStyle(active ? Color.spice : Color.ash)
                        .overlay(alignment: .top) {
                            if active {
                                RoundedRectangle(cornerRadius: 1, style: .continuous).fill(Color.signal)
                                    .frame(width: 26, height: 2).matchedGeometryEffect(id: "tab", in: cursor)
                                    .offset(y: -5)
                            }
                        }
                }.buttonStyle(.plain).accessibilityLabel(tabs[i].0).accessibilityIdentifier("nav.\(i)")
                    .accessibilityAddTraits(active ? .isSelected : [])
            }
        }.padding(.top, 5).padding(.horizontal, 6).dynamicTypeSize(...DynamicTypeSize.xxxLarge)
            .background(Color.card.ignoresSafeArea(edges: .bottom))
            .overlay(alignment: .top) { Rule() }
            .animation(reduce ? nil : .spring(response: 0.36, dampingFraction: 0.84), value: selection)
            .sensoryFeedback(.impact(weight: .light), trigger: selection) { _, _ in haptics }
    }
}

struct TouchStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
            .opacity(configuration.isPressed ? 0.5 : 1)
    }
}

struct StudyRow<Trailing: View>: View {
    let title: String, summary: String
    @ViewBuilder let trailing: () -> Trailing
    var body: some View {
        VStack(spacing: 0) {
            HStack(alignment: .firstTextBaseline, spacing: 14) {
                VStack(alignment: .leading, spacing: 7) {
                    Text(title).font(.body.weight(.semibold)).tracking(-0.25).foregroundStyle(Color.ink)
                        .fixedSize(horizontal: false, vertical: true)
                    Text(summary).font(.subheadline).monospacedDigit().foregroundStyle(Color.ash)
                }.frame(maxWidth: .infinity, alignment: .leading)
                trailing()
            }.padding(.vertical, 19)
            Rule()
        }.contentShape(Rectangle())
    }
}
