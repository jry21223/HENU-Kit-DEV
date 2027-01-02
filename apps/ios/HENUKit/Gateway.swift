import Foundation
import Security

struct Account: Decodable {
    let user_id, expires_at: String
    let display_name: String?
    static func email(_ raw: String) -> String? {
        let part = raw.trim.lowercased()
        guard part.wholeMatch(of: /[a-z0-9][a-z0-9._+\-]{0,63}(@henu\.edu\.cn)?/) != nil else { return nil }
        return part.contains("@") ? part : part + "@henu.edu.cn"
    }
}

private enum Vault {
    static let name = "__Host-henukit_portal_session"
    static var query: [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: Gateway.origin,
            kSecAttrAccount as String: name,
        ]
    }
    static func erase() throws {
        let result = SecItemDelete(query as CFDictionary)
        guard result == errSecSuccess || result == errSecItemNotFound else { throw KitError.storage }
    }
    static func save(_ cookie: HTTPCookie?) throws {
        guard let cookie, cookie.name == name, cookie.isSecure, cookie.path == "/",
            cookie.domain == Gateway.host
        else { throw KitError.storage }
        try erase()
        var q = query
        q[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        q[kSecValueData as String] = Data(cookie.value.utf8)
        guard SecItemAdd(q as CFDictionary, nil) == errSecSuccess else { throw KitError.storage }
    }
    static func read() -> HTTPCookie? {
        var q = query
        q[kSecReturnData as String] = true
        var result: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &result) == errSecSuccess, let data = result as? Data
        else { return nil }
        return HTTPCookie(properties: [
            .name: name, .value: String(decoding: data, as: UTF8.self), .domain: Gateway.host, .path: "/",
            .secure: "TRUE",
        ])
    }
}

private final class RedirectPolicy: NSObject, URLSessionTaskDelegate {
    func urlSession(
        _ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest, completionHandler: @escaping @Sendable (URLRequest?) -> Void
    ) {
        completionHandler(request.url.map(Gateway.trusted) == true ? request : nil)
    }
}

struct NoUnanswered: Error {}
actor Gateway {
    static func noUnanswered(_ status: Int, _ data: Data) -> Bool {
        struct Failure: Decodable { let error: String }
        return status == 409
            && (try? JSONDecoder().decode(Failure.self, from: data).error) == "no_unanswered_questions"
    }
    static let base: URL = {
        guard let raw = Bundle.main.object(forInfoDictionaryKey: "HENUKitAPIBaseURL") as? String,
            let u = URL(string: raw), u.scheme == "https", u.host != nil, u.user == nil, u.password == nil,
            u.path.isEmpty || u.path == "/", u.query == nil, u.fragment == nil
        else { preconditionFailure("Check HENUKIT_API_BASE_URL") }
        return u
    }()
    static let origin = String(base.absoluteString.dropLast(base.absoluteString.hasSuffix("/") ? 1 : 0))
    static let host = base.host!
    static func trusted(_ url: URL) -> Bool {
        url.scheme == "https" && url.host == Gateway.host && (url.port ?? 443) == (base.port ?? 443)
            && url.user == nil
    }
    static func url(_ route: String) -> URL { URL(string: origin + "/api/v1/" + route)! }
    private let session: URLSession
    private let cookies: HTTPCookieStorage
    init() {
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 25
        config.urlCache = nil
        let jar = config.httpCookieStorage!
        if let cookie = Vault.read() { jar.setCookie(cookie) }
        cookies = jar
        session = URLSession(configuration: config, delegate: RedirectPolicy(), delegateQueue: nil)
    }

    private func request(_ route: String, _ method: String = "GET", _ body: Data? = nil, _ key: String? = nil)
        -> URLRequest
    {
        var req = URLRequest(url: Self.url(route))
        req.httpMethod = method
        req.httpBody = body
        req.setValue(Self.origin, forHTTPHeaderField: "Origin")
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        if method != "GET" { req.setValue("application/json", forHTTPHeaderField: "Content-Type") }
        if let key { req.setValue(key, forHTTPHeaderField: "Idempotency-Key") }
        return req
    }
    private func validate(_ response: URLResponse) throws {
        switch (response as? HTTPURLResponse)?.statusCode ?? 0 {
        case 200...299: return
        case 401: throw KitError.login
        case 429: throw KitError.limited
        default: throw KitError.unavailable
        }
    }
    func bytes(_ route: String, _ method: String = "GET", _ body: Data? = nil, key: String? = nil)
        async throws -> Data
    {
        let (data, response) = try await session.data(for: request(route, method, body, key))
        if route == "practice/sessions",
            Self.noUnanswered((response as? HTTPURLResponse)?.statusCode ?? 0, data)
        {
            throw NoUnanswered()
        }
        try validate(response)
        return data
    }
    func read<T: Decodable & Sendable>(
        _ route: String, _ type: T.Type, _ method: String = "GET", _ body: Data? = nil, key: String? = nil
    ) async throws -> T {
        let data = try await bytes(route, method, body, key: key)
        return try JSONDecoder().decode(Payload<T>.self, from: data).data
    }
    func preview(_ id: String) async throws -> URL {
        var req = request("library/materials/" + id + "/preview")
        req.setValue("application/pdf", forHTTPHeaderField: "Accept")
        let (url, response) = try await session.download(for: req)
        try validate(response)
        guard response.mimeType == "application/pdf" else { throw KitError.invalid }
        return url
    }
    func account() async throws -> Account {
        do {
            let data = try await bytes("session")
            let user = try JSONDecoder().decode(Account.self, from: data)
            guard !user.user_id.isEmpty else { throw KitError.invalid }
            return user
        } catch KitError.login {
            try Vault.erase()
            throw KitError.login
        }
    }
    private let oauth = "/api/v1/auth/login?return_to=%2Faccount"
    private func form(_ route: String, _ fields: [String: String]) async throws {
        var req = request("", "POST")
        req.url = URL(string: Self.origin + "/account-auth/login/" + route)
        req.setValue("application/x-www-form-urlencoded", forHTTPHeaderField: "Content-Type")
        req.setValue("status", forHTTPHeaderField: "X-Henukit-Form-Response")
        var parts = URLComponents()
        parts.queryItems = fields.map { URLQueryItem(name: $0.key, value: $0.value) }
        req.httpBody = parts.percentEncodedQuery?.replacingOccurrences(of: "+", with: "%2B").data(
            using: .utf8)
        let (_, response) = try await session.data(for: req)
        try validate(response)
        guard (response as? HTTPURLResponse)?.statusCode == 204 else { throw KitError.invalid }
    }
    func sendCode(_ email: String) async throws -> String {
        struct Bootstrap: Decodable { let flow, csrf_token: String }
        var req = request("")
        req.url = URL(string: Self.origin + "/account-auth/account/bootstrap?flow=login")
        let (data, response) = try await session.data(for: req)
        try validate(response)
        let b = try JSONDecoder().decode(Payload<Bootstrap>.self, from: data).data
        guard b.flow == "login", b.csrf_token.count >= 32 else { throw KitError.invalid }
        try await form("code", ["email": email, "csrf_token": b.csrf_token, "return_to": oauth])
        return b.csrf_token
    }
    func verify(_ email: String, _ code: String, _ csrf: String) async throws -> Account {
        try await form("verify", ["email": email, "code": code, "csrf_token": csrf, "return_to": oauth])
        var req = request("")
        req.url = URL(string: Self.origin + oauth)
        req.setValue("text/html", forHTTPHeaderField: "Accept")
        _ = try await session.data(for: req)
        let profile = try await account()
        do { try Vault.save(cookies.cookies?.first { $0.name == Vault.name }) } catch {
            try? await logout()
            throw error
        }
        return profile
    }
    func logout() async throws {
        defer { cookies.cookies?.forEach { cookies.deleteCookie($0) } }
        try Vault.erase()
        _ = try? await bytes("session/logout", "POST")
        var req = request("", "POST", Data(#"{"all_sessions":false}"#.utf8))
        req.url = URL(string: Self.origin + "/account-auth/api/v1/sessions/revoke")
        req.timeoutInterval = 3
        _ = try? await session.data(for: req)
    }
    func ask(_ data: Data, append: @MainActor @Sendable (String) async -> Void) async throws {
        var req = request("practice/ask-ai", "POST", data)
        req.setValue("text/event-stream, application/json", forHTTPHeaderField: "Accept")
        let (stream, response) = try await session.bytes(for: req)
        try validate(response)
        if response.mimeType == "application/json" {
            struct Reply: Decodable { let reply: String }
            var json = Data()
            for try await byte in stream { json.append(byte) }
            let reply = try JSONDecoder().decode(Payload<Reply>.self, from: json).data.reply
            guard !reply.isEmpty else { throw KitError.stream }
            await append(reply)
            return
        }
        var events = Events()
        var received = false
        for try await line in stream.lines {
            try Task.checkCancellation()
            if let text = try events.read(line), !text.isEmpty {
                received = true
                await append(text)
            }
        }
        if !received || !events.finished { throw KitError.stream }
    }
}
