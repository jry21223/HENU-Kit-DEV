import SwiftUI
import simd

// A (2,3) torus knot and a triangulated sphere, projected from model space.
private struct Wire {
    typealias Point = SIMD3<Double>
    var points = [Point]()
    var edges = [SIMD2<Int>]()
    static let knot = Wire(sphere: false), globe = Wire(sphere: true)
    init(sphere: Bool) {
        let n = sphere ? 20 : 112
        let m = sphere ? 12 : 13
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
                    edges.append([id, next + (j + 1) % m])
                }
            }
        }
    }
    func draw(
        _ context: inout GraphicsContext, scale: Double, spin: Double, tilt: Double, globe: Bool,
        mastery: Double
    ) {
        let rotation =
            simd_quatd(angle: tilt, axis: [1, 0, 0])
            * simd_quatd(angle: spin, axis: globe ? [0, 0, 1] : simd_normalize(Point(0.35, 0.24, 1)))
        func project(_ p: Point) -> CGPoint {
            let q = rotation.act(p)
            return CGPoint(x: q.x * scale, y: q.y * scale)
        }
        let projected = points.map(project)
        var lattice = Path()
        for edge in edges {
            lattice.move(to: projected[edge.x])
            lattice.addLine(to: projected[edge.y])
        }
        context.stroke(lattice, with: .color(.ink.opacity(globe ? 0.45 : 0.40)), lineWidth: 0.5)
        if globe {
            for i in 0...2 {
                var orbit = Path()
                let r = scale * (1.32 + Double(i) * 0.21)
                orbit.addArc(
                    center: .zero, radius: r, startAngle: .zero, endAngle: .degrees(360), clockwise: false)
                var c = context
                c.rotate(by: .radians(Double(i) * 1.04 + spin * 0.28))
                c.scaleBy(x: 1, y: 0.40 + 0.10 * cos(spin))
                c.stroke(orbit, with: .color(.spice.opacity(0.65)), lineWidth: 1.5)
                c.stroke(orbit.trimmedPath(from: 0, to: mastery), with: .color(.signal), lineWidth: 5)
            }
            let r = scale * (0.16 + 0.24 * mastery)
            context.fill(
                Path(ellipseIn: CGRect(x: -r, y: -r, width: 2 * r, height: 2 * r)), with: .color(.signal))
        }
        for i in 0..<4 {
            let a = Double(i) * 1.57 + spin * 0.8
            var cube = Path()
            let k = 0.08 + 0.035 * Double(i)
            let v = (0..<8).map { j in
                project(Point(j & 1 == 0 ? -k : k, j & 2 == 0 ? -k : k, j & 4 == 0 ? -k : k))
            }
            for j in 0..<8 {
                for mask in [1, 2, 4] where j & mask == 0 {
                    cube.move(to: v[j])
                    cube.addLine(to: v[j | mask])
                }
            }
            var c = context
            c.translateBy(x: scale * cos(a) * 1.64, y: scale * sin(a) * 1.38)
            c.stroke(cube, with: .color(.signal), lineWidth: 1.3)
        }
    }
}
struct Mesh: View {
    var globe = false, mastery = 0.0
    @State var tilt = CGSize.zero
    @Environment(\.kitReduce) var reduce
    @Environment(\.scenePhase) var phase
    var body: some View {
        TimelineView(.animation(minimumInterval: 1 / 120, paused: reduce || phase != .active)) { time in
            let t = reduce ? 0 : time.date.timeIntervalSinceReferenceDate
            Canvas { ctx, size in
                let scale = min(size.width, size.height) / 3.88
                ctx.translateBy(x: size.width / 2, y: size.height / 2 + 4 * sin(t * 1.4))
                let spin = 0.3 + t * 0.19 + tilt.width / 135
                let incline = (globe ? 0.85 : 0.36) + 0.16 * sin(t * 0.55) + tilt.height / 150
                (globe ? Wire.globe : Wire.knot).draw(
                    &ctx, scale: scale, spin: spin, tilt: incline, globe: globe, mastery: mastery)
            }
        }.contentShape(Rectangle()).simultaneousGesture(
            DragGesture().onChanged { if !reduce { tilt = $0.translation } }.onEnded { _ in
                withAnimation(.smooth(duration: 0.65)) { tilt = .zero }
            }
        ).accessibilityHidden(true)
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
        }.frame(height: 92).overlay(alignment: .topLeading) {
            if burst > 0 {
                Text("祝大家考试顺利！").mono(14).padding(6).foregroundStyle(Color.paper).background(Color.ink)
            }
        }.overlay(alignment: .bottom) { Rule() }.contentShape(Rectangle())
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
    }
    func celebrate() {
        start = Date()
        burst += 1
    }
}
