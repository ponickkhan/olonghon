import Foundation

// A trusted host owns both anonymous pipes. Never forward agent frames here.
struct Reply: Decodable {
    let State: String
    let ID: Int
    let Result: Filtered?
    let Events: [Event]?
    struct Filtered: Decodable { let Rows: [[String: String]]? }
    struct Event: Decodable { let Reason: String }
}
enum ProtocolError: Error { case invalidReply }

guard CommandLine.arguments.count == 2 else { throw ProtocolError.invalidReply }
let child = Process()
child.executableURL = URL(fileURLWithPath: CommandLine.arguments[1])
child.environment = [:]
let input = Pipe(), output = Pipe()
child.standardInput = input
child.standardOutput = output
try child.run()
// Bound the entire disposable run, including stalled replies and shutdown.
DispatchQueue.global().asyncAfter(deadline: .now() + 15) {
    if child.isRunning { child.terminate() }
}
defer { if child.isRunning { child.terminate() } }

func receive(_ expected: String, _ id: Int = 0) throws -> Reply {
    var data = Data()
    while data.count < 65536 {
        guard let byte = try output.fileHandleForReading.read(upToCount: 1)?.first else {
            throw ProtocolError.invalidReply
        }
        if byte == 10 {
            let reply = try JSONDecoder().decode(Reply.self, from: data)
            guard reply.State == expected, reply.ID == id else { throw ProtocolError.invalidReply }
            return reply
        }
        data.append(byte)
    }
    throw ProtocolError.invalidReply
}

@discardableResult
func request(_ command: String, _ expected: String, _ id: Int = 0,
             capability: String = "", value: String = "") throws -> Reply {
    let frame: [String: Any] = ["Command": command, "ID": id, "Capability": capability, "Value": value]
    var data = try JSONSerialization.data(withJSONObject: frame)
    data.append(10)
    try input.fileHandleForWriting.write(contentsOf: data)
    return try receive(expected, id)
}

_ = try receive("ready")
try request("register", "registered")
// Synthetic UI approvals. Real integrations obtain these from the operator.
try request("approve", "authorized")
try request("read", "host_read", 1, capability: "server.health")
// The native adapter owns the fixture and releases only the approved value.
let read = try request("return", "authorized", 1, value: "offline")
guard read.Result?.Rows == [["state": "offline", "owner": "[masked]"]] else { throw ProtocolError.invalidReply }
try request("read", "scope_required", 2, capability: "service.status")
try request("expand", "authorized")
try request("read", "host_read", 3, capability: "service.status")
let cancelled = try request("cancel", "interrupted", 3)
guard cancelled.Result?.Rows == nil else { throw ProtocolError.invalidReply }
try request("read", "host_read", 4, capability: "server.health")
try request("revoke", "grant_revoked", 4)
try request("read", "grant_revoked", 5, capability: "server.health")
let audit = try request("history", "history")
guard let events = audit.Events, events.contains(where: { $0.Reason == "interrupted" }) else {
    throw ProtocolError.invalidReply
}
try input.fileHandleForWriting.close()
child.waitUntilExit()
guard child.terminationStatus == 0 else { throw ProtocolError.invalidReply }
print("PASS Swift host · filtered health, expansion, cancellation, revocation, \(events.count) audit events and EOF")
