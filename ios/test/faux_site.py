# Site de test : règles strictes (CSP), pages dans un cadre qui défile
import http.server, zipfile, io, os
Z = zipfile.ZipFile(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'Chapter 1.cbz'))
class H(http.server.BaseHTTPRequestHandler):
    def log_message(s, *a): pass
    def do_GET(s):
        n = s.path.strip('/')
        if n in Z.namelist(): b, t = Z.read(n), 'image/jpeg'
        else: b, t = b"""<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Site</title><style>body{margin:0;background:#dde}header{height:50px;background:#336;color:#fff;font:20px sans-serif;padding:10px;box-sizing:border-box}#s{height:calc(100vh - 50px);overflow:auto}img{display:block;width:100%;max-width:900px;margin:0 auto 30px}</style><header>Mon site de lecture</header><div id="s"><img src="1.jpg"><img src="2.jpg"></div>""", 'text/html'
        s.send_response(200); s.send_header('Content-Type', t); s.send_header('Content-Length', str(len(b))); s.send_header('Content-Security-Policy', "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'"); s.end_headers(); s.wfile.write(b)
http.server.ThreadingHTTPServer(('127.0.0.1', 9922), H).serve_forever()
