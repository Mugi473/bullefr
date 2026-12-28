// BulleFR pour iPhone et iPad : le programme Go tourne dans l'app, l'écran est une WKWebView
import Security
import UIKit
import UniformTypeIdentifiers
import WebKit

let docs = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
let data = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent("BulleFR")

// Clé de chiffrement propre à l'appareil, gardée dans le trousseau
func deviceSecret() -> String {
    let q: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: "bullefr", kSecAttrAccount as String: "appareil"]
    var out: CFTypeRef?
    if SecItemCopyMatching(q.merging([kSecReturnData as String: true]) { $1 } as CFDictionary, &out) == errSecSuccess, let d = out as? Data { return d.base64EncodedString() }
    let file = data.appendingPathComponent("appareil.bin")
    if let d = try? Data(contentsOf: file), d.count == 32 { return d.base64EncodedString() }
    var b = Data(count: 32)
    _ = b.withUnsafeMutableBytes { SecRandomCopyBytes(kSecRandomDefault, 32, $0.baseAddress!) }
    let add = q.merging([kSecValueData as String: b, kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly]) { $1 }
    if SecItemAdd(add as CFDictionary, nil) != errSecSuccess { // trousseau indisponible : fichier protégé par iOS
        try? b.write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }
    return b.base64EncodedString()
}

func startServer() -> URL? {
    try? FileManager.default.createDirectory(at: data, withIntermediateDirectories: true)
    for d in ["Mangas", "Traduits"] { try? FileManager.default.createDirectory(at: docs.appendingPathComponent(d), withIntermediateDirectories: true) }
    let r = data.path.withCString { a in docs.path.withCString { b in deviceSecret().withCString { c in BulleStart(UnsafeMutablePointer(mutating: a), UnsafeMutablePointer(mutating: b), UnsafeMutablePointer(mutating: c)) } } }
    guard let r else { return nil }
    defer { free(r) }
    return URL(string: String(cString: r))
}

final class Main: UIViewController, WKUIDelegate, WKNavigationDelegate, WKScriptMessageHandler, WKScriptMessageHandlerWithReply {
    var web: WKWebView!
    var pending: URL?
    var ready = false
    var home: URL?
    var reader: Reader?
    override var preferredStatusBarStyle: UIStatusBarStyle { .lightContent }

    override func loadView() {
        let c = WKWebViewConfiguration()
        c.websiteDataStore = .nonPersistent()
        c.userContentController.add(self, name: "bulle")
        c.userContentController.addScriptMessageHandler(self, contentWorld: .page, name: "site")
        c.preferences.isElementFullscreenEnabled = false
        web = WKWebView(frame: .zero, configuration: c)
        web.uiDelegate = self
        web.navigationDelegate = self
        web.scrollView.contentInsetAdjustmentBehavior = .never
        web.scrollView.bounces = false
        web.scrollView.isScrollEnabled = false
        web.isOpaque = false
        web.backgroundColor = UIColor(red: 0.165, green: 0.169, blue: 0.184, alpha: 1)
        web.allowsLinkPreview = false
        view = web
    }
    override func viewDidLoad() {
        super.viewDidLoad()
        home = startServer()
        if let home { web.load(URLRequest(url: home)) } else { alert("BulleFR n'a pas pu démarrer. Ferme l'app puis relance-la.") }
    }
    func alert(_ m: String) {
        DispatchQueue.main.async {
            let a = UIAlertController(title: nil, message: m, preferredStyle: .alert)
            a.addAction(UIAlertAction(title: "OK", style: .default))
            self.present(a, animated: true)
        }
    }

    // --- Page
    func webView(_ w: WKWebView, didFinish n: WKNavigation!) {
        ready = true
        if let p = pending { pending = nil; open(p) }
        #if targetEnvironment(simulator)
        if ProcessInfo.processInfo.environment["BULLE_TEST"] != nil { selfTest() }
        #endif
    }
    func webViewWebContentProcessDidTerminate(_ w: WKWebView) { ready = false; reader?.removeFromSuperview(); reader = nil; if let home { w.load(URLRequest(url: home)) } }
    func webView(_ w: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void) {
        let u = a.request.url
        decisionHandler(u?.host == home?.host && u?.port == home?.port || u?.scheme == "about" ? .allow : .cancel)
    }
    func webView(_ w: WKWebView, runJavaScriptAlertPanelWithMessage m: String, initiatedByFrame f: WKFrameInfo, completionHandler done: @escaping @MainActor () -> Void) {
        let a = UIAlertController(title: nil, message: m, preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "OK", style: .default) { _ in done() })
        present(a, animated: true)
    }
    func webView(_ w: WKWebView, runJavaScriptConfirmPanelWithMessage m: String, initiatedByFrame f: WKFrameInfo, completionHandler done: @escaping @MainActor (Bool) -> Void) {
        #if targetEnvironment(simulator)
        if ProcessInfo.processInfo.environment["BULLE_TEST"] != nil { return done(true) }
        #endif
        let a = UIAlertController(title: nil, message: m, preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "Annuler", style: .cancel) { _ in done(false) })
        a.addAction(UIAlertAction(title: "OK", style: .default) { _ in done(true) })
        present(a, animated: true)
    }

    // --- Demandes de la page : partager un export, garder l'écran allumé
    func userContentController(_ c: WKUserContentController, didReceive msg: WKScriptMessage) {
        guard msg.frameInfo.isMainFrame, let m = msg.body as? [String: Any], let cmd = m["cmd"] as? String else { return }
        if cmd == "awake" { UIApplication.shared.isIdleTimerDisabled = m["on"] as? Bool ?? false }
        if cmd == "share", let p = m["path"] as? String {
            let root = docs.appendingPathComponent("Traduits").standardizedFileURL, u = root.appendingPathComponent(p).standardizedFileURL
            guard u.path.hasPrefix(root.path + "/"), FileManager.default.fileExists(atPath: u.path) else { return alert("Fichier introuvable.") }
            // le sélecteur « Fichiers » copie directement un dossier ou un fichier où l'on veut
            let d = UIDocumentPickerViewController(forExporting: [u], asCopy: true)
            present(d, animated: true)
        }
    }

    // --- Lire en ligne
    func userContentController(_ c: WKUserContentController, didReceive msg: WKScriptMessage, replyHandler done: @escaping @MainActor (Any?, String?) -> Void) {
        guard msg.frameInfo.isMainFrame, let m = msg.body as? [String: Any], let op = m["op"] as? String else { return done(nil, "refusé") }
        if op == "open" {
            guard let u = URL(string: m["url"] as? String ?? ""), ["http", "https"].contains(u.scheme ?? ""), let src = m["src"] as? String else { return done(nil, "adresse invalide") }
            reader?.removeFromSuperview()
            let r = Reader(url: u, src: src, blocked: home, host: self) { [weak self] e in
                if e["t"] as? String == "closed" { self?.reader = nil }
                self?.web.callAsyncJavaScript("await window.bulleSite(e)", arguments: ["e": e], in: nil, in: .page)
            }
            r.frame = view.bounds
            r.autoresizingMask = [.flexibleWidth, .flexibleHeight]
            view.addSubview(r)
            reader = r
            return done(nil, nil)
        }
        #if targetEnvironment(simulator)
        if op == "essai" { return done((try? Data(contentsOf: docs.appendingPathComponent("essai/" + (m["name"] as? String ?? ""))))?.base64EncodedString(), nil) }
        #endif
        guard let r = reader else { return done(nil, "site fermé") }
        switch op {
        case "run": r.run(m["js"] as? String ?? "null", done)
        case "shot": r.shot(done)
        case "status": r.status.text = m["t"] as? String; done(nil, nil)
        case "state": r.state(m); done(nil, nil)
        #if targetEnvironment(simulator)
        case "zoom":
            r.web.scrollView.setZoomScale(1.35, animated: false)
            r.web.scrollView.setContentOffset(CGPoint(x: 130, y: 50), animated: false)
            done(nil, nil)
        #endif
        default: done(nil, "inconnu")
        }
    }

    // --- Fichier envoyé par une autre app : copié dans Mangas, puis ouvert
    func open(_ u: URL) {
        guard ready else { pending = u; return }
        if u.scheme == "bullefr" { web.callAsyncJavaScript("await window.bulleLink(c)", arguments: ["c": u.absoluteString], in: nil, in: .page); return }
        let ok = u.startAccessingSecurityScopedResource()
        defer { if ok { u.stopAccessingSecurityScopedResource() } }
        let root = docs.appendingPathComponent("Mangas").standardizedFileURL.resolvingSymlinksInPath(), src = u.standardizedFileURL.resolvingSymlinksInPath()
        var rel = u.lastPathComponent
        if src.path.hasPrefix(root.path + "/") { rel = String(src.path.dropFirst(root.path.count + 1)) } else {
            let to = root.appendingPathComponent(rel)
            try? FileManager.default.removeItem(at: to)
            do { try FileManager.default.copyItem(at: u, to: to) } catch { return alert("Impossible d'ouvrir ce fichier.") }
        }
        web.callAsyncJavaScript("await window.bulleOpen(p)", arguments: ["p": rel.precomposedStringWithCanonicalMapping], in: nil, in: .page)
    }

    #if targetEnvironment(simulator)
    // Essai automatique dans le simulateur : ouvre un chapitre, le traduit, l'exporte
    func selfTest() {
        let js = """
        const T = performance.now(), W = t => new Promise(r => setTimeout(r, t)), Q = s => document.querySelector(s); const errs = []; addEventListener('error', e => errs.push(e.message)); addEventListener('unhandledrejection', e => errs.push(String(e.reason?.message || e.reason)));
        for (let i = 0; i < 40 && !document.body.classList.contains('mobile'); i++) await W(250);
        await window.bulleOpen('Test/Chapter 1.cbz'); await W(1500); const t0 = performance.now(); Q('#go').click(); await W(1500);
        while (!Q('#prog').hidden && performance.now() - t0 < 420000) await W(300);
        const sec = (performance.now() - t0) / 1000; await W(1500); const dump = () => [...document.querySelectorAll('.card')].map(c => [...c.querySelectorAll('textarea')].map(x => x.value)), a = dump(), fonts = [...document.querySelectorAll('.bx')].map(e => e.b.font); Q('#next').click(); await W(1500); const b = dump(); Q('#prev').click(); await W(800);
        Q('#exp').click(); await W(5000); const dlg = Q('#dlg').innerText; Q('#dlg').close(); await W(500);
        let lien = null; if (code) { const t1 = performance.now(); await window.bulleLink(code); const m = Q('#dlg .msg').innerText; Q('#dlg').close(); await W(500); Q('#one').click(); await W(1000); while (!Q('#prog').hidden && performance.now() - t1 < 120000) await W(300); await W(1500); lien = { msg: m, choisi: Q('#eng').value, par: Q('#by').innerText, fr: dump().map(x => x[1]), note: Q('#note').innerText, sec: (performance.now() - t1) / 1000 }; }
        const nat = m => webkit.messageHandlers.site.postMessage(m); let site = {}; try { Q('#eng').value = ''; Q('#eng').onchange({ target: Q('#eng') }); await W(500); Q('#dlg').close(); Q('#tl').click(); await W(300); const u = Q('#live input[type=url]'); u.value = 'http://127.0.0.1:9922/index.html'; u.parentNode.querySelector('button').click(); await W(5000);
        const T2 = performance.now(); await window.bulleSite({ t: 'go' }); site.msg = window.bulleLast(); site.sec = (performance.now() - T2) / 1000; site.n = await nat({ op: 'run', js: '__b.count()' }); site.vue = await nat({ op: 'run', js: 'JSON.stringify([innerWidth, visualViewport.width, visualViewport.scale, document.documentElement.clientWidth])' });
        await window.bulleSite({ t: 'auto' }); await W(1500); await nat({ op: 'run', js: "document.querySelector('#s').scrollTop = 1500" }); for (let i = 0; i < 60; i++) { await W(500); site.n2 = await nat({ op: 'run', js: '__b.count()' }); if (site.n2 > site.n) break; } await W(1500); site.auto = window.bulleLast(); await window.bulleSite({ t: 'auto' }); await nat({ op: 'run', js: "document.querySelector('#s').scrollTop = 0" }); await W(800); await nat({ op: 'zoom' }); await W(1500); await window.bulleSite({ t: 'go' }); await W(500); site.zoom = [window.bulleLast(), await nat({ op: 'run', js: 'JSON.stringify([visualViewport.scale, visualViewport.offsetLeft, visualViewport.offsetTop, visualViewport.width])' })]; } catch (e) { site.err = String(e?.message || e); }
        const conv = {}; try { Q('#tl').click(); await W(300); Q('#tc').click(); await W(300); const F = []; for (const n of ['Essai T02.pdf', 'Essai T03.cb7', 'Essai T04.cbt', 'Essai Ep. 5.cbz']) F.push(new File([Uint8Array.from(atob(await nat({ op: 'essai', name: n })), c => c.charCodeAt(0))], n)); await window.bulleConv(F); conv.web = [...document.querySelectorAll('.cb input')].map(i => i.checked); conv.lu = [...document.querySelectorAll('.conv li')].map(l => [...l.querySelectorAll('input')].map(i => i.value).join(' / ') + ' ' + l.querySelector('.cst').textContent); [...document.querySelectorAll('.conv li')].find(l => /T02/.test(l.textContent)).querySelector('.cb button').click(); await W(4000); conv.vu = [...document.querySelectorAll('.crop>span:last-child')].map(x => x.textContent); Q('#dlg').close(); await W(300); const t3 = performance.now(); Q('#conv .go').click(); while (!Q('#dlg').open && performance.now() - t3 < 90000) await W(200); conv.sec = (performance.now() - t3) / 1000; Q('#dlg').close(); conv.fin = [...document.querySelectorAll('.cst')].map(x => x.textContent); } catch (e) { conv.err = String(e?.message || e); }
        return JSON.stringify({ conv, site, lien, sec, iso: self.crossOriginIsolated, cpu: navigator.hardwareConcurrency, size: [innerWidth, innerHeight], pages: [a, b], fonts, dlg, toast: Q('#toast').innerText, note: Q('#note').innerText, errs, ua: navigator.userAgent });
        """
        web.callAsyncJavaScript(js, arguments: ["code": ProcessInfo.processInfo.environment["BULLE_LINK"] ?? ""], in: nil, in: .page) { r in
            var s = ""
            switch r { case .success(let v): s = v as? String ?? "?"; case .failure(let e): s = "ECHEC \(e)" }
            // le port est fermé puis rouvert, comme au retour d'arrière-plan
            BulleResume()
            try? s.write(to: docs.appendingPathComponent("test.json"), atomically: true, encoding: .utf8)
        }
    }
    #endif
}

@main
final class AppDelegate: UIResponder, UIApplicationDelegate {
    func application(_ a: UIApplication, configurationForConnecting s: UISceneSession, options: UIScene.ConnectionOptions) -> UISceneConfiguration {
        let c = UISceneConfiguration(name: "Principal", sessionRole: s.role)
        c.delegateClass = SceneDelegate.self
        return c
    }
}

final class SceneDelegate: UIResponder, UIWindowSceneDelegate {
    var window: UIWindow?
    let main = Main()
    func scene(_ s: UIScene, willConnectTo: UISceneSession, options o: UIScene.ConnectionOptions) {
        guard let s = s as? UIWindowScene else { return }
        let w = UIWindow(windowScene: s)
        w.rootViewController = main
        w.makeKeyAndVisible()
        window = w
        if let u = o.urlContexts.first?.url { main.open(u) }
    }
    func scene(_ s: UIScene, openURLContexts c: Set<UIOpenURLContext>) { if let u = c.first?.url { main.open(u) } }
    func sceneWillEnterForeground(_ s: UIScene) { BulleResume() }
    // laisse le temps de finir la page en cours quand on quitte l'app
    var task = UIBackgroundTaskIdentifier.invalid
    func sceneDidEnterBackground(_ s: UIScene) {
        task = UIApplication.shared.beginBackgroundTask { UIApplication.shared.endBackgroundTask(self.task); self.task = .invalid }
    }
    func sceneDidBecomeActive(_ s: UIScene) { if task != .invalid { UIApplication.shared.endBackgroundTask(task); task = .invalid } }
}
