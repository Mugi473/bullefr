import json,http.server,time
LOG=[]; M=['gemma4:12b-it-qat']; MODE={'m':'ok'}
class H(http.server.BaseHTTPRequestHandler):
    def log_message(s,*a):pass
    def out(s,b,c=200):
        b=json.dumps(b).encode(); s.send_response(c); s.send_header('Content-Type','application/json'); s.send_header('Content-Length',str(len(b))); s.end_headers(); s.wfile.write(b)
    def body(s): return json.loads(s.rfile.read(int(s.headers['content-length'] or 0)) or b'{}')
    def do_GET(s):
        if s.path.startswith('/mode/'): MODE['m']=s.path[6:]; return s.out(1)
        if s.path=='/log': return s.out(LOG)
        if s.path=='/api/version': return s.out({'version':'0.40.21'}) if MODE['m']!='down' else s.out({},503)
        if s.path=='/api/tags': return s.out({'models':[{'name':x} for x in M+['llama3:8b']]})
        if s.path=='/api/ps': return s.out({'models':[{'size':17000,'size_vram':14500}]})
    def do_DELETE(s): M.remove(s.body()['model']); s.out({})
    def do_POST(s):
        q=s.body()
        if s.path=='/api/pull':
            s.send_response(200); s.end_headers()
            for l in [{'status':'pulling manifest'}]+[{'status':'pulling x','digest':'a','total':16000000000,'completed':i*2000000000} for i in range(9)]+[{'status':'verifying sha256 digest'},{'status':'success'}]: s.wfile.write((json.dumps(l)+'\n').encode()); s.wfile.flush(); time.sleep(.25)
            M.append(q['model']); return
        if s.path=='/api/generate': LOG.append({'free':q}); return s.out({'done':True})
        LOG.append(q); time.sleep(35 if MODE['m']=='lent' else 0)
        if MODE['m']=='oom': return s.out({'error':'model requires more system memory (21.0 GiB) than is available'},500)
        if q['model'] not in M: return s.out({'error':'model "x" not found, try pulling it first'},404)
        p=q['format']['properties']; r={'v':['Un','Deux','Trois']} if 'v' in p else {'bulles':{k:('Pour de vrai, '+k+'* !? Hein ?') for k in p['bulles']['required']},'notes':'n','a_scene':'SCENE'}
        if MODE['m']=='trunc': return s.out({'message':{'content':'{"bul'},'done_reason':'length'})
        s.out({'message':{'role':'assistant','content':json.dumps(r)},'done_reason':'stop'})
http.server.ThreadingHTTPServer(('127.0.0.1',9913),H).serve_forever()
