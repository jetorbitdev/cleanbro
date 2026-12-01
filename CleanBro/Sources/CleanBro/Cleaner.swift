import Foundation
import Darwin
import AppKit

// MARK: - Junk categories

struct JunkItem: Identifiable, Hashable {
    let path: String
    let name: String
    var size: Int64
    var id: String { path }
}

struct JunkCategory: Identifiable {
    let id: String
    let icon: String
    var items: [JunkItem]
    /// The folder couldn't be read (missing Full Disk Access).
    var needsAccess = false

    /// Displayed title, looked up by `id` on every access so it follows the current language.
    var name: String {
        switch id {
        case "cache": L("App Caches", "Cache aplikasi")
        case "logs": L("Logs & Crash Reports", "Log & laporan crash")
        case "dev": L("Developer Data", "Data developer")
        case "dl": L("Incomplete Downloads", "Unduhan tidak lengkap")
        case "leftover": L("App Leftovers", "Sisa aplikasi")
        case "trash": L("Trash Contents", "Isi Sampah")
        default: id
        }
    }

    var note: String? {
        needsAccess ? L("Needs Full Disk Access permission", "Butuh izin Full Disk Access") : nil
    }

    var size: Int64 { items.reduce(0) { $0 + $1.size } }

    var desc: String {
        if let note { return note }
        if items.isEmpty { return L("Already clean", "Sudah bersih") }
        let top = items.prefix(3).map(\.name).joined(separator: ", ")
        let rest = items.count - 3
        return rest > 0 ? L("\(top), and \(rest) more", "\(top), dan \(rest) lainnya") : top
    }
}

enum JunkScanner {
    private struct Def {
        let id: String, icon: String
        let roots: [String]
        var match: ((String) -> Bool)? = nil
        /// Finds the items itself instead of listing `roots`.
        var collect: (() -> [(path: String, name: String)])? = nil
    }

    private static var defs: [Def] {
        let h = NSHomeDirectory()
        return [
            Def(id: "cache", icon: "shippingbox",
                roots: [h + "/Library/Caches"]),
            Def(id: "logs", icon: "doc.text.magnifyingglass",
                roots: [h + "/Library/Logs"]),
            Def(id: "dev", icon: "hammer",
                roots: [h + "/Library/Developer/Xcode/DerivedData",
                        h + "/Library/Developer/Xcode/iOS DeviceSupport",
                        h + "/Library/Developer/CoreSimulator/Caches",
                        h + "/.npm/_cacache",
                        h + "/.gradle/caches",
                        h + "/.cache"]),
            Def(id: "dl", icon: "arrow.down.circle.dotted",
                roots: [h + "/Downloads"],
                match: { n in
                    let ext = (n as NSString).pathExtension.lowercased()
                    return ["crdownload", "part", "partial", "download", "opdownload"].contains(ext)
                }),
            Def(id: "leftover", icon: "app.dashed",
                roots: [], collect: Leftovers.collect),
            Def(id: "trash", icon: "trash",
                roots: [h + "/.Trash"]),
        ]
    }

    /// Finds deletable items. Each top-level child of a junk root is one item.
    static func scan(progress: ScanProgress) -> [JunkCategory] {
        var cats: [JunkCategory] = []
        var candidates: [(cat: Int, path: String, name: String)] = []

        for def in defs {
            var unreadable = false
            for c in def.collect?() ?? [] {
                candidates.append((cats.count, c.path, c.name))
            }
            for root in def.roots {
                var st = stat()
                guard lstat(root, &st) == 0 else { continue }
                guard let names = FS.list(root) else { unreadable = true; continue }
                let multi = def.roots.count > 1
                for n in names where n != ".DS_Store" && n != ".localized" {
                    if let m = def.match, !m(n) { continue }
                    let label = multi ? "\((root as NSString).lastPathComponent)/\(n)" : n
                    candidates.append((cats.count, FS.join(root, n), label))
                }
            }
            cats.append(JunkCategory(id: def.id, icon: def.icon, items: [], needsAccess: unreadable))
        }

        progress.setTotal(candidates.count)
        // -1 = not (fully) measured; such items are left out of a cancelled scan
        var sizes = [Int64](repeating: -1, count: candidates.count)
        sizes.withUnsafeMutableBufferPointer { buf in
            let b = buf
            DispatchQueue.concurrentPerform(iterations: candidates.count) { i in
                if progress.isCancelled { return }
                let size = FS.usage(candidates[i].path, progress: progress).size
                if progress.isCancelled { return }   // stopped midway: size is incomplete
                b[i] = size
                progress.step(candidates[i].path)
            }
        }

        for (i, c) in candidates.enumerated() where sizes[i] > 0 {
            cats[c.cat].items.append(JunkItem(path: c.path, name: c.name, size: sizes[i]))
        }
        for i in cats.indices { cats[i].items.sort { $0.size > $1.size } }
        return cats
    }
}

// MARK: - App leftovers

/// Copies of apps that browsers and their updaters make and then forget to remove.
/// Only things nothing can still be using are listed.
enum Leftovers {
    typealias Item = (path: String, name: String)

    static func collect() -> [Item] {
        codeSignClones() + updaterPayloads() + updaterTemp()
    }

    /// $TMPDIR (…/T) of this user; its sibling …/X holds the code-sign clones.
    private static var userTemp: String {
        var buf = [CChar](repeating: 0, count: Int(PATH_MAX))
        if confstr(_CS_DARWIN_USER_TEMP_DIR, &buf, buf.count) > 0 {
            return (String(cString: buf) as NSString).standardizingPath
        }
        return (NSTemporaryDirectory() as NSString).standardizingPath
    }

    private static func born(_ path: String) -> Date? {
        var st = stat()
        guard lstat(path, &st) == 0 else { return nil }
        return Date(timeIntervalSince1970: TimeInterval(st.st_birthtimespec.tv_sec))
    }

    /// Name of the first app bundle directly inside `dir` ("Microsoft Edge.app.bundle" → "Microsoft Edge").
    private static func appName(in dir: String) -> String? {
        for n in FS.list(dir) ?? [] {
            for ext in [".app.bundle", ".app"] where n.hasSuffix(ext) {
                return String(n.dropLast(ext.count))
            }
        }
        return nil
    }

    /// Chromium browsers (Chrome, Edge, Brave…) clone their whole app into
    /// …/X/<bundle id>.code_sign_clone/code_sign_clone.XXXXXX at launch, so an update
    /// can't break the running copy's signature, and remove it on a normal quit.
    /// A crash or force quit leaves the clone behind: a full app copy each time.
    static func codeSignClones() -> [Item] {
        let x = ((userTemp as NSString).deletingLastPathComponent as NSString).appendingPathComponent("X")
        let suffix = ".code_sign_clone"
        var out: [Item] = []
        for group in FS.list(x) ?? [] where group.hasSuffix(suffix) {
            let bundleID = String(group.dropLast(suffix.count))
            // a running instance clones itself right after launch: keep every clone made
            // since the oldest running instance started, and anything brand new
            var keepFrom = Date().addingTimeInterval(-600)
            for app in NSRunningApplication.runningApplications(withBundleIdentifier: bundleID) {
                guard let launched = app.launchDate else { keepFrom = .distantPast; break }
                keepFrom = min(keepFrom, launched.addingTimeInterval(-120))
            }
            let dir = FS.join(x, group)
            for c in FS.list(dir) ?? [] where c.hasPrefix("code_sign_clone.") {
                let p = FS.join(dir, c)
                guard let b = born(p), b < keepFrom else { continue }
                let app = appName(in: p) ?? bundleID
                out.append((p, "\(app) · \(L("leftover app copy", "salinan app tertinggal")) · \(Fmt.date(b))"))
            }
        }
        return out
    }

    /// Chromium-style updaters (GoogleUpdater, EdgeUpdater, BraveUpdater…) in
    /// ~/Library/Application Support/<vendor>/<name>Updater.
    private static func updaters() -> [String] {
        let support = NSHomeDirectory() + "/Library/Application Support"
        var out: [String] = []
        for vendor in FS.list(support) ?? [] {
            let v = FS.join(support, vendor)
            for n in FS.list(v) ?? [] where n.hasSuffix("Updater") {
                let u = FS.join(v, n)
                var st = stat()
                if lstat(u + "/apps", &st) == 0 || lstat(u + "/Current", &st) == 0 { out.append(u) }
            }
        }
        return out
    }

    private static func version(_ s: String) -> [Int]? {
        let parts = s.split(separator: ".", omittingEmptySubsequences: false)
        guard parts.count >= 2 else { return nil }
        let nums = parts.compactMap { Int($0) }
        return nums.count == parts.count ? nums : nil
    }

    private static func newer(_ a: [Int], _ b: [Int]) -> Bool {
        for i in 0..<max(a.count, b.count) {
            let x = i < a.count ? a[i] : 0, y = i < b.count ? b[i] : 0
            if x != y { return x > y }
        }
        return false
    }

    /// Whether the app with this bundle id is installed somewhere other than in
    /// an updater's payload store, a temp folder or the Trash.
    private static func isInstalled(_ bundleID: String, ignoring store: String) -> Bool {
        let tmp = (userTemp as NSString).deletingLastPathComponent
        return NSWorkspace.shared.urlsForApplications(withBundleIdentifier: bundleID).contains { url in
            let p = (url.path as NSString).standardizingPath
            return !p.hasPrefix(store + "/") && !p.hasPrefix(tmp + "/") && !p.hasPrefix("/private" + tmp + "/")
                && !DeepCleaner.isInTrash(p) && access(p, F_OK) == 0
        }
    }

    /// Updaters unpack every app version they install into apps/<app>/<version>
    /// (a full app copy) and keep its own old versions next to `Current`; neither
    /// is pruned. Only the newest payload of an app that is still installed stays.
    static func updaterPayloads() -> [Item] {
        var out: [Item] = []
        for u in updaters() {
            let updater = (u as NSString).lastPathComponent

            // the updater's own old versions; `Current` links to the live one
            if let cur = try? FileManager.default.destinationOfSymbolicLink(atPath: u + "/Current") {
                let live = (cur as NSString).lastPathComponent
                for n in FS.list(u) ?? [] where n != live && version(n) != nil {
                    out.append((FS.join(u, n), "\(updater) \(n) · \(L("old version", "versi lama"))"))
                }
            }

            let store = u + "/apps"
            for appID in FS.list(store) ?? [] {
                let dir = FS.join(store, appID)
                let versions = (FS.list(dir) ?? []).compactMap { n in version(n).map { (n, $0) } }
                    .sorted { newer($0.1, $1.1) }
                guard let newest = versions.first else { continue }
                let newestDir = FS.join(dir, newest.0)
                let appFile = (FS.list(newestDir) ?? []).first { $0.hasSuffix(".app") }
                let app = appFile.map { String($0.dropLast(4)) } ?? appID
                // drop the newest too when its app has been uninstalled
                var gone = false
                if let appFile, let id = Bundle(path: FS.join(newestDir, appFile))?.bundleIdentifier {
                    gone = !isInstalled(id, ignoring: store)
                }
                for (i, v) in versions.enumerated() where i > 0 || gone {
                    let why = gone ? L("app no longer installed", "app sudah tidak terpasang")
                                   : L("old update", "update lama")
                    out.append((FS.join(dir, v.0), "\(app) \(v.0) · \(why) (\(updater))"))
                }
            }

            // downloaded update packages, kept only to patch the next update
            let cache = u + "/crx_cache"
            if let files = FS.list(cache), !files.isEmpty {
                out.append((cache, "\(updater) · \(L("update download cache", "cache unduhan update"))"))
            }
        }
        return out
    }

    /// Unpacked update folders an updater left in $TMPDIR after a failed or
    /// interrupted install (…EdgeUpdater.chrome_ComponentUnpacker_BeginPatching.XXXXXX).
    static func updaterTemp() -> [Item] {
        let t = userTemp
        let dayAgo = Date().addingTimeInterval(-86_400)
        var out: [Item] = []
        for n in FS.list(t) ?? [] where n.contains("Updater.chrome_") || n.contains("ComponentUnpacker") {
            let p = FS.join(t, n)
            var st = stat()
            guard lstat(p, &st) == 0, FS.mtime(st) < dayAgo else { continue }
            let owner = n.components(separatedBy: ".chrome_").first.map { ($0 as NSString).pathExtension } ?? ""
            let app = appName(in: p) ?? (owner.isEmpty ? n : owner)
            out.append((p, "\(app) · \(L("unfinished update", "update tidak selesai")) · \(Fmt.date(FS.mtime(st)))"))
        }
        return out
    }
}

// MARK: - Deep clean

enum DeleteMode { case permanent, trash }

struct DeleteResult {
    var removed: [String] = []
    var freed: Int64 = 0
    var failed: [(path: String, reason: String)] = []
    /// already in the Trash and left alone by a move-to-Trash (only permanent mode deletes them)
    var kept: [(path: String, size: Int64)] = []
}

enum DeepCleaner {
    /// Paths that are never deleted, no matter what was selected.
    static func isProtected(_ path: String) -> Bool {
        let p = (path as NSString).standardizingPath
        let h = NSHomeDirectory()
        let exact: Set<String> = [
            "/", "/System", "/Library", "/Applications", "/Users", "/private", "/usr", "/bin",
            "/sbin", "/etc", "/var", "/opt", "/Volumes", "/cores", "/tmp",
            h, h + "/Library", h + "/Documents", h + "/Desktop", h + "/Downloads",
            h + "/Movies", h + "/Music", h + "/Pictures", h + "/Applications", h + "/Public",
            h + "/Library/Caches", h + "/Library/Logs", h + "/.Trash",
            // whole data stores: their children may go (e.g. an uninstalled app's folder),
            // the store itself never; Mobile Documents is iCloud Drive, removing it syncs everywhere
            h + "/Library/Application Support", h + "/Library/Containers", h + "/Library/Group Containers",
            h + "/Library/Preferences", h + "/Library/Mobile Documents", h + "/Library/CloudStorage",
            h + "/Library/Mail", h + "/Library/Messages", h + "/Library/Photos",
            "/Library/Application Support", "/Library/Preferences", "/Library/LaunchDaemons",
            "/Library/LaunchAgents", "/Library/PrivilegedHelperTools",
        ]
        if exact.contains(p) { return true }
        let inside = ["/System/", "/usr/", "/bin/", "/sbin/", "/private/var/db/",
                      // passwords and keys: nothing in here is junk
                      h + "/Library/Keychains/", h + "/.ssh/", h + "/.gnupg/"]
        for prefix in inside where p.hasPrefix(prefix) || p + "/" == prefix {
            return true
        }
        if isInsideBundle(p) { return true }
        return p.split(separator: "/").count < 2
    }

    /// App bundles, frameworks and media libraries are single units: taking one file
    /// out of one breaks the owner (removing the Mach-O inside a `.framework` makes
    /// its app unlaunchable, a file out of a `.photoslibrary` corrupts the database).
    /// The bundle as a whole can still be removed; its contents cannot.
    private static let bundleExts: Set<String> = [
        "app", "framework", "bundle", "plugin", "kext", "appex", "xpc",
        "prefpane", "qlgenerator", "mdimporter", "saver", "vst", "vst3",
        "photoslibrary", "photolibrary", "musiclibrary", "tvlibrary", "imovielibrary",
        "fcpbundle", "logicx", "band", "xcarchive", "lrdata", "aplibrary",
    ]

    private static func isInsideBundle(_ path: String) -> Bool {
        path.split(separator: "/").dropLast().contains { comp in
            guard let dot = comp.lastIndex(of: ".") else { return false }
            return bundleExts.contains(comp[comp.index(after: dot)...].lowercased())
        }
    }

    static func delete(_ targets: [(path: String, size: Int64)], mode: DeleteMode) -> DeleteResult {
        var r = DeleteResult()
        let fm = FileManager.default
        for t in targets {
            if isProtected(t.path) {
                r.failed.append((t.path, L("Protected", "Dilindungi")))
                continue
            }
            if mode == .trash && isInTrash(t.path) {
                // already in the Trash: that is where the user asked it to go, and it
                // must stay recoverable, so it is not deleted here
                r.kept.append(t)
                continue
            }
            do {
                switch mode {
                case .trash:
                    try fm.trashItem(at: URL(fileURLWithPath: t.path), resultingItemURL: nil)
                case .permanent:
                    try deepRemove(t.path)
                }
                r.removed.append(t.path)
                r.freed += t.size
            } catch {
                // the folder may be partially gone; count what was actually freed
                let left = FS.usage(t.path).size
                if left < t.size { r.freed += t.size - left }
                r.failed.append((t.path, error.localizedDescription))
            }
        }
        return r
    }

    static func isInTrash(_ path: String) -> Bool {
        let p = (path as NSString).standardizingPath
        return p.hasPrefix(NSHomeDirectory() + "/.Trash/") || p.contains("/.Trashes/\(getuid())/")
    }

    /// The user's Trash folders: ~/.Trash plus .Trashes/<uid> on other mounted volumes.
    static func trashFolders() -> [String] {
        var dirs = [NSHomeDirectory() + "/.Trash"]
        for v in FS.list("/Volumes") ?? [] {
            let d = "/Volumes/\(v)/.Trashes/\(getuid())"
            if access(d, F_OK) == 0 { dirs.append(d) }
        }
        return dirs
    }

    /// Everything currently in the Trash with its size, or nil when ~/.Trash
    /// can't be read (usually missing Full Disk Access).
    static func trashContents() -> [(path: String, size: Int64)]? {
        guard FS.list(NSHomeDirectory() + "/.Trash") != nil else { return nil }
        return trashFolders().flatMap { d in
            (FS.list(d) ?? []).map { n in
                let p = FS.join(d, n)
                return (p, FS.usage(p).size)
            }
        }
    }

    /// Permanently removes a file or folder tree. If plain removal fails,
    /// clears immutable flags and restores owner permissions, then retries.
    static func deepRemove(_ path: String) throws {
        let fm = FileManager.default
        do {
            try fm.removeItem(atPath: path)
        } catch {
            unlock(path)
            try fm.removeItem(atPath: path)
        }
    }

    private static func unlock(_ path: String) {
        var st = stat()
        guard lstat(path, &st) == 0 else { return }
        if st.st_flags != 0 { lchflags(path, 0) }
        guard FS.isDir(st) else { return }
        chmod(path, (st.st_mode & 0o7777) | S_IRWXU)
        for n in FS.list(path) ?? [] { unlock(FS.join(path, n)) }
    }
}
