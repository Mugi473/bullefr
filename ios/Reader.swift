// « Lire en ligne » : le site s'affiche par-dessus BulleFR, qui continue à lire et traduire dessous
import UIKit
import WebKit

let world = WKContentWorld.world(name: "bullefr")

final class Reader: UIView, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler {
    let web: WKWebView
    let event: ([String: Any]) -> Void
    weak var host: UIViewController?
    let status = UILabel()
    let spin = UIActivityIndicatorView(style: .medium)
    let go = UIButton(configuration: .filled()), auto = UIButton(configuration: .gray()), orig = UIButton(configuration: .gray()), pick = UIButton(configuration: .gray()), back = UIButton(configuration: .gray())
    var blocked: URL?

    init(url: URL, src: String, blocked: URL?, host: UIViewController, event: @escaping ([String: Any]) -> Void) {
        let c = WKWebViewConfiguration()
        c.websiteDataStore = .default() // garde les connexions aux sites
        c.applicationNameForUserAgent = "Version/18.0 Safari/605.1.15"
        c.allowsInlineMediaPlayback = true
        c.userContentController.addUserScript(WKUserScript(source: src, injectionTime: .atDocumentStart, forMainFrameOnly: true, in: world))
        web = WKWebView(frame: .zero, configuration: c)
        self.event = event
        self.host = host
        self.blocked = blocked
        super.init(frame: .zero)
        c.userContentController.add(Weak(self), contentWorld: world, name: "bulleFR")
        web.navigationDelegate = self
        web.uiDelegate = self
        web.allowsLinkPreview = false
        build()
        web.load(URLRequest(url: url))
    }
    required init?(coder: NSCoder) { fatalError() }

    // --- Barre d'outils
    func build() {
        let dark = UIColor(red: 0.165, green: 0.169, blue: 0.184, alpha: 1), red = UIColor(red: 0.79, green: 0.255, blue: 0.173, alpha: 1)
        backgroundColor = dark
        overrideUserInterfaceStyle = .dark
        func icon(_ b: UIButton, _ n: String, _ label: String, _ f: @escaping () -> Void) {
            b.configuration?.image = UIImage(systemName: n, withConfiguration: UIImage.SymbolConfiguration(pointSize: 16, weight: .medium))
            b.configuration?.baseForegroundColor = .white
            b.configuration?.contentInsets = .init(top: 8, leading: 8, bottom: 8, trailing: 8)
            b.accessibilityLabel = label
            b.addAction(UIAction { _ in f() }, for: .touchUpInside)
        }
        let close = UIButton(configuration: .gray()), again = UIButton(configuration: .gray())
        icon(close, "xmark", "Revenir à BulleFR") { [weak self] in self?.close() }
        icon(back, "chevron.left", "Page précédente") { [weak self] in _ = self?.web.goBack() }
        icon(again, "arrow.clockwise", "Recharger") { [weak self] in guard let w = self?.web else { return }; if w.url == nil { w.reloadFromOrigin() } else { w.reload() } }
        icon(pick, "character.bubble", "Choisir le traducteur") {}
        icon(orig, "eye", "Voir l'original") { [weak self] in self?.event(["t": "orig"]) }
        pick.showsMenuAsPrimaryAction = true
        auto.configuration?.title = "Auto"
        auto.configuration?.baseForegroundColor = .white
        auto.accessibilityLabel = "Traduction automatique"
        auto.addAction(UIAction { [weak self] _ in self?.event(["t": "auto"]) }, for: .touchUpInside)
        go.configuration?.title = "Traduire"
        go.configuration?.baseBackgroundColor = red
        go.addAction(UIAction { [weak self] _ in self?.event(["t": "go"]) }, for: .touchUpInside)
        for b in [auto, go] { b.configuration?.contentInsets = .init(top: 8, leading: 10, bottom: 8, trailing: 10); b.configuration?.titleLineBreakMode = .byClipping }
        for b in [close, back, again, pick, orig, auto, go] { b.setContentCompressionResistancePriority(.required, for: .horizontal); b.heightAnchor.constraint(greaterThanOrEqualToConstant: 40).isActive = true }

        status.font = .systemFont(ofSize: 13)
        status.textColor = UIColor(white: 0.78, alpha: 1)
        status.numberOfLines = 2
        status.text = "Chargement…"
        spin.color = .white
        let space = UIView()
        space.setContentHuggingPriority(.init(1), for: .horizontal)
        let info = UIStackView(arrangedSubviews: [spin, status]); info.spacing = 8
        let bar = UIStackView(arrangedSubviews: [close, back, again, space, pick, orig, auto, go]); bar.spacing = 4
        for v in [web, info, bar] as [UIView] { v.translatesAutoresizingMaskIntoConstraints = false; addSubview(v) }
        let g = safeAreaLayoutGuide
        NSLayoutConstraint.activate([
            web.topAnchor.constraint(equalTo: g.topAnchor), web.leadingAnchor.constraint(equalTo: g.leadingAnchor), web.trailingAnchor.constraint(equalTo: g.trailingAnchor),
            info.topAnchor.constraint(equalTo: web.bottomAnchor, constant: 6), info.leadingAnchor.constraint(equalTo: g.leadingAnchor, constant: 12), info.trailingAnchor.constraint(equalTo: g.trailingAnchor, constant: -12), info.heightAnchor.constraint(greaterThanOrEqualToConstant: 18),
            bar.topAnchor.constraint(equalTo: info.bottomAnchor, constant: 6), bar.leadingAnchor.constraint(equalTo: g.leadingAnchor, constant: 8), bar.trailingAnchor.constraint(equalTo: g.trailingAnchor, constant: -8), bar.bottomAnchor.constraint(equalTo: g.bottomAnchor, constant: -6),
        ])
    }
    func state(_ m: [String: Any]) {
        let on = m["auto"] as? Bool ?? false, busy = m["busy"] as? Bool ?? false, fr = m["shown"] as? Bool ?? true, cur = m["cur"] as? String ?? ""
        auto.configuration?.baseBackgroundColor = on ? UIColor(red: 0.173, green: 0.478, blue: 0.294, alpha: 1) : nil
        auto.accessibilityValue = on ? "activée" : "désactivée"
        orig.configuration?.image = UIImage(systemName: fr ? "eye" : "eye.slash", withConfiguration: UIImage.SymbolConfiguration(pointSize: 16, weight: .medium))
        orig.accessibilityLabel = fr ? "Voir l'original" : "Voir le français"
        go.isEnabled = !busy
        if busy { spin.startAnimating() } else { spin.stopAnimating() }
        pick.menu = UIMenu(title: "Traducteur", children: (m["models"] as? [[String]] ?? []).filter { $0.count == 2 }.map { x in
            UIAction(title: x[1], state: x[0] == cur ? .on : .off) { [weak self] _ in self?.event(["t": "model", "v": x[0]]) }
        })
    }
    func close() {
        web.stopLoading()
        web.configuration.userContentController.removeAllScriptMessageHandlers()
        removeFromSuperview()
        event(["t": "closed"])
    }

    // --- Commandes venues de BulleFR
    func run(_ js: String, _ done: @escaping (Any?, String?) -> Void) {
        web.callAsyncJavaScript("return await (\(js))", arguments: [:], in: nil, in: world) { r in
            switch r { case .success(let v): done(v is NSNull ? nil : v, nil); case .failure: done(nil, "la page a refusé l'affichage") }
        }
    }
    func shot(_ done: @escaping (Any?, String?) -> Void) {
        web.takeSnapshot(with: nil) { im, _ in
            guard let im else { return done(nil, "la page n'a pas pu être lue") }
            DispatchQueue.global(qos: .userInitiated).async {
                let s = im.pngData()?.base64EncodedString()
                DispatchQueue.main.async { done(s, s == nil ? "la page n'a pas pu être lue" : nil) }
            }
        }
    }
    func userContentController(_ c: WKUserContentController, didReceive m: WKScriptMessage) { if m.frameInfo.isMainFrame, m.body as? String == "auto" { event(["t": "tick"]) } }

    // --- Navigation : le web seulement, jamais BulleFR lui-même
    func allowed(_ u: URL?) -> Bool {
        guard let u, let s = u.scheme?.lowercased() else { return false }
        if s == "about" || s == "blob" || s == "data" { return true }
        return (s == "https" || s == "http") && !(["127.0.0.1", "localhost"].contains(u.host ?? "") && u.port == blocked?.port)
    }
    func webView(_ w: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void) { decisionHandler(allowed(a.request.url) ? .allow : .cancel) }
    func webView(_ w: WKWebView, createWebViewWith c: WKWebViewConfiguration, for a: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if a.navigationType == .linkActivated, allowed(a.request.url) { w.load(a.request) } // pas de fenêtre surgissante
        return nil
    }
    func webView(_ w: WKWebView, didCommit n: WKNavigation!) { back.isEnabled = w.canGoBack; status.text = w.url?.host ?? ""; event(["t": "nav"]) }
    func webView(_ w: WKWebView, didFinish n: WKNavigation!) { back.isEnabled = w.canGoBack }
    func fail(_ e: Error) { let c = (e as NSError).code; if c != NSURLErrorCancelled && c != 102 { status.text = "Le site ne s'ouvre pas. Vérifie l'adresse et ta connexion." } }
    func webView(_ w: WKWebView, didFailProvisionalNavigation n: WKNavigation!, withError e: Error) { fail(e) }
    func webViewWebContentProcessDidTerminate(_ w: WKWebView) { w.reload() }
    func webView(_ w: WKWebView, runJavaScriptAlertPanelWithMessage m: String, initiatedByFrame f: WKFrameInfo, completionHandler done: @escaping @MainActor () -> Void) {
        let a = UIAlertController(title: w.url?.host, message: m, preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "OK", style: .default) { _ in done() })
        if let host { host.present(a, animated: true) } else { done() }
    }
    func webView(_ w: WKWebView, runJavaScriptConfirmPanelWithMessage m: String, initiatedByFrame f: WKFrameInfo, completionHandler done: @escaping @MainActor (Bool) -> Void) {
        let a = UIAlertController(title: w.url?.host, message: m, preferredStyle: .alert)
        a.addAction(UIAlertAction(title: "Annuler", style: .cancel) { _ in done(false) })
        a.addAction(UIAlertAction(title: "OK", style: .default) { _ in done(true) })
        if let host { host.present(a, animated: true) } else { done(false) }
    }
}

// évite que la page retienne le lecteur en mémoire
final class Weak: NSObject, WKScriptMessageHandler {
    weak var to: WKScriptMessageHandler?
    init(_ t: WKScriptMessageHandler) { to = t }
    func userContentController(_ c: WKUserContentController, didReceive m: WKScriptMessage) { to?.userContentController(c, didReceive: m) }
}
