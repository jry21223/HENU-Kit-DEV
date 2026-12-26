import Foundation

actor Shelf {
    let root: URL
    init(root: URL = URL.cachesDirectory.appendingPathComponent("HENUKit")) { self.root = root }
    private var pdfs: URL { root.appendingPathComponent("PDF") }
    func load<T: Decodable & Sendable>(_ type: T.Type, key: String, fetch: @Sendable () async throws -> Data)
        async throws -> (value: T, cached: Bool)
    {
        let file = root.appendingPathComponent(key + ".json")
        do {
            let data = try await fetch()
            let result = try JSONDecoder().decode(type, from: data)
            try? FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
            try? data.write(to: file, options: .atomic)
            return (result, false)
        } catch {
            guard let data = try? Data(contentsOf: file) else { throw error }
            return (try JSONDecoder().decode(type, from: data), true)
        }
    }
    func pdf(_ id: String, fetch: @Sendable () async throws -> URL) async throws -> URL {
        guard UUID(uuidString: id) != nil else { throw KitError.invalid }
        let target = pdfs.appendingPathComponent(id + ".pdf")
        if FileManager.default.fileExists(atPath: target.path) { return target }
        let temp = try await fetch()
        defer { try? FileManager.default.removeItem(at: temp) }
        let handle = try FileHandle(forReadingFrom: temp)
        defer { try? handle.close() }
        guard try handle.read(upToCount: 5) == Data("%PDF-".utf8) else { throw KitError.invalid }
        try FileManager.default.createDirectory(at: pdfs, withIntermediateDirectories: true)
        if !FileManager.default.fileExists(atPath: target.path) {
            try FileManager.default.moveItem(at: temp, to: target)
        }
        return target
    }
    func saved(_ id: String) -> URL? {
        guard UUID(uuidString: id) != nil else { return nil }
        let url = pdfs.appendingPathComponent(id + ".pdf")
        return FileManager.default.fileExists(atPath: url.path) ? url : nil
    }
    func size() -> Int64 {
        let files =
            (try? FileManager.default.contentsOfDirectory(
                at: pdfs, includingPropertiesForKeys: [.fileSizeKey])) ?? []
        return files.reduce(0) { $0 + Int64((try? $1.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0) }
    }
    func clear() throws {
        if FileManager.default.fileExists(atPath: pdfs.path) { try FileManager.default.removeItem(at: pdfs) }
    }
}
