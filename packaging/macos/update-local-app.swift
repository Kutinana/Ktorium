import AppKit

func fail(_ message: String) -> Never {
    FileHandle.standardError.write(Data((message + "\n").utf8))
    exit(1)
}

let staged = URL(fileURLWithPath: CommandLine.arguments[1], isDirectory: true)
let target = URL(fileURLWithPath: CommandLine.arguments[2], isDirectory: true)
let identifier = "ink.ktory.ktorium"
let exists = FileManager.default.fileExists(atPath: target.path)
if exists {
    guard (try? target.resourceValues(forKeys: [.isSymbolicLinkKey]).isSymbolicLink) == false,
          let bundle = Bundle(url: target), bundle.bundleIdentifier == identifier,
          bundle.executableURL?.lastPathComponent == "Ktorium" else {
        fail("Refusing to replace an unrelated app or symbolic link at \(target.path).")
    }
    let running = NSRunningApplication.runningApplications(withBundleIdentifier: identifier)
    if running.contains(where: { $0.bundleURL?.resolvingSymlinksInPath().path == target.resolvingSymlinksInPath().path }) {
        fail("Quit \(target.path) before updating it.")
    }
}

// The caller removes the staging directory, which holds the old bundle after a swap.
let flags = UInt32(exists ? RENAME_SWAP : RENAME_EXCL)
if renamex_np(staged.path, target.path, flags) != 0 {
    fail("Could not install \(target.path): \(String(cString: strerror(errno)))")
}
