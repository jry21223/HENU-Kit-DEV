import SwiftUI
import simd

// A (2,3) torus knot and a latitude-longitude sphere, projected from model space.
private struct Wire {
    typealias Point = SIMD3<Double>
    var points = [Point]()
    var edges = [SIMD2<Int>]()
    static let knot = Wire(sphere: false), globe = Wire(sphere: true)
    init(sphere: Bool) {
        let n = sphere ? 14 : 72
        let m = sphere ? 9 : 8
        func path(_ t: Double) -> Point {
            let r = 1 + 0.5 * cos(3 * t)
            return Point(r * cos(2 * t), r * sin(2 * t), 0.5 * sin(3 * t))
        }
        for i in 0..<n {
            let t = 2 * Double.pi * Double(i) / Double(n)
            let p = path(t)
            let tangent = simd_normalize(path(t + 0.001) - p)
            let normal = simd_normalize(simd_cross(tangent, Point(0, 0, 1)))
            let bitangent = simd_cross(normal, tangent)
            for j in 0..<m {
                let a = 2 * Double.pi * Double(j) / Double(m)
                let b = Double.pi * (Double(j) / Double(m - 1) - 0.5)
                let point =
                    sphere
                    ? Point(cos(t) * cos(b), sin(t) * cos(b), sin(b)) * 1.18
                    : p + (normal * cos(a) + bitangent * sin(a)) * 0.29
                let id = points.count
                let next = (i + 1) % n * m
                points.append(point)
                edges.append([id, next + j])
                if !sphere || j < m - 1 {
                    edges.append([id, i * m + (j + 1) % m])

                }
            }
        }
    }
    func draw(
        _ context: inout GraphicsContext, scale: Double, spin: Double, tilt: Double, globe: Bool,
        mastery: Double, dark: Bool
    ) {
        let rotation =
            simd_quatd(angle: tilt, axis: [1, 0, 0])
            * simd_quatd(angle: spin, axis: globe ? [0, 0, 1] : simd_normalize(Point(0.35, 0.24, 1)))
        let rotated = points.map { rotation.act($0) }
        let projected = rotated.map { p in
            let perspective = scale * 9 / (9 - p.z)
            return CGPoint(x: p.x * perspective, y: p.y * perspective)
        }
        // Shade each edge from the midpoint's continuous camera depth.
        context.withCGContext { cg in
            cg.setLineCap(.round)
            for edge in edges {
                let z = (rotated[edge.x].z + rotated[edge.y].z) * 0.5
                let tone = WireDepth(z: z)
                let reflection = pow(max(0, 1 - abs(z - 0.48) * 1.6), 2)
                if dark {
                    cg.setStrokeColor(
                        red: 0.93, green: 0.73 + 0.1 * reflection, blue: 0.5 + 0.22 * reflection,
                        alpha: tone.opacity)
                } else {
                    cg.setStrokeColor(
                        red: 0.24 + 0.35 * reflection, green: 0.16 + 0.15 * reflection,
                        blue: 0.09 + 0.06 * reflection, alpha: tone.opacity)
                }
                cg.setLineWidth(tone.width)
                cg.move(to: projected[edge.x])
                cg.addLine(to: projected[edge.y])
                cg.strokePath()
            }
        }
        if globe {
            for i in 0..<2 {
                var orbit = Path()
                let r = scale * (1.32 + Double(i) * 0.21)
                orbit.addArc(
                    center: .zero, radius: r, startAngle: .zero, endAngle: .degrees(360), clockwise: false)
                var c = context
                c.rotate(by: .radians(Double(i) * 1.04 + spin * 0.28))
                c.scaleBy(x: 1, y: 0.40 + 0.10 * cos(spin))
                c.stroke(orbit, with: .color(.spice.opacity(0.44)), lineWidth: 0.9)
                c.stroke(orbit.trimmedPath(from: 0, to: mastery), with: .color(.signal), lineWidth: 5)
            }
        }
        // Pin the markers to model vertices, so highlights follow the drag.
        for index in [points.count / 8, points.count * 5 / 8] {
            let p = projected[index]
            let z = rotated[index].z
            let r = (globe ? 2.55 : 3.1) + z * 0.7
            var dot = context
            dot.translateBy(x: p.x, y: p.y)
            dot.opacity = min(1, max(0.38, 0.80 + z * 0.3))
            let bounds = CGRect(x: -r, y: -r, width: 2 * r, height: 2 * r)
            dot.fill(
                Path(ellipseIn: bounds.insetBy(dx: -9, dy: -9)),
                with: .radialGradient(
                    Gradient(colors: [.signal.opacity(0.44), .clear]), center: .zero, startRadius: 0,
                    endRadius: 11))
            dot.fill(Path(ellipseIn: bounds), with: .color(.signal))
            dot.fill(
                Path(ellipseIn: CGRect(x: -r * 0.52, y: -r * 0.65, width: r * 0.72, height: r * 0.48)),
                with: .color(.white.opacity(0.68)))
        }
    }
}

private struct Projection: View, Animatable {
    let globe: Bool, mastery: Double, reduce: Bool
    nonisolated var tilt: CGSize
    nonisolated var animatableData: CGSize.AnimatableData {
        get { tilt.animatableData }
        set { tilt.animatableData = newValue }
    }
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var phase
    var body: some View {
        TimelineView(.animation(minimumInterval: 1 / 120, paused: reduce || phase != .active)) { time in
            let t = reduce ? 0 : time.date.timeIntervalSinceReferenceDate
            Canvas { ctx, size in
                let scale = min(size.width, size.height) / 4.04
                let lift = 2.5 * sin(t * 1.18)
                ctx.translateBy(x: size.width / 2, y: size.height / 2)
                var shade = ctx
                shade.translateBy(x: 0, y: size.height * 0.421)
                shade.scaleBy(x: 1, y: 0.13)
                let radius = scale * (1.42 + 0.04 * lift)
                shade.fill(
                    Path(ellipseIn: CGRect(x: -radius, y: -radius, width: radius * 2, height: radius * 2)),
                    with: .radialGradient(
                        Gradient(colors: [Color.black.opacity(scheme == .dark ? 0.55 : 0.15), .clear]),
                        center: .zero, startRadius: 0, endRadius: radius))
                ctx.translateBy(x: 0, y: lift - size.height * 0.035)
                let spin = 0.3 + t * 0.16 + tilt.width / 99
                let incline = (globe ? 0.85 : 0.47) + 0.12 * sin(t * 0.55) + tilt.height / 115
                (globe ? Wire.globe : Wire.knot).draw(
                    &ctx, scale: scale, spin: spin, tilt: incline, globe: globe, mastery: mastery,
                    dark: scheme == .dark)
            }
        }
    }
}

struct Mesh: View {
    var globe = false, mastery = 0.0
    @Environment(\.kitReduce) var reduce
    @GestureState(resetTransaction: Transaction(animation: .interpolatingSpring(stiffness: 140, damping: 16)))
    private var tilt = CGSize.zero
    var body: some View {
        Projection(globe: globe, mastery: mastery, reduce: reduce, tilt: reduce ? .zero : tilt)
            .contentShape(Rectangle())
            .simultaneousGesture(
                DragGesture().updating($tilt) { drag, state, _ in
                    if !reduce { state = drag.translation }
                }
            )
            .accessibilityHidden(true)
    }
}
struct OrangeRun: View {
    @Environment(\.kitReduce) var reduce
    @AppStorage("haptics") var haptics = true
    @State var burst = 0
    @State var start = Date.distantPast
    private let marks = ["preparatory_school", "south_gate", "youlan_hall", "auditorium"]
    var body: some View {
        TimelineView(.animation(minimumInterval: 1 / 60, paused: reduce)) { clock in
            let elapsed = clock.date.timeIntervalSince(start)
            let t = reduce ? 0.5 : clock.date.timeIntervalSinceReferenceDate
            Canvas { ctx, size in
                let w = size.width / 4
                let y = size.height - 2
                let f = t.truncatingRemainder(dividingBy: 4)
                let u = f - floor(f)
                let x = w * (f + 0.5)
                let h = 4 * u * (1 - u)
                for i in marks.indices {
                    let image = ctx.resolve(Image(marks[i]))
                    let height = w * 0.74 * image.size.height / max(image.size.width, 1)
                    ctx.draw(
                        image,
                        in: CGRect(x: w * (Double(i) + 0.13), y: y - height, width: w * 0.74, height: height))
                }
                let radius = 8.5
                for px in [x, x - size.width] {
                    var c = ctx
                    c.translateBy(x: px, y: y - 43 - 29 * h)
                    if elapsed < 3 && !reduce {
                        for _ in 0..<12 {
                            c.rotate(by: .degrees(30))
                            let r = 12 + 24 * elapsed.truncatingRemainder(dividingBy: 1)
                            c.fill(
                                Path(ellipseIn: CGRect(x: r, y: 0, width: 3, height: 3)),
                                with: .color(.signal))
                        }
                    }
                    c.scaleBy(x: 1.17 - 0.17 * h, y: 0.81 + 0.19 * h)
                    c.fill(
                        Path(ellipseIn: CGRect(x: -radius, y: -radius, width: 17, height: 17)),
                        with: .color(.signal))
                    c.rotate(by: .radians(0.6))
                    c.fill(
                        Path(ellipseIn: CGRect(x: -3, y: -14, width: 6, height: 8)), with: .color(.success))
                }
            }
        }.frame(height: 92).overlay(alignment: .bottom) { Rule() }.contentShape(Rectangle())
            .onTapGesture(count: 2) { celebrate() }.accessibilityElement(children: .ignore)
            .accessibilityLabel("橙子跑道，双击查看祝福").accessibilityAddTraits(.isButton).accessibilityAction {
                celebrate()
            }
            .sensoryFeedback(.success, trigger: burst) { _, n in haptics && n > 0 }
            .task(id: burst) {
                if burst > 0 {
                    do {
                        try await Task.sleep(for: .seconds(3))
                        burst = 0
                    } catch {}
                }
            }
        Text(burst > 0 ? "祝大家考试顺利！" : "学生自主运营 · 非河南大学官方项目")
            .font(.caption.weight(burst > 0 ? .semibold : .regular)).foregroundStyle(
                burst > 0 ? Color.spice : Color.ash
            )
            .frame(maxWidth: .infinity).contentTransition(reduce ? .identity : .opacity)
    }
    func celebrate() {
        start = Date()
        burst += 1
    }
}

struct WireDepth {
    let opacity: Double
    let width: Double
    init(z: Double) {
        let depth = min(1, max(0, 0.5 + z / 3.3))
        let intensity = depth * depth * (3 - 2 * depth)
        opacity = 0.12 + 0.82 * intensity
        width = 0.32 + 0.62 * intensity
    }
}
