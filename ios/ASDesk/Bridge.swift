import Foundation
import Mobile

struct APIEnvelope<T: Decodable>: Decodable {
    let ok: Bool
    let message: String?
    let data: T?
}

struct MessageEnvelope: Decodable {
    let ok: Bool
    let message: String?
}

enum BridgeError: LocalizedError {
    case message(String)

    var errorDescription: String? {
        switch self {
        case .message(let text): return text
        }
    }
}

enum Bridge {
    static let decoder: JSONDecoder = {
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        return decoder
    }()

    static func decode<T: Decodable>(_ raw: String, as type: T.Type) throws -> T {
        guard let data = raw.data(using: .utf8) else {
            throw BridgeError.message("内核返回了无法读取的文本")
        }
        let envelope = try decoder.decode(APIEnvelope<T>.self, from: data)
        guard envelope.ok else {
            throw BridgeError.message(envelope.message ?? "操作失败")
        }
        guard let value = envelope.data else {
            throw BridgeError.message("内核没有返回数据")
        }
        return value
    }

    static func message(_ raw: String) throws -> String {
        guard let data = raw.data(using: .utf8) else {
            throw BridgeError.message("内核返回了无法读取的文本")
        }
        let envelope = try decoder.decode(MessageEnvelope.self, from: data)
        guard envelope.ok else {
            throw BridgeError.message(envelope.message ?? "操作失败")
        }
        return envelope.message ?? "完成"
    }

    static func appDataDirectory() -> String {
        let base = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
        let dir = base.appendingPathComponent("ASDeskData", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir.path
    }
}
