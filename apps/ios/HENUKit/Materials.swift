import SwiftUI

// Generate a stationary, repeatable paper sample once, outside the animation loop.
enum PaperGrain {
    static func makePixels(side: Int) -> [UInt8] {
        var seed: UInt64 = 0x4845_4e55
        func sample() -> UInt8 {
            seed = seed &* 6_364_136_223_846_793_005 &+ 1_442_695_040_888_963_407
            return UInt8(truncatingIfNeeded: seed >> 56)
        }
        var pixels = (0..<side * side).map { _ in sample() }
        for _ in 0..<(pixels.count / 32) {
            let start = Int(seed % UInt64(pixels.count))
            let shade = sample()
            let stride = sample() < 120 ? 1 : side
            for i in 0...Int(sample() % 5) {
                pixels[(start + i * stride) % pixels.count] = shade
            }
        }
        return pixels
    }
    static let tile: CGImage? = {
        let side = 384
        guard let data = CGDataProvider(data: Data(makePixels(side: side)) as CFData) else { return nil }
        return CGImage(
            width: side, height: side, bitsPerComponent: 8, bitsPerPixel: 8, bytesPerRow: side,
            space: CGColorSpaceCreateDeviceGray(), bitmapInfo: [], provider: data, decode: nil,
            shouldInterpolate: false, intent: .defaultIntent)
    }()
}

struct Cotton: View {
    @Environment(\.colorScheme) var scheme
    @Environment(\.displayScale) var scale
    var body: some View {
        Color.paper.overlay {
            if let tile = PaperGrain.tile {
                Image(decorative: tile, scale: scale).resizable(resizingMode: .tile).interpolation(.none)
                    .opacity(scheme == .dark ? 0.02 : 0.027)
            }
        }.accessibilityHidden(true).allowsHitTesting(false)
    }
}

enum Finish { case card, well, invitation, button }

struct Surface: View {
    @Environment(\.colorScheme) var scheme
    var finish: Finish = .card
    var radius: CGFloat = 14
    var tint: Color?
    private var dark: Bool { scheme == .dark }
    private var shadow: Color { Color.pair(0x1a1714, 0x000000) }
    private var rim: Color { Color.pair(0x1a1714, 0xfff4e6) }
    private var shine: Color { Color.pair(0xffffff, 0xfff4e6) }
    var body: some View {
        let shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
        if finish == .card || finish == .button {
            let button = finish == .button
            let fill = tint ?? (button ? Color.pair(0x211e1a, 0x38312b) : Color.card)
            shape.fill(fill)
                .overlay {
                    if button {
                        shape.fill(
                            LinearGradient(
                                colors: [.white.opacity(0.07), .clear, .black.opacity(0.12)],
                                startPoint: .top, endPoint: .bottom))
                    }
                }
                .overlay { shape.strokeBorder(rim.opacity(dark ? 0.04 : 0.08), lineWidth: 0.5) }
                .overlay {
                    shape.strokeBorder(shine.opacity(button ? 0.23 : dark ? 0.09 : 0.85), lineWidth: 0.5)
                        .mask(
                            LinearGradient(
                                colors: [.white, .clear], startPoint: .top, endPoint: .init(x: 0.5, y: 0.34)))
                }
                .shadow(color: shadow.opacity(dark ? 0.24 : 0.04), radius: 2, y: 1)
                .shadow(
                    color: shadow.opacity(dark ? 0.18 : 0.035), radius: button ? 7 : 22, y: button ? 3 : 8)
        } else {
            let invite = finish == .invitation
            shape.fill(
                (invite ? Color.linen.opacity(0.52) : Color.linen)
                    .shadow(.inner(color: shadow.opacity(dark ? 0.34 : 0.07), radius: 2, y: 1))
                    .shadow(.inner(color: shine.opacity(dark ? 0.05 : 0.58), radius: 0.6, y: -1))
            )
            .overlay {
                if invite {
                    shape.strokeBorder(
                        rim.opacity(0.14), style: StrokeStyle(lineWidth: 0.65, lineCap: .round, dash: [3, 4]))
                }
            }
        }
    }
}

struct PaperPress: ViewModifier {
    let pressed: Bool
    var row = false
    @Environment(\.kitReduce) var reduce
    @AppStorage("haptics") var haptics = true
    func body(content: Content) -> some View {
        content
            .scaleEffect(reduce || !pressed ? 1 : row ? 0.99 : 0.97)
            .offset(y: pressed && !reduce && !row ? 1.25 : 0)
            .animation(
                reduce ? nil : .spring(response: pressed ? 0.18 : 0.33, dampingFraction: 0.76), value: pressed
            )
            .sensoryFeedback(.impact(weight: .light), trigger: pressed) { _, down in down && haptics && !row }
    }
}
struct PlateStyle: ButtonStyle {
    var row = false
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.background {
            if row {
                RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Color.linen)
                    .padding(.horizontal, -10).opacity(configuration.isPressed ? 1 : 0)
            }
        }.modifier(PaperPress(pressed: configuration.isPressed, row: row))
    }
}
